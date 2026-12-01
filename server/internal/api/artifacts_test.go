package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type spyArtifactStorage struct {
	inner api.ArtifactStorage
	mu    sync.Mutex
	puts  map[string]int
	opens map[string]int
}

func newSpyArtifactStorage(inner api.ArtifactStorage) *spyArtifactStorage {
	return &spyArtifactStorage{
		inner: inner,
		puts:  make(map[string]int),
		opens: make(map[string]int),
	}
}

func (s *spyArtifactStorage) Put(ctx context.Context, key string, r io.Reader) error {
	s.mu.Lock()
	s.puts[key]++
	s.mu.Unlock()
	return s.inner.Put(ctx, key, r)
}

func (s *spyArtifactStorage) OpenReadSeeker(ctx context.Context, key string) (io.ReadSeekCloser, api.ArtifactObjectInfo, error) {
	s.mu.Lock()
	s.opens[key]++
	s.mu.Unlock()
	return s.inner.OpenReadSeeker(ctx, key)
}

func (s *spyArtifactStorage) Stat(ctx context.Context, key string) (api.ArtifactObjectInfo, error) {
	return s.inner.Stat(ctx, key)
}

func (s *spyArtifactStorage) Delete(ctx context.Context, key string) error {
	return s.inner.Delete(ctx, key)
}

func (s *spyArtifactStorage) putCount(suffix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for k, n := range s.puts {
		if strings.HasSuffix(k, suffix) {
			total += n
		}
	}
	return total
}

func TestLocalArtifactStorageCRUDAndPathTraversal(t *testing.T) {
	dir, err := os.MkdirTemp("", "openim-local-storage-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatalf("RemoveAll failed (handle leak?): %v", err)
		}
	}()

	st, err := api.NewLocalArtifactStorage(dir)
	if err != nil {
		t.Fatalf("NewLocalArtifactStorage: %v", err)
	}
	ctx := context.Background()

	// Reject path traversal and malformed keys.
	badKeys := []string{"", ".", "..", "../escape.bin", "/abs/path.bin", `..\win.bin`, "ws/../../escape.bin", "bad\x00key"}
	for _, k := range badKeys {
		if err := st.Put(ctx, k, strings.NewReader("x")); err == nil {
			t.Fatalf("expected error for bad key %q", k)
		}
		if _, _, err := st.OpenReadSeeker(ctx, k); err == nil {
			t.Fatalf("expected OpenReadSeeker error for bad key %q", k)
		}
	}

	// Put -> Stat -> OpenReadSeeker -> Delete
	key := "ws_default/room_1/art_test.bin"
	payload := []byte("hello-zero-copy-artifact")
	if err := st.Put(ctx, key, bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	info, err := st.Stat(ctx, key)
	if err != nil || info.Size != int64(len(payload)) {
		t.Fatalf("Stat: info=%+v err=%v", info, err)
	}
	rs, openInfo, err := st.OpenReadSeeker(ctx, key)
	if err != nil {
		t.Fatalf("OpenReadSeeker: %v", err)
	}
	if openInfo.Size != int64(len(payload)) {
		_ = rs.Close()
		t.Fatalf("expected size %d, got %d", len(payload), openInfo.Size)
	}
	if _, err := rs.Seek(6, io.SeekStart); err != nil {
		_ = rs.Close()
		t.Fatalf("Seek: %v", err)
	}
	tail, err := io.ReadAll(rs)
	_ = rs.Close()
	if err != nil || string(tail) != "zero-copy-artifact" {
		t.Fatalf("ReadAll after Seek: tail=%q err=%v", tail, err)
	}

	if err := st.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Stat(ctx, key); err == nil {
		t.Fatalf("expected Stat error after Delete")
	}
}

func TestArtifactZeroCopyRange206AndZeroHandleLeaks(t *testing.T) {
	artDir, err := os.MkdirTemp("", "openim-art-handles-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}

	store, err := pebble.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open pebble: %v", err)
	}
	drivers := &ports.Drivers{Store: store, Cache: memory.NewCache(), Broker: memory.NewBroker()}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("new kernel: %v", err)
	}
	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir: artDir,
		RateLimit:   api.RateLimitConfig{Enabled: api.BoolPtr(false)},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	defer func() {
		ts.Close()
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
	}()

	meTok, _, err := a.IssueSessionToken("u_me", "Me", time.Hour)
	if err != nil {
		t.Fatalf("IssueSessionToken: %v", err)
	}
	createRoom := func() {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms", strings.NewReader(`{"room_id":"room_stream","title":"Stream"}`))
		req.Header.Set("Authorization", "Bearer "+meTok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("create room failed: resp=%v err=%v", resp, err)
		}
		_ = resp.Body.Close()
	}
	createRoom()

	// Upload video/mp4 (inline) and image/svg+xml (must stay attachment!)
	upload := func(ct, fn string, body []byte) string {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms/room_stream/artifacts", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+meTok)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-Filename", fn)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("upload %s failed: resp=%v err=%v", fn, resp, err)
		}
		defer resp.Body.Close()
		var res struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		return res.URL
	}

	mp4Data := bytes.Repeat([]byte("0123456789ABCDEF"), 256) // 4096 bytes
	mp4URL := upload("video/mp4", "clip.mp4", mp4Data)
	svgURL := upload("image/svg+xml", "vector.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))

	// Range 206 test on mp4
	rngReq, _ := http.NewRequest(http.MethodGet, ts.URL+mp4URL, nil)
	rngReq.Header.Set("Authorization", "Bearer "+meTok)
	rngReq.Header.Set("Range", "bytes=100-199")
	rngResp, err := http.DefaultClient.Do(rngReq)
	if err != nil {
		t.Fatalf("range get: %v", err)
	}
	rngBody, _ := io.ReadAll(rngResp.Body)
	_ = rngResp.Body.Close()
	if rngResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206, got %d", rngResp.StatusCode)
	}
	if !bytes.Equal(rngBody, mp4Data[100:200]) {
		t.Fatalf("range payload mismatch")
	}
	if rngResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if cd := rngResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
		t.Fatalf("expected inline Content-Disposition for video/mp4, got %q", cd)
	}

	// Dangerous active MIME type (SVG) must stay attachment
	svgReq, _ := http.NewRequest(http.MethodGet, ts.URL+svgURL, nil)
	svgReq.Header.Set("Authorization", "Bearer "+meTok)
	svgResp, err := http.DefaultClient.Do(svgReq)
	if err != nil {
		t.Fatalf("svg get: %v", err)
	}
	_, _ = io.Copy(io.Discard, svgResp.Body)
	_ = svgResp.Body.Close()
	if cd := svgResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("expected attachment Content-Disposition for svg, got %q", cd)
	}

	// Critical on Windows: all file handles opened by OpenReadSeeker must be closed so RemoveAll succeeds!
	if err := os.RemoveAll(artDir); err != nil {
		t.Fatalf("os.RemoveAll(artDir) failed due to leaked file handle: %v", err)
	}
}

func makeTestImageBytes(t *testing.T, w, h int, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(w, 1)),
				G: uint8((y * 255) / max(h, 1)),
				B: 180,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	switch format {
	case "png":
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("png.Encode: %v", err)
		}
	case "jpeg":
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatalf("jpeg.Encode: %v", err)
		}
	default:
		t.Fatalf("unknown format %s", format)
	}
	return buf.Bytes()
}

func TestArtifactThumbnailPureGoResizeCacheAndFallback(t *testing.T) {
	artDir := t.TempDir()
	localStorage, err := api.NewLocalArtifactStorage(artDir)
	if err != nil {
		t.Fatalf("NewLocalArtifactStorage: %v", err)
	}
	spy := newSpyArtifactStorage(localStorage)

	store, err := pebble.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open pebble: %v", err)
	}
	drivers := &ports.Drivers{Store: store, Cache: memory.NewCache(), Broker: memory.NewBroker()}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("new kernel: %v", err)
	}
	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactStorage: spy,
		RateLimit:       api.RateLimitConfig{Enabled: api.BoolPtr(false)},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	defer func() {
		ts.Close()
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
	}()

	meTok, _, _ := a.IssueSessionToken("u_me", "Me", time.Hour)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms", strings.NewReader(`{"room_id":"room_thumb","title":"Thumbs"}`))
	req.Header.Set("Authorization", "Bearer "+meTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create room: resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	upload := func(ct, fn string, data []byte) (string, string) {
		upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms/room_thumb/artifacts", bytes.NewReader(data))
		upReq.Header.Set("Authorization", "Bearer "+meTok)
		upReq.Header.Set("Content-Type", ct)
		upReq.Header.Set("X-Filename", fn)
		upResp, err := http.DefaultClient.Do(upReq)
		if err != nil || upResp.StatusCode != http.StatusCreated {
			t.Fatalf("upload %s: resp=%v err=%v", fn, upResp, err)
		}
		defer upResp.Body.Close()
		var out struct {
			ArtifactID string `json:"artifact_id"`
			URL        string `json:"url"`
		}
		_ = json.NewDecoder(upResp.Body).Decode(&out)
		return out.ArtifactID, out.URL
	}

	getBytes := func(path string) (int, http.Header, []byte) {
		gReq, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		gReq.Header.Set("Authorization", "Bearer "+meTok)
		gResp, err := http.DefaultClient.Do(gReq)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer gResp.Body.Close()
		b, _ := io.ReadAll(gResp.Body)
		return gResp.StatusCode, gResp.Header, b
	}

	t.Run("wide PNG downscales proportionally and caches", func(t *testing.T) {
		rawPNG := makeTestImageBytes(t, 800, 400, "png")
		artID, artURL := upload("image/png; charset=binary", "wide.png", rawPNG)

		code, hdr, thumbBytes := getBytes(artURL + "?thumb=1")
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		if hdr.Get("Content-Type") != "image/png" {
			t.Fatalf("expected image/png, got %q", hdr.Get("Content-Type"))
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("expected nosniff")
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(thumbBytes))
		if err != nil {
			t.Fatalf("decode thumb png: %v", err)
		}
		if cfg.Width != 320 || cfg.Height != 160 {
			t.Fatalf("expected 320x160 thumbnail, got %dx%d", cfg.Width, cfg.Height)
		}
		thumbFile := filepath.Join(artDir, "ws_default", "room_thumb", artID+".thumb.png")
		if _, err := os.Stat(thumbFile); err != nil {
			t.Fatalf("expected cached thumb file at %s: %v", thumbFile, err)
		}

		// Second request (?thumb=true) must hit cached thumbnail without re-putting.
		putsBefore := spy.putCount(".thumb.png")
		code2, _, thumbBytes2 := getBytes(artURL + "?thumb=true")
		if code2 != http.StatusOK || !bytes.Equal(thumbBytes, thumbBytes2) {
			t.Fatalf("expected cached thumb hit, code=%d", code2)
		}
		if putsAfter := spy.putCount(".thumb.png"); putsAfter != putsBefore {
			t.Fatalf("expected no additional thumb Put on cache hit: before=%d after=%d", putsBefore, putsAfter)
		}
	})

	t.Run("tall JPEG downscales proportionally", func(t *testing.T) {
		rawJPG := makeTestImageBytes(t, 300, 640, "jpeg")
		_, artURL := upload("image/jpeg", "tall.jpg", rawJPG)

		code, hdr, thumbBytes := getBytes(artURL + "?thumb=1")
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		if hdr.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("expected image/jpeg, got %q", hdr.Get("Content-Type"))
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(thumbBytes))
		if err != nil {
			t.Fatalf("decode thumb jpeg: %v", err)
		}
		if cfg.Width != 150 || cfg.Height != 320 {
			t.Fatalf("expected 150x320 thumbnail, got %dx%d", cfg.Width, cfg.Height)
		}
	})

	t.Run("small PNG does not upscale", func(t *testing.T) {
		smallPNG := makeTestImageBytes(t, 120, 80, "png")
		_, artURL := upload("image/png", "small.png", smallPNG)

		code, _, thumbBytes := getBytes(artURL + "?thumb=1")
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(thumbBytes))
		if err != nil {
			t.Fatalf("decode small thumb: %v", err)
		}
		if cfg.Width != 120 || cfg.Height != 80 {
			t.Fatalf("expected 120x80 (no upscale), got %dx%d", cfg.Width, cfg.Height)
		}
	})

	t.Run("non-image and corrupt image gracefully fall back to original", func(t *testing.T) {
		txtData := []byte("plain text document bytes")
		_, txtURL := upload("text/plain", "note.txt", txtData)
		code, hdr, gotTxt := getBytes(txtURL + "?thumb=1")
		if code != http.StatusOK || !bytes.Equal(gotTxt, txtData) {
			t.Fatalf("expected fallback original txt, code=%d", code)
		}
		if !strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment;") {
			t.Fatalf("expected attachment disposition on fallback txt, got %q", hdr.Get("Content-Disposition"))
		}

		corruptPNG := []byte("not-a-valid-png-header-at-all")
		_, corruptURL := upload("image/png", "broken.png", corruptPNG)
		code2, _, gotCorrupt := getBytes(corruptURL + "?thumb=1")
		if code2 != http.StatusOK || !bytes.Equal(gotCorrupt, corruptPNG) {
			t.Fatalf("expected graceful fallback on corrupt png, code=%d", code2)
		}
	})
}

func TestArtifactHTMLServedAsAttachmentNoSniff(t *testing.T) {
	artDir := t.TempDir()
	store, err := pebble.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open pebble: %v", err)
	}
	drivers := &ports.Drivers{Store: store, Cache: memory.NewCache(), Broker: memory.NewBroker()}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("new kernel: %v", err)
	}
	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir: artDir,
		RateLimit:   api.RateLimitConfig{Enabled: api.BoolPtr(false)},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	defer func() {
		ts.Close()
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
	}()

	meTok, _, err := a.IssueSessionToken("u_me", "Me", time.Hour)
	if err != nil {
		t.Fatalf("IssueSessionToken u_me: %v", err)
	}
	outsiderTok, _, err := a.IssueSessionToken("u_outsider", "Outsider", time.Hour)
	if err != nil {
		t.Fatalf("IssueSessionToken u_outsider: %v", err)
	}

	cReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms", strings.NewReader(`{"room_id":"room_html","title":"HTML Room"}`))
	cReq.Header.Set("Authorization", "Bearer "+meTok)
	cReq.Header.Set("Content-Type", "application/json")
	cResp, err := http.DefaultClient.Do(cReq)
	if err != nil || cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create room failed: resp=%v err=%v", cResp, err)
	}
	_ = cResp.Body.Close()

	htmlBytes := []byte("<!doctype html><html><head><title>Demo</title></head><body><script>alert(1)</script></body></html>")
	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/rooms/room_html/artifacts", bytes.NewReader(htmlBytes))
	upReq.Header.Set("Authorization", "Bearer "+meTok)
	upReq.Header.Set("Content-Type", "text/html; charset=utf-8")
	upReq.Header.Set("X-Filename", "game.html")
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil || upResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload html failed: resp=%v err=%v", upResp, err)
	}
	var upOut struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(upResp.Body).Decode(&upOut)
	_ = upResp.Body.Close()

	dlReq, _ := http.NewRequest(http.MethodGet, ts.URL+upOut.URL, nil)
	dlReq.Header.Set("Authorization", "Bearer "+meTok)
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("download html: %v", err)
	}
	gotBody, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()

	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for room member, got %d", dlResp.StatusCode)
	}
	if cd := dlResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("HTML artifact must keep Content-Disposition=attachment to block same-origin XSS, got %q", cd)
	}
	if nosniff := dlResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", nosniff)
	}
	if !bytes.Equal(gotBody, htmlBytes) {
		t.Fatalf("downloaded HTML mismatch: got %q", string(gotBody))
	}

	outReq, _ := http.NewRequest(http.MethodGet, ts.URL+upOut.URL, nil)
	outReq.Header.Set("Authorization", "Bearer "+outsiderTok)
	outResp, err := http.DefaultClient.Do(outReq)
	if err != nil {
		t.Fatalf("outsider download html: %v", err)
	}
	_ = outResp.Body.Close()
	if outResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member downloading HTML artifact, got %d", outResp.StatusCode)
	}
}
