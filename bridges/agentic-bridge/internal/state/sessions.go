package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// RoomSession records the persisted desktop agent conversation/thread ID per Bot+Room.
type RoomSession struct {
	Agent       string `json:"agent"`
	SessionID   string `json:"session_id"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
}

// SessionStore persists botID::roomID -> RoomSession atomically in JSON (0600).
type SessionStore struct {
	mu       sync.Mutex
	path     string
	sessions map[string]RoomSession
}

func NewSessionStore(path string) (*SessionStore, error) {
	s := &SessionStore{
		path:     path,
		sessions: make(map[string]RoomSession),
	}
	if path == "" {
		return s, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if len(raw) > 0 {
		var loaded map[string]RoomSession
		if err := json.Unmarshal(raw, &loaded); err == nil && loaded != nil {
			s.sessions = loaded
		}
	}
	return s, nil
}

func sessionKey(botID, roomID string) string {
	return botID + "::" + roomID
}

func (s *SessionStore) Get(botID, roomID string) (RoomSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[sessionKey(botID, roomID)]
	return v, ok
}

func (s *SessionStore) Set(botID, roomID, agent, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sessionKey(botID, roomID)] = RoomSession{
		Agent:       agent,
		SessionID:   sessionID,
		UpdatedAtMs: time.Now().UnixMilli(),
	}
	return s.persistLocked()
}

func (s *SessionStore) Clear(botID, roomID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := sessionKey(botID, roomID)
	if _, ok := s.sessions[key]; !ok {
		return nil
	}
	delete(s.sessions, key)
	return s.persistLocked()
}

func (s *SessionStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.sessions, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sessions-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
