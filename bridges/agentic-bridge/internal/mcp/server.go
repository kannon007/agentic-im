package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
)

const (
	maxRPCLineBytes   = 8 * 1024 * 1024 // 8 MiB to allow 2 MiB playable_html payloads cleanly
	defaultProtoVer   = "2025-03-26"
	serverName        = "agentic-bridge"
	serverVersion     = "1.0.0"
)

var supportedProtocolVersions = map[string]struct{}{
	"2025-06-18": {},
	"2025-03-26": {},
	"2024-11-05": {},
}

type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type ToolHandler func(ctx context.Context, args json.RawMessage) (any, error)

type ToolEntry struct {
	Definition ToolDefinition
	Handler    ToolHandler
}

// ToolError marks a domain/validation error that should be returned inside tools/call
// with isError=true rather than failing the JSON-RPC envelope.
type ToolError struct {
	Message string
}

func (e *ToolError) Error() string { return e.Message }

func NewToolError(format string, args ...any) error {
	return &ToolError{Message: fmt.Sprintf(format, args...)}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Server implements a zero-dependency newline-delimited JSON-RPC 2.0 MCP server over stdio.
type Server struct {
	tools  map[string]ToolEntry
	order  []string
	logger *log.Logger

	wmu sync.Mutex
	out io.Writer
}

func NewServer(entries []ToolEntry, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	m := make(map[string]ToolEntry, len(entries))
	order := make([]string, 0, len(entries))
	for _, e := range entries {
		m[e.Definition.Name] = e
		order = append(order, e.Definition.Name)
	}
	return &Server{
		tools:  m,
		order:  order,
		logger: logger,
	}
}

// Serve runs the JSON-RPC 2.0 read loop until EOF or ctx cancellation.
// It never writes diagnostic logs to out (stdout), keeping stdio protocol clean.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = out
	br := bufio.NewReaderSize(in, 64*1024)

	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, tooLarge, err := readLineBounded(br, maxRPCLineBytes)
		if tooLarge {
			s.writeError(json.RawMessage("null"), -32600, "request exceeds 8 MiB stdio line limit")
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(bytes.TrimSpace(line)) == 0 {
					return nil
				}
			} else {
				return err
			}
		}

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		var req rpcRequest
		if jErr := json.Unmarshal(trimmed, &req); jErr != nil {
			s.writeError(json.RawMessage("null"), -32700, fmt.Sprintf("parse error: %v", jErr))
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		isNotification := len(bytes.TrimSpace(req.ID)) == 0
		if isNotification {
			// MCP notifications (such as notifications/initialized) must never emit responses.
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		if req.Method == "tools/call" {
			wg.Add(1)
			go func(r rpcRequest) {
				defer wg.Done()
				s.dispatchRequest(ctx, r)
			}(req)
		} else {
			s.dispatchRequest(ctx, req)
		}

		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func (s *Server) dispatchRequest(ctx context.Context, req rpcRequest) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		proto := defaultProtoVer
		if _, ok := supportedProtocolVersions[strings.TrimSpace(params.ProtocolVersion)]; ok {
			proto = strings.TrimSpace(params.ProtocolVersion)
		}
		s.writeResult(req.ID, map[string]any{
			"protocolVersion": proto,
			"capabilities": map[string]any{
				"tools": map[string]any{
					"listChanged": false,
				},
			},
			"serverInfo": map[string]any{
				"name":    serverName,
				"version": serverVersion,
			},
		})

	case "ping":
		s.writeResult(req.ID, map[string]any{})

	case "tools/list":
		defs := make([]ToolDefinition, 0, len(s.order))
		for _, name := range s.order {
			defs = append(defs, s.tools[name].Definition)
		}
		s.writeResult(req.ID, map[string]any{
			"tools": defs,
		})

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.writeError(req.ID, -32602, fmt.Sprintf("invalid params: %v", err))
			return
		}
		entry, ok := s.tools[params.Name]
		if !ok {
			s.writeError(req.ID, -32601, fmt.Sprintf("unknown tool: %s", params.Name))
			return
		}
		args := params.Arguments
		if len(bytes.TrimSpace(args)) == 0 || string(bytes.TrimSpace(args)) == "null" {
			args = json.RawMessage("{}")
		}
		res, err := entry.Handler(ctx, args)
		if err != nil {
			s.writeResult(req.ID, map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": err.Error()},
				},
				"isError": true,
			})
			return
		}
		textPayload := formatToolResult(res)
		s.writeResult(req.ID, map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": textPayload},
			},
			"isError": false,
		})

	default:
		s.writeError(req.ID, -32601, fmt.Sprintf("method not found: %s", req.Method))
	}
}

func (s *Server) writeResult(id json.RawMessage, result any) {
	s.writeFrame(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}

func (s *Server) writeError(id json.RawMessage, code int, msg string) {
	s.writeFrame(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	})
}

func (s *Server) writeFrame(resp rpcResponse) {
	raw, err := json.Marshal(resp)
	if err != nil {
		s.logger.Printf("marshal rpc response error: %v", err)
		return
	}
	raw = append(raw, '\n')
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.out != nil {
		_, _ = s.out.Write(raw)
	}
}

func formatToolResult(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(raw)
	}
}

func readLineBounded(br *bufio.Reader, maxBytes int) ([]byte, bool, error) {
	var out []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(out)+len(frag) > maxBytes {
			// Drain remainder of oversized line cleanly.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			return nil, true, nil
		}
		out = append(out, frag...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return out, false, err
		}
	}
}
