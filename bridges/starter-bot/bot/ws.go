package bot

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsMagicGUID      = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWSFrameBytes  = 4 * 1024 * 1024
	wsDialTimeout    = 10 * time.Second
	wsWriteTimeout   = 10 * time.Second
	wsControlTimeout = 5 * time.Second
)

// WSClient implements a pure-Go stdlib RFC 6455 WebSocket client.
type WSClient struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
	cmu  sync.Mutex
	open bool
}

// DialWS opens an RFC 6455 WebSocket connection with Authorization: Bearer <botKey>.
func DialWS(ctx context.Context, rawServerURL, botKey, workspaceID string) (*WSClient, error) {
	u, err := buildWSURL(rawServerURL, workspaceID)
	if err != nil {
		return nil, err
	}

	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	dialer := &net.Dialer{Timeout: wsDialTimeout}
	var conn net.Conn
	if u.Scheme == "wss" {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", host)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = conn.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	pathWithQuery := u.EscapedPath()
	if pathWithQuery == "" {
		pathWithQuery = "/v1/ws"
	}
	if u.RawQuery != "" {
		pathWithQuery += "?" + u.RawQuery
	}

	var req strings.Builder
	req.WriteString("GET " + pathWithQuery + " HTTP/1.1\r\n")
	req.WriteString("Host: " + u.Host + "\r\n")
	req.WriteString("Upgrade: websocket\r\n")
	req.WriteString("Connection: Upgrade\r\n")
	req.WriteString("Sec-WebSocket-Key: " + wsKey + "\r\n")
	req.WriteString("Sec-WebSocket-Version: 13\r\n")
	if botKey != "" {
		req.WriteString("Authorization: Bearer " + botKey + "\r\n")
	}
	req.WriteString("\r\n")

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(wsDialTimeout))
	}

	if _, err := io.WriteString(conn, req.String()); err != nil {
		_ = conn.Close()
		return nil, err
	}

	br := bufio.NewReaderSize(conn, 64*1024)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket handshake failed: HTTP %d", resp.StatusCode)
	}
	sum := sha1.Sum([]byte(wsKey + wsMagicGUID))
	expectedAccept := base64.StdEncoding.EncodeToString(sum[:])
	if !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")), expectedAccept) {
		_ = conn.Close()
		return nil, errors.New("websocket handshake invalid Sec-WebSocket-Accept")
	}

	_ = conn.SetDeadline(time.Time{})
	return &WSClient{
		conn: conn,
		br:   br,
		open: true,
	}, nil
}

func buildWSURL(rawServerURL, workspaceID string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawServerURL))
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return nil, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/ws"
	} else if !strings.HasSuffix(u.Path, "/ws") {
		u.Path = strings.TrimRight(u.Path, "/") + "/v1/ws"
	}
	if workspaceID != "" {
		q := u.Query()
		if q.Get("workspace_id") == "" {
			q.Set("workspace_id", workspaceID)
			u.RawQuery = q.Encode()
		}
	}
	return u, nil
}

// ReadMessage reads the next complete text/binary WebSocket message, handling control frames automatically.
func (c *WSClient) ReadMessage(ctx context.Context) ([]byte, error) {
	var assembled []byte
	var currentOpcode byte

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}

		switch opcode {
		case 0x8: // Close
			_ = c.writeControlFrame(0x8, nil)
			return nil, io.EOF
		case 0x9: // Ping -> Pong
			if err := c.writeControlFrame(0xA, payload); err != nil {
				return nil, err
			}
			continue
		case 0xA: // Pong
			continue
		case 0x1, 0x2:
			if currentOpcode != 0 {
				return nil, errors.New("unexpected new data frame before continuation finished")
			}
			currentOpcode = opcode
			assembled = append(assembled[:0], payload...)
		case 0x0:
			if currentOpcode == 0 {
				return nil, errors.New("unexpected continuation frame")
			}
			if len(assembled)+len(payload) > maxWSFrameBytes {
				return nil, errors.New("websocket message too large")
			}
			assembled = append(assembled, payload...)
		default:
			return nil, fmt.Errorf("unsupported websocket opcode 0x%x", opcode)
		}

		if fin {
			out := make([]byte, len(assembled))
			copy(out, assembled)
			return out, nil
		}
	}
}

func (c *WSClient) readFrame() (bool, byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin := (hdr[0] & 0x80) != 0
	opcode := hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	if length > maxWSFrameBytes {
		return false, 0, nil, fmt.Errorf("websocket frame too large: %d", length)
	}

	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload := make([]byte, length)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

// WriteText sends a masked RFC 6455 text frame.
func (c *WSClient) WriteText(ctx context.Context, payload []byte) error {
	return c.writeMaskedFrame(ctx, 0x1, payload, wsWriteTimeout)
}

// WritePing sends a masked RFC 6455 ping control frame.
func (c *WSClient) WritePing(ctx context.Context) error {
	return c.writeMaskedFrame(ctx, 0x9, nil, wsControlTimeout)
}

func (c *WSClient) writeControlFrame(opcode byte, payload []byte) error {
	if len(payload) > 125 {
		payload = payload[:125]
	}
	return c.writeMaskedFrame(context.Background(), opcode, payload, wsControlTimeout)
}

func (c *WSClient) writeMaskedFrame(ctx context.Context, opcode byte, payload []byte, timeout time.Duration) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()

	if !c.open {
		return net.ErrClosed
	}

	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.conn.SetWriteDeadline(deadline)
	defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()

	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}

	n := len(payload)
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		header = append(header, 0x80|127)
		header = append(header, ext[:]...)
	}
	header = append(header, mask[:]...)

	frame := make([]byte, len(header)+n)
	copy(frame, header)
	for i := 0; i < n; i++ {
		frame[len(header)+i] = payload[i] ^ mask[i%4]
	}
	_, err := c.conn.Write(frame)
	return err
}

// Close sends a close frame (best-effort) and closes the underlying socket.
func (c *WSClient) Close() error {
	c.cmu.Lock()
	if !c.open {
		c.cmu.Unlock()
		return nil
	}
	c.open = false
	c.cmu.Unlock()

	_ = c.writeControlFrame(0x8, nil)
	return c.conn.Close()
}
