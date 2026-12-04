package protocol

import "testing"

func TestSanitizeStreamText_OpenProtocolFences(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty and whitespace",
			in:   "   \n\t  ",
			want: "",
		},
		{
			name: "plain text preserved",
			in:   "点击开始后，在 15 秒内观察模拟 K 线并买卖。",
			want: "点击开始后，在 15 秒内观察模拟 K 线并买卖。",
		},
		{
			name: "open openim-playable-html with caption",
			in:   "点击开始后，在 15 秒内观察模拟 K 线并买卖...\n\n```openim-playable-html\n<!DOCTYPE html>\n<html><head><title>K线</title></head>",
			want: "点击开始后，在 15 秒内观察模拟 K 线并买卖...\n\n正在生成互动网页…",
		},
		{
			name: "open openim-playable-html without caption",
			in:   "```openim-playable-html\n<div>loading</div>",
			want: "正在生成互动网页…",
		},
		{
			name: "open openim-playable-html header only",
			in:   "正在准备页面：\n```OPENIM-PLAYABLE-HTML",
			want: "正在准备页面：\n\n正在生成互动网页…",
		},
		{
			name: "open openim-playable-url",
			in:   "为你找到这个演示站点：\n\n```openim-playable-url\n{\"url\":\"https://example.com\"",
			want: "为你找到这个演示站点：\n\n正在生成互动网页卡片…",
		},
		{
			name: "open openim-a2ui",
			in:   "请投票选择今晚聚餐地点：\n\n```openim-a2ui\n{\"template\":{\"type\":\"column\"",
			want: "请投票选择今晚聚餐地点：\n\n正在生成交互卡片…",
		},
		{
			name: "open partial openim- prefix",
			in:   "稍等一下\n```openim-play",
			want: "稍等一下\n\n正在生成互动网页…",
		},
		{
			name: "open html with doctype on line 1",
			in:   "这是小游戏：\n```html\n<!doctype html>",
			want: "这是小游戏：\n\n正在生成互动网页…",
		},
		{
			name: "open html with head or style tag on line 1",
			in:   "```html\n<style>body{margin:0}</style>",
			want: "正在生成互动网页…",
		},
		{
			name: "open html with 2+ lines even without doctype yet",
			in:   "预览如下：\n```html\n<div class=\"app\">\n  <canvas id=\"c\"></canvas>",
			want: "预览如下：\n\n正在生成互动网页…",
		},
		{
			name: "open html single-line snippet preserved",
			in:   "示例：\n```html\n<div class=\"btn\">Click</div>",
			want: "示例：\n```html\n<div class=\"btn\">Click</div>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeStreamText(tc.in)
			if got != tc.want {
				t.Fatalf("SanitizeStreamText() =\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestSanitizeStreamText_ClosedFencesAndNormalCode(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "closed openim-playable-html",
			in:   "已生成：\n\n```openim-playable-html\n<!DOCTYPE html>\n<html><body>ok</body></html>\n```",
			want: "已生成：\n\n正在生成互动网页…",
		},
		{
			name: "closed full-doc html",
			in:   "已生成：\n\n```html\n<!DOCTYPE html>\n<html><head><title>App</title></head><body>Hi</body></html>\n```",
			want: "已生成：\n\n正在生成互动网页…",
		},
		{
			name: "closed small html snippet preserved",
			in:   "写法如下：\n\n```html\n<div class=\"card\">\n  <p>Hello</p>\n</div>\n```",
			want: "写法如下：\n\n```html\n<div class=\"card\">\n  <p>Hello</p>\n</div>\n```",
		},
		{
			name: "closed openim-playable-url with trailing text",
			in:   "```openim-playable-url\n{\"url\":\"https://example.com\"}\n```\n\n点击卡片打开。",
			want: "正在生成互动网页卡片…\n\n点击卡片打开。",
		},
		{
			name: "closed openim-a2ui",
			in:   "```openim-a2ui\n{\"template\":{\"type\":\"text\"}}\n```",
			want: "正在生成交互卡片…",
		},
		{
			name: "normal python and go blocks preserved",
			in:   "Python:\n```python\nprint('hi')\n```\n\nGo:\n```go\nfmt.Println(\"hi\")\n```",
			want: "Python:\n```python\nprint('hi')\n```\n\nGo:\n```go\nfmt.Println(\"hi\")\n```",
		},
		{
			name: "mixed normal code block then protocol block",
			in:   "用法：\n```go\nfmt.Println(1)\n```\n\n互动卡片：\n```openim-a2ui\n{\"template\":{\"type\":\"text\"}}",
			want: "用法：\n```go\nfmt.Println(1)\n```\n\n互动卡片：\n\n正在生成交互卡片…",
		},
		{
			name: "4-backtick outer markdown block protects inner protocol example",
			in:   "示例：\n````markdown\n```openim-playable-html\n<!DOCTYPE html>\n<html></html>\n```\n````",
			want: "示例：\n````markdown\n```openim-playable-html\n<!DOCTYPE html>\n<html></html>\n```\n````",
		},
		{
			name: "CRLF normalized for protocol block",
			in:   "说明\r\n\r\n```openim-playable-html\r\n<!DOCTYPE html>\r\n<html>\r\n",
			want: "说明\n\n正在生成互动网页…",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeStreamText(tc.in)
			if got != tc.want {
				t.Fatalf("SanitizeStreamText() =\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
