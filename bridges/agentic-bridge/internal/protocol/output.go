package protocol

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// MaxPlayableHTMLBytes caps playable HTML artifacts at 2 MiB.
	MaxPlayableHTMLBytes = 2 * 1024 * 1024
	// MaxPosterBytes caps optional cover image uploads at 5 MiB.
	MaxPosterBytes = 5 * 1024 * 1024
)

type ReplyKind string

const (
	ReplyText         ReplyKind = "text"
	ReplyPlayableHTML ReplyKind = "playable_html"
	ReplyPlayableURL  ReplyKind = "playable_url"
	ReplyA2UI         ReplyKind = "a2ui"
)

type ParsedReply struct {
	Kind              ReplyKind
	Caption           string
	Title             string
	Filename          string
	HTMLBytes         []byte
	PosterBytes       []byte
	PosterFilename    string
	PosterContentType string
	EntryURL          string
	AspectRatio       float64
	A2UI              map[string]any
}

var (
	htmlTitleTagRegex  = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	htmlFullDocRegex   = regexp.MustCompile(`(?i)(?:<!doctype\s+html|<html\b)`)
	fenceOpenLineRegex = regexp.MustCompile("(?m)^(`{3,})([^\\n]*)\\n")
	wsCollapseRegex    = regexp.MustCompile(`\s+`)
)

// ParseAgentOutput inspects $OPENIM_OUTPUT_DIR manifests (playable.json / index.html)
// and fenced directives in CLI stdout (openim-a2ui, openim-playable-url, openim-playable-html, or full HTML),
// falling back to plain text.
func ParseAgentOutput(stdoutText, outputDir string) ParsedReply {
	normalized := strings.TrimSpace(strings.ReplaceAll(stdoutText, "\r\n", "\n"))

	if strings.TrimSpace(outputDir) != "" {
		if manifestReply, ok := parseOutputDirManifest(outputDir, normalized); ok {
			return manifestReply
		}
	}

	if start, end, _, body, ok := findFencedBlock(normalized, "openim-a2ui"); ok {
		if a2uiReply, valid := parseA2UIJSON(body, stripSpan(normalized, start, end)); valid {
			return a2uiReply
		}
	}

	if start, end, _, body, ok := findFencedBlock(normalized, "openim-playable-url"); ok {
		if urlReply, valid := parsePlayableURLJSON(body, stripSpan(normalized, start, end)); valid {
			return urlReply
		}
		stripped := stripSpan(normalized, start, end)
		if stripped == "" {
			stripped = "网址仅支持 http:// 或 https:// 协议，已安全拦截。"
		}
		return ParsedReply{Kind: ReplyText, Caption: stripped}
	}

	if start, end, _, body, ok := findFencedBlock(normalized, "openim-playable-html"); ok {
		if htmlReply, valid := buildHTMLReply(body, stripSpan(normalized, start, end)); valid {
			return htmlReply
		}
	}

	if start, end, _, body, ok := findFencedBlock(normalized, "html"); ok && htmlFullDocRegex.MatchString(body) {
		if htmlReply, valid := buildHTMLReply(body, stripSpan(normalized, start, end)); valid {
			return htmlReply
		}
	}

	return ParsedReply{
		Kind:    ReplyText,
		Caption: normalized,
	}
}

type playableManifest struct {
	Mode        string  `json:"mode"`
	HTMLFile    string  `json:"html_file"`
	PosterFile  string  `json:"poster_file"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Caption     string  `json:"caption"`
	AspectRatio float64 `json:"aspect_ratio"`
}

func parseOutputDirManifest(outputDir, stdoutText string) (ParsedReply, bool) {
	manifestPath := filepath.Join(outputDir, "playable.json")
	if raw, err := os.ReadFile(manifestPath); err == nil {
		var m playableManifest
		if json.Unmarshal(raw, &m) == nil {
			aspect := NormalizeAspectRatio(m.AspectRatio)
			mode := strings.ToLower(strings.TrimSpace(m.Mode))
			if mode == "url" || (mode == "" && strings.TrimSpace(m.URL) != "") {
				if safeURL, host, ok := ValidatePlayableHTTPURL(m.URL); ok {
					title := strings.TrimSpace(m.Title)
					if title == "" {
						title = host
					}
					caption := strings.TrimSpace(m.Caption)
					if caption == "" {
						caption = stdoutText
					}
					if caption == "" {
						caption = fmt.Sprintf("已为你分享互动网页《%s》（%s），点击卡片即可在安全沙箱中打开。", title, host)
					}
					return ParsedReply{
						Kind:        ReplyPlayableURL,
						Caption:     caption,
						Title:       title,
						Filename:    host,
						EntryURL:    safeURL,
						AspectRatio: aspect,
					}, true
				}
				return ParsedReply{}, false
			}

			if mode == "html" || strings.TrimSpace(m.HTMLFile) != "" {
				htmlFile := strings.TrimSpace(m.HTMLFile)
				if htmlFile == "" {
					htmlFile = "index.html"
				}
				safePath, ok := ResolveSafeOutputFile(outputDir, htmlFile)
				if !ok {
					return ParsedReply{}, false
				}
				htmlBytes, err := readLimitedFile(safePath, MaxPlayableHTMLBytes)
				if err != nil || len(strings.TrimSpace(string(htmlBytes))) == 0 {
					return ParsedReply{}, false
				}
				title := strings.TrimSpace(m.Title)
				if title == "" {
					title = ExtractHTMLTitle(string(htmlBytes), strings.TrimSuffix(filepath.Base(safePath), filepath.Ext(safePath)))
				}
				caption := strings.TrimSpace(m.Caption)
				if caption == "" {
					caption = stdoutText
				}
				if caption == "" {
					caption = fmt.Sprintf("已为你生成互动网页《%s》，点击下方卡片即可在安全沙箱中打开。", title)
				}
				reply := ParsedReply{
					Kind:        ReplyPlayableHTML,
					Caption:     caption,
					Title:       title,
					Filename:    filepath.Base(safePath),
					HTMLBytes:   htmlBytes,
					AspectRatio: aspect,
				}
				attachPosterIfValid(&reply, outputDir, m.PosterFile)
				return reply, true
			}
		}
	}

	if indexPath, ok := ResolveSafeOutputFile(outputDir, "index.html"); ok {
		if htmlBytes, err := readLimitedFile(indexPath, MaxPlayableHTMLBytes); err == nil && len(strings.TrimSpace(string(htmlBytes))) > 0 {
			title := ExtractHTMLTitle(string(htmlBytes), "互动网页")
			caption := stdoutText
			if caption == "" || htmlFullDocRegex.MatchString(caption) {
				caption = fmt.Sprintf("已为你生成互动网页《%s》，点击下方卡片即可在安全沙箱中打开。", title)
			}
			reply := ParsedReply{
				Kind:        ReplyPlayableHTML,
				Caption:     caption,
				Title:       title,
				Filename:    "index.html",
				HTMLBytes:   htmlBytes,
				AspectRatio: 1.6,
			}
			for _, candidate := range []string{"poster.png", "poster.jpg", "poster.webp"} {
				if len(reply.PosterBytes) > 0 {
					break
				}
				attachPosterIfValid(&reply, outputDir, candidate)
			}
			return reply, true
		}
	}
	return ParsedReply{}, false
}

func attachPosterIfValid(reply *ParsedReply, outputDir, relPoster string) {
	relPoster = strings.TrimSpace(relPoster)
	if relPoster == "" {
		return
	}
	safePosterPath, ok := ResolveSafeOutputFile(outputDir, relPoster)
	if !ok {
		return
	}
	data, err := readLimitedFile(safePosterPath, MaxPosterBytes)
	if err != nil || len(data) == 0 {
		return
	}
	ct := detectImageContentType(safePosterPath, data)
	if !strings.HasPrefix(ct, "image/") {
		return
	}
	reply.PosterBytes = data
	reply.PosterFilename = filepath.Base(safePosterPath)
	reply.PosterContentType = ct
}

func detectImageContentType(filename string, data []byte) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return http.DetectContentType(data)
	}
}

// ResolveSafeOutputFile ensures relPath resolves strictly inside baseDir without path traversal.
func ResolveSafeOutputFile(baseDir, relPath string) (string, bool) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" || filepath.IsAbs(relPath) {
		return "", false
	}
	cleanRel := filepath.Clean(relPath)
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, cleanRel))
	if err != nil {
		return "", false
	}
	relCheck, err := filepath.Rel(absBase, absTarget)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", false
	}
	return absTarget, true
}

func readLimitedFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxBytes {
		return nil, fmt.Errorf("invalid or oversized file: %s", path)
	}
	return os.ReadFile(path)
}

func findFencedBlock(text string, tags ...string) (int, int, string, string, bool) {
	locs := fenceOpenLineRegex.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return 0, 0, "", "", false
	}
	wanted := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		wanted[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, loc := range locs {
		blockStart := loc[0]
		ticks := text[loc[2]:loc[3]]
		rawInfo := strings.TrimSpace(text[loc[4]:loc[5]])
		fields := strings.Fields(rawInfo)
		if len(fields) == 0 {
			continue
		}
		lang := strings.ToLower(fields[0])
		if _, ok := wanted[lang]; !ok {
			continue
		}
		bodyStart := loc[1]
		closeRe := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(ticks) + `[ \t]*$`)
		closeLoc := closeRe.FindStringIndex(text[bodyStart:])
		if closeLoc == nil {
			continue
		}
		bodyEnd := bodyStart + closeLoc[0]
		blockEnd := bodyStart + closeLoc[1]
		body := strings.TrimSuffix(text[bodyStart:bodyEnd], "\n")
		return blockStart, blockEnd, lang, body, true
	}
	return 0, 0, "", "", false
}

func stripSpan(text string, start, end int) string {
	before := strings.TrimSpace(text[:start])
	after := strings.TrimSpace(text[end:])
	switch {
	case before != "" && after != "":
		return before + "\n\n" + after
	case before != "":
		return before
	default:
		return after
	}
}

func parseA2UIJSON(body, proseCaption string) (ParsedReply, bool) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ParsedReply{}, false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil || raw == nil {
		return ParsedReply{}, false
	}
	tpl, ok := raw["template"].(map[string]any)
	if !ok || len(tpl) == 0 {
		return ParsedReply{}, false
	}
	nodeType, _ := tpl["type"].(string)
	if strings.TrimSpace(nodeType) == "" {
		return ParsedReply{}, false
	}
	data := map[string]any{}
	if rawData, exists := raw["data"]; exists && rawData != nil {
		dm, ok := rawData.(map[string]any)
		if !ok {
			return ParsedReply{}, false
		}
		data = dm
	}
	caption := strings.TrimSpace(proseCaption)
	if caption == "" {
		if c, ok := raw["caption"].(string); ok {
			caption = strings.TrimSpace(c)
		} else if t, ok := raw["text"].(string); ok {
			caption = strings.TrimSpace(t)
		}
	}
	return ParsedReply{
		Kind:    ReplyA2UI,
		Caption: caption,
		A2UI: map[string]any{
			"template": tpl,
			"data":     data,
		},
	}, true
}

func parsePlayableURLJSON(body, fallbackCaption string) (ParsedReply, bool) {
	var req struct {
		URL         string  `json:"url"`
		Title       string  `json:"title"`
		Caption     string  `json:"caption"`
		AspectRatio float64 `json:"aspect_ratio"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &req); err != nil {
		return ParsedReply{}, false
	}
	safeURL, host, ok := ValidatePlayableHTTPURL(req.URL)
	if !ok {
		return ParsedReply{}, false
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = host
	}
	caption := strings.TrimSpace(req.Caption)
	if caption == "" {
		caption = fallbackCaption
	}
	if caption == "" {
		caption = fmt.Sprintf("已为你分享互动网页《%s》（%s），点击卡片即可在安全沙箱中打开。", title, host)
	}
	return ParsedReply{
		Kind:        ReplyPlayableURL,
		Caption:     caption,
		Title:       title,
		Filename:    host,
		EntryURL:    safeURL,
		AspectRatio: NormalizeAspectRatio(req.AspectRatio),
	}, true
}

func buildHTMLReply(body, proseCaption string) (ParsedReply, bool) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || len(body) > MaxPlayableHTMLBytes {
		return ParsedReply{}, false
	}
	title := ExtractHTMLTitle(trimmed, "互动网页")
	caption := strings.TrimSpace(proseCaption)
	if caption == "" {
		caption = fmt.Sprintf("已为你生成互动网页《%s》，点击下方卡片即可在安全沙箱中打开。", title)
	}
	return ParsedReply{
		Kind:        ReplyPlayableHTML,
		Caption:     caption,
		Title:       title,
		Filename:    "page.html",
		HTMLBytes:   []byte(trimmed),
		AspectRatio: 1.6,
	}, true
}

// ValidatePlayableHTTPURL allows only http(s) URLs with a non-empty host and no oim_ses_ leakage.
func ValidatePlayableHTTPURL(raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(strings.ToLower(trimmed), "oim_ses_") {
		return "", "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", "", false
	}
	return parsed.String(), parsed.Host, true
}

// ExtractHTMLTitle extracts and cleans the HTML <title>, falling back gracefully.
func ExtractHTMLTitle(rawHTML, fallback string) string {
	if m := htmlTitleTagRegex.FindStringSubmatch(rawHTML); len(m) == 2 {
		cleaned := wsCollapseRegex.ReplaceAllString(html.UnescapeString(m[1]), " ")
		cleaned = strings.TrimSpace(cleaned)
		if cleaned != "" {
			return truncateRunes(cleaned, 48)
		}
	}
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		return "互动网页"
	}
	return truncateRunes(fallback, 48)
}

func NormalizeAspectRatio(v float64) float64 {
	if v <= 0 {
		return 1.6
	}
	if v < 0.5 {
		return 0.5
	}
	if v > 2.2 {
		return 2.2
	}
	return v
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}
