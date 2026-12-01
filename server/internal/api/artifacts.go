package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

const (
	defaultMaxArtifactBytes = 10 << 20 // 10 MiB
	maxThumbDimension       = 320
	maxThumbSourcePixels    = 64_000_000
	thumbLockShards         = 64
)

type ArtifactStore struct {
	storage   ArtifactStorage
	maxBytes  int64
	thumbMu   [thumbLockShards]sync.Mutex
}

type artifactMeta struct {
	ArtifactID  string `json:"artifact_id"`
	WorkspaceID string `json:"workspace_id"`
	RoomID      string `json:"room_id"`
	UploaderID  string `json:"uploader_id"`
	ContentType string `json:"content_type"`
	Filename    string `json:"filename"`
	Size        int64  `json:"size"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

func NewArtifactStore(dir string, maxBytes int64) (*ArtifactStore, error) {
	storage, err := NewLocalArtifactStorage(dir)
	if err != nil {
		return nil, err
	}
	return NewArtifactStoreWithStorage(storage, maxBytes)
}

func NewArtifactStoreWithStorage(storage ArtifactStorage, maxBytes int64) (*ArtifactStore, error) {
	if storage == nil {
		return nil, errors.New("artifact storage is required")
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxArtifactBytes
	}
	return &ArtifactStore{
		storage:  storage,
		maxBytes: maxBytes,
	}, nil
}

func artifactObjectKey(wsID, roomID, artifactID, suffix string) string {
	return path.Join(sanitizeSegment(wsID), sanitizeSegment(roomID), artifactID+suffix)
}

func thumbShardIndex(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % thumbLockShards)
}

func (s *Server) handleUploadArtifact(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	wsID := r.URL.Query().Get("workspace_id")
	if wsID == "" {
		wsID = "ws_default"
	}
	room, ok, err := s.kernel.GetRoom(r.Context(), wsID, roomID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, domain.ErrRoomNotFound)
		return
	}
	if !isRoomMember(room, p.ActorID) {
		writeErr(w, http.StatusForbidden, domain.ErrNotRoomMember)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.artifacts.maxBytes+64*1024)
	var data []byte
	contentType := r.Header.Get("Content-Type")
	filename := filepath.Base(strings.TrimSpace(r.Header.Get("X-Filename")))

	if strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		if err := r.ParseMultipartForm(s.artifacts.maxBytes); err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, domain.ErrArtifactTooLarge)
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		defer func() { _ = file.Close() }()
		limited := io.LimitReader(file, s.artifacts.maxBytes+1)
		data, err = io.ReadAll(limited)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if hdr != nil {
			if filename == "" || filename == "." {
				filename = filepath.Base(hdr.Filename)
			}
			if ct := hdr.Header.Get("Content-Type"); ct != "" {
				contentType = ct
			}
		}
	} else {
		limited := io.LimitReader(r.Body, s.artifacts.maxBytes+1)
		data, err = io.ReadAll(limited)
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, domain.ErrArtifactTooLarge)
			return
		}
	}

	if int64(len(data)) > s.artifacts.maxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, domain.ErrArtifactTooLarge)
		return
	}
	if contentType == "" || strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		contentType = http.DetectContentType(data)
	}

	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	artifactID := "art_" + hex.EncodeToString(rnd[:])
	if filename == "" || filename == "." || filename == "/" {
		filename = artifactID
	}

	blobKey := artifactObjectKey(wsID, roomID, artifactID, ".bin")
	metaKey := artifactObjectKey(wsID, roomID, artifactID, ".json")
	if err := s.artifacts.storage.Put(r.Context(), blobKey, bytes.NewReader(data)); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	meta := artifactMeta{
		ArtifactID:  artifactID,
		WorkspaceID: wsID,
		RoomID:      roomID,
		UploaderID:  p.ActorID,
		ContentType: contentType,
		Filename:    filename,
		Size:        int64(len(data)),
		CreatedAtMs: time.Now().UnixMilli(),
	}
	metaRaw, _ := json.Marshal(meta)
	if err := s.artifacts.storage.Put(r.Context(), metaKey, bytes.NewReader(metaRaw)); err != nil {
		_ = s.artifacts.storage.Delete(context.Background(), blobKey)
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"artifact_id":  artifactID,
		"room_id":      roomID,
		"filename":     filename,
		"content_type": contentType,
		"size":         meta.Size,
		"url":          "/v1/rooms/" + roomID + "/artifacts/" + artifactID,
	})
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	artifactID := sanitizeSegment(r.PathValue("artifactId"))
	wsID := r.URL.Query().Get("workspace_id")
	if wsID == "" {
		wsID = "ws_default"
	}

	room, ok, err := s.kernel.GetRoom(r.Context(), wsID, roomID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, domain.ErrRoomNotFound)
		return
	}
	if !isRoomMember(room, p.ActorID) {
		writeErr(w, http.StatusForbidden, domain.ErrNotRoomMember)
		return
	}

	blobKey := artifactObjectKey(wsID, roomID, artifactID, ".bin")
	metaKey := artifactObjectKey(wsID, roomID, artifactID, ".json")

	var meta artifactMeta
	if metaRS, _, mErr := s.artifacts.storage.OpenReadSeeker(r.Context(), metaKey); mErr == nil {
		rawMeta, readErr := io.ReadAll(io.LimitReader(metaRS, 64*1024))
		_ = metaRS.Close()
		if readErr == nil {
			_ = json.Unmarshal(rawMeta, &meta)
		}
	}

	ct := meta.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	name := sanitizeSegment(meta.Filename)
	if name == "" {
		name = artifactID
	}
	var modTime time.Time
	if meta.CreatedAtMs > 0 {
		modTime = time.UnixMilli(meta.CreatedAtMs)
	}

	thumbQ := strings.TrimSpace(r.URL.Query().Get("thumb"))
	if thumbQ == "1" || strings.EqualFold(thumbQ, "true") {
		baseCT := baseMediaType(ct)
		if baseCT == "image/png" || baseCT == "image/jpeg" {
			if s.serveArtifactThumbnail(w, r, wsID, roomID, artifactID, blobKey, baseCT, name, modTime) {
				return
			}
		}
	}

	rs, info, err := s.artifacts.storage.OpenReadSeeker(r.Context(), blobKey)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	defer func() { _ = rs.Close() }()

	if modTime.IsZero() {
		modTime = info.ModTime
	}

	disp := "attachment"
	if isSafeInlineMediaType(ct) {
		disp = "inline"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, strings.ReplaceAll(name, `"`, "")))
	http.ServeContent(w, r, name, modTime, rs)
}

func (s *Server) serveArtifactThumbnail(
	w http.ResponseWriter,
	r *http.Request,
	wsID, roomID, artifactID, blobKey, baseCT, origName string,
	modTime time.Time,
) bool {
	thumbExt := ".thumb.png"
	if baseCT == "image/jpeg" {
		thumbExt = ".thumb.jpg"
	}
	thumbKey := artifactObjectKey(wsID, roomID, artifactID, thumbExt)
	thumbName := "thumb_" + origName

	serveFromCache := func() bool {
		trs, tinfo, err := s.artifacts.storage.OpenReadSeeker(r.Context(), thumbKey)
		if err != nil {
			return false
		}
		defer func() { _ = trs.Close() }()
		mt := modTime
		if mt.IsZero() {
			mt = tinfo.ModTime
		}
		w.Header().Set("Content-Type", baseCT)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, strings.ReplaceAll(thumbName, `"`, "")))
		http.ServeContent(w, r, thumbName, mt, trs)
		return true
	}

	if serveFromCache() {
		return true
	}

	mu := &s.artifacts.thumbMu[thumbShardIndex(thumbKey)]
	mu.Lock()
	if serveFromCache() {
		mu.Unlock()
		return true
	}

	ors, _, err := s.artifacts.storage.OpenReadSeeker(r.Context(), blobKey)
	if err != nil {
		mu.Unlock()
		return false
	}

	cfg, _, cfgErr := image.DecodeConfig(io.LimitReader(ors, s.artifacts.maxBytes+1))
	if cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxThumbSourcePixels {
		_ = ors.Close()
		mu.Unlock()
		return false
	}
	if _, err := ors.Seek(0, io.SeekStart); err != nil {
		_ = ors.Close()
		mu.Unlock()
		return false
	}

	srcImg, _, decErr := image.Decode(io.LimitReader(ors, s.artifacts.maxBytes+1))
	if decErr != nil {
		_ = ors.Close()
		mu.Unlock()
		return false
	}

	// Only downscale; keep images already <= 320px crisp without upscaling or lossy recompression.
	if cfg.Width <= maxThumbDimension && cfg.Height <= maxThumbDimension {
		if _, err := ors.Seek(0, io.SeekStart); err != nil {
			_ = ors.Close()
			mu.Unlock()
			return false
		}
		putErr := s.artifacts.storage.Put(r.Context(), thumbKey, ors)
		_ = ors.Close()
		if putErr != nil {
			mu.Unlock()
			return false
		}
		ok := serveFromCache()
		mu.Unlock()
		return ok
	}
	_ = ors.Close()

	dstW, dstH := fitThumbDimensions(cfg.Width, cfg.Height, maxThumbDimension)
	dstImg := resizeBilinear(srcImg, dstW, dstH)

	var buf bytes.Buffer
	switch baseCT {
	case "image/jpeg":
		if err := jpeg.Encode(&buf, dstImg, &jpeg.Options{Quality: 85}); err != nil {
			mu.Unlock()
			return false
		}
	default:
		if err := png.Encode(&buf, dstImg); err != nil {
			mu.Unlock()
			return false
		}
	}

	if err := s.artifacts.storage.Put(r.Context(), thumbKey, bytes.NewReader(buf.Bytes())); err != nil {
		mu.Unlock()
		return false
	}
	ok := serveFromCache()
	mu.Unlock()
	return ok
}

func fitThumbDimensions(srcW, srcH, maxDim int) (int, int) {
	if srcW <= maxDim && srcH <= maxDim {
		return srcW, srcH
	}
	var dstW, dstH int
	if srcW >= srcH {
		dstW = maxDim
		dstH = int(math.Round(float64(srcH) * float64(maxDim) / float64(srcW)))
	} else {
		dstH = maxDim
		dstW = int(math.Round(float64(srcW) * float64(maxDim) / float64(srcH)))
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	return dstW, dstH
}

func resizeBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}

	sample := func(sx, sy int) color.RGBA {
		return color.RGBAModel.Convert(src.At(bounds.Min.X+sx, bounds.Min.Y+sy)).(color.RGBA)
	}

	for y := 0; y < dstH; y++ {
		gy := (float64(y)+0.5)*float64(srcH)/float64(dstH) - 0.5
		if gy < 0 {
			gy = 0
		} else if gy > float64(srcH-1) {
			gy = float64(srcH - 1)
		}
		y0 := int(math.Floor(gy))
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := gy - float64(y0)
		iy := 1.0 - fy

		for x := 0; x < dstW; x++ {
			gx := (float64(x)+0.5)*float64(srcW)/float64(dstW) - 0.5
			if gx < 0 {
				gx = 0
			} else if gx > float64(srcW-1) {
				gx = float64(srcW - 1)
			}
			x0 := int(math.Floor(gx))
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			fx := gx - float64(x0)
			ix := 1.0 - fx

			c00 := sample(x0, y0)
			c10 := sample(x1, y0)
			c01 := sample(x0, y1)
			c11 := sample(x1, y1)

			w00 := ix * iy
			w10 := fx * iy
			w01 := ix * fy
			w11 := fx * fy

			r := uint8(math.Round(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11))
			g := uint8(math.Round(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11))
			b := uint8(math.Round(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11))
			a := uint8(math.Round(float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11))
			dst.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
	}
	return dst
}

func baseMediaType(ct string) string {
	return strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
}

func isSafeInlineMediaType(ct string) bool {
	switch baseMediaType(ct) {
	case "image/png", "image/jpeg", "image/webp", "image/gif",
		"video/mp4", "video/webm",
		"audio/webm", "audio/ogg", "audio/mp4", "audio/mpeg", "audio/wav", "audio/x-wav",
		"application/pdf":
		return true
	default:
		return false
	}
}

func sanitizeSegment(s string) string {
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "..", "_")
	return s
}
