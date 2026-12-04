package protocol

import (
	"regexp"
	"strings"
)

const (
	streamPlaceholderPlayableHTML = "正在生成互动网页…"
	streamPlaceholderPlayableURL  = "正在生成互动网页卡片…"
	streamPlaceholderA2UI         = "正在生成交互卡片…"
)

var (
	htmlDocTagRegex     = regexp.MustCompile(`(?i)(?:<!doctype|<html\b)`)
	htmlOpenDocTagRegex = regexp.MustCompile(`(?i)(?:<!doctype|<html\b|<head\b|<style\b|<body\b)`)
)

// SanitizeStreamText suppresses raw protocol fenced blocks (open or closed) during
// live streaming so clients never flash raw HTML or protocol JSON before the final
// parsed card is committed. Normal prose and non-protocol code blocks are preserved.
func SanitizeStreamText(fullText string) string {
	if strings.TrimSpace(fullText) == "" {
		return ""
	}
	normalized := strings.ReplaceAll(fullText, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	type segment struct {
		isPlaceholder bool
		text          string
	}

	var segments []segment
	var textBuf []string
	replaced := false

	flushText := func() {
		if len(textBuf) == 0 {
			return
		}
		segments = append(segments, segment{text: strings.Join(textBuf, "\n")})
		textBuf = nil
	}

	inFence := false
	fenceTicks := 0
	fenceLang := ""
	var fenceLines []string

	for _, line := range lines {
		if !inFence {
			if ticks, lang, ok := parseFenceOpenLine(line); ok {
				inFence = true
				fenceTicks = ticks
				fenceLang = lang
				fenceLines = []string{line}
				continue
			}
			textBuf = append(textBuf, line)
			continue
		}

		if isFenceCloseLine(line, fenceTicks) {
			body := ""
			if len(fenceLines) > 1 {
				body = strings.Join(fenceLines[1:], "\n")
			}
			if placeholder, suppress := protocolBlockPlaceholder(fenceLang, body, false); suppress {
				flushText()
				segments = append(segments, segment{isPlaceholder: true, text: placeholder})
				replaced = true
			} else {
				textBuf = append(textBuf, fenceLines...)
				textBuf = append(textBuf, line)
			}
			inFence = false
			fenceTicks = 0
			fenceLang = ""
			fenceLines = nil
			continue
		}

		fenceLines = append(fenceLines, line)
	}

	// Handle an unclosed (still-streaming) fenced block at EOF.
	if inFence {
		body := ""
		if len(fenceLines) > 1 {
			body = strings.Join(fenceLines[1:], "\n")
		}
		if placeholder, suppress := protocolBlockPlaceholder(fenceLang, body, true); suppress {
			flushText()
			segments = append(segments, segment{isPlaceholder: true, text: placeholder})
			replaced = true
		} else {
			textBuf = append(textBuf, fenceLines...)
		}
	}

	if !replaced {
		return fullText
	}
	flushText()

	var out []string
	for _, seg := range segments {
		trimmed := strings.TrimSpace(seg.text)
		if trimmed == "" {
			continue
		}
		if seg.isPlaceholder && len(out) > 0 && out[len(out)-1] == trimmed {
			continue
		}
		out = append(out, trimmed)
	}
	return strings.Join(out, "\n\n")
}

func parseFenceOpenLine(line string) (ticks int, lang string, ok bool) {
	trimmedLeft := strings.TrimLeft(line, " \t")
	if len(trimmedLeft) < 3 || trimmedLeft[0] != '`' {
		return 0, "", false
	}
	i := 0
	for i < len(trimmedLeft) && trimmedLeft[i] == '`' {
		i++
	}
	if i < 3 {
		return 0, "", false
	}
	rest := trimmedLeft[i:]
	// CommonMark info strings for backtick fences cannot contain backticks.
	if strings.ContainsRune(rest, '`') {
		return 0, "", false
	}
	fields := strings.Fields(strings.TrimSpace(rest))
	if len(fields) > 0 {
		lang = strings.ToLower(fields[0])
	}
	return i, lang, true
}

func isFenceCloseLine(line string, minTicks int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < minTicks {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '`' {
			return false
		}
	}
	return true
}

func protocolBlockPlaceholder(lang, body string, isOpen bool) (string, bool) {
	switch lang {
	case "openim-playable-html":
		return streamPlaceholderPlayableHTML, true
	case "openim-playable-url":
		return streamPlaceholderPlayableURL, true
	case "openim-a2ui":
		return streamPlaceholderA2UI, true
	case "html":
		if htmlDocTagRegex.MatchString(body) {
			return streamPlaceholderPlayableHTML, true
		}
		if isOpen && (countEffectiveBodyLines(body) >= 2 || htmlOpenDocTagRegex.MatchString(body)) {
			return streamPlaceholderPlayableHTML, true
		}
		return "", false
	}
	if isOpen && strings.HasPrefix(lang, "openim-") {
		switch {
		case strings.HasPrefix(lang, "openim-playable-u"):
			return streamPlaceholderPlayableURL, true
		case strings.HasPrefix(lang, "openim-a2"):
			return streamPlaceholderA2UI, true
		default:
			return streamPlaceholderPlayableHTML, true
		}
	}
	return "", false
}

func countEffectiveBodyLines(body string) int {
	trimmed := strings.TrimRight(body, "\n")
	if trimmed == "" {
		return 0
	}
	return strings.Count(trimmed, "\n") + 1
}
