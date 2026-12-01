package api

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ArtifactObjectInfo describes a stored artifact object.
type ArtifactObjectInfo struct {
	Key     string
	Size    int64
	ModTime time.Time
}

// ArtifactStorage abstracts blob/meta/thumbnail storage so LocalArtifactStorage
// can later be swapped for S3/OSS-compatible object storage without changing handlers.
type ArtifactStorage interface {
	Put(ctx context.Context, key string, r io.Reader) error
	OpenReadSeeker(ctx context.Context, key string) (io.ReadSeekCloser, ArtifactObjectInfo, error)
	Stat(ctx context.Context, key string) (ArtifactObjectInfo, error)
	Delete(ctx context.Context, key string) error
}

// LocalArtifactStorage stores artifacts on the local filesystem using atomic
// temp-file writes and strict path-traversal containment.
type LocalArtifactStorage struct {
	dir string
}

var _ ArtifactStorage = (*LocalArtifactStorage)(nil)

func NewLocalArtifactStorage(dir string) (*LocalArtifactStorage, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "./data/artifacts"
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, err
	}
	return &LocalArtifactStorage{dir: absDir}, nil
}

func (s *LocalArtifactStorage) resolveKey(key string) (string, error) {
	if s == nil || s.dir == "" {
		return "", errors.New("artifact storage is not initialized")
	}
	cleanKey := strings.TrimSpace(key)
	if cleanKey == "" || strings.ContainsRune(cleanKey, '\x00') || strings.ContainsRune(cleanKey, '\\') {
		return "", errors.New("invalid artifact key")
	}
	if strings.HasPrefix(cleanKey, "/") {
		return "", errors.New("invalid artifact key")
	}
	relPath := filepath.Clean(filepath.FromSlash(cleanKey))
	if relPath == "." || relPath == ".." || filepath.IsAbs(relPath) {
		return "", errors.New("invalid artifact key")
	}
	if strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
		return "", errors.New("invalid artifact key")
	}
	full := filepath.Join(s.dir, relPath)
	relCheck, err := filepath.Rel(s.dir, full)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New("artifact key escapes storage root")
	}
	return full, nil
}

func (s *LocalArtifactStorage) Put(ctx context.Context, key string, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := s.resolveKey(key)
	if err != nil {
		return err
	}
	parent := filepath.Dir(full)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".tmp-art-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, full); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

func (s *LocalArtifactStorage) OpenReadSeeker(ctx context.Context, key string) (io.ReadSeekCloser, ArtifactObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, ArtifactObjectInfo{}, err
	}
	full, err := s.resolveKey(key)
	if err != nil {
		return nil, ArtifactObjectInfo{}, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, ArtifactObjectInfo{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, ArtifactObjectInfo{}, err
	}
	if st.IsDir() {
		_ = f.Close()
		return nil, ArtifactObjectInfo{}, os.ErrNotExist
	}
	return f, ArtifactObjectInfo{
		Key:     key,
		Size:    st.Size(),
		ModTime: st.ModTime(),
	}, nil
}

func (s *LocalArtifactStorage) Stat(ctx context.Context, key string) (ArtifactObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return ArtifactObjectInfo{}, err
	}
	full, err := s.resolveKey(key)
	if err != nil {
		return ArtifactObjectInfo{}, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return ArtifactObjectInfo{}, err
	}
	if st.IsDir() {
		return ArtifactObjectInfo{}, os.ErrNotExist
	}
	return ArtifactObjectInfo{
		Key:     key,
		Size:    st.Size(),
		ModTime: st.ModTime(),
	}, nil
}

func (s *LocalArtifactStorage) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := s.resolveKey(key)
	if err != nil {
		return err
	}
	return os.Remove(full)
}
