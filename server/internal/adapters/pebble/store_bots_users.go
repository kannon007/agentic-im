package pebble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (s *Store) AdvanceReadWatermark(_ context.Context, wsID, roomID, userID string, readVisibleSeq int64) error {
	wsID = normWS(wsID)
	key := wmKey(wsID, roomID, userID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	var cur domain.ReadWatermark
	ok, err := s.getJSON(key, &cur)
	if err != nil {
		return err
	}
	if ok && readVisibleSeq <= cur.ReadVisibleSeq {
		return nil
	}
	wm := domain.ReadWatermark{
		WorkspaceID:    wsID,
		RoomID:         roomID,
		UserID:         userID,
		ReadVisibleSeq: readVisibleSeq,
		UpdatedAtMs:    time.Now().UnixMilli(),
	}
	raw, err := json.Marshal(wm)
	if err != nil {
		return err
	}
	return s.db.Set(key, raw, pebble.Sync)
}

func (s *Store) GetReadWatermark(_ context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error) {
	var wm domain.ReadWatermark
	ok, err := s.getJSON(wmKey(wsID, roomID, userID), &wm)
	return wm, ok, err
}

func (s *Store) SaveBot(_ context.Context, bot domain.BotAccount) error {
	raw, err := json.Marshal(bot)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.BotAccount
	if ok, err := s.getJSON(botKey(bot.BotID), &prev); err != nil {
		return err
	} else if ok && prev.BotKeyHash != "" && prev.BotKeyHash != bot.BotKeyHash {
		if err := batch.Delete(botHashKey(prev.BotKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Set(botKey(bot.BotID), raw, pebble.Sync); err != nil {
		return err
	}
	if bot.BotKeyHash != "" {
		if err := batch.Set(botHashKey(bot.BotKeyHash), []byte(bot.BotID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetBot(_ context.Context, botID string) (domain.BotAccount, bool, error) {
	var bot domain.BotAccount
	ok, err := s.getJSON(botKey(botID), &bot)
	return bot, ok, err
}

func (s *Store) GetBotByKeyHash(_ context.Context, keyHash string) (domain.BotAccount, bool, error) {
	if keyHash == "" {
		return domain.BotAccount{}, false, nil
	}
	val, closer, err := s.db.Get(botHashKey(keyHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.BotAccount{}, false, nil
		}
		return domain.BotAccount{}, false, err
	}
	botID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.BotAccount{}, false, err
	}
	return s.GetBot(context.Background(), botID)
}

func (s *Store) ListBotsByOwner(_ context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	prefix := []byte("bot/")
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.BotAccount, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var bot domain.BotAccount
		if err := json.Unmarshal(iter.Value(), &bot); err != nil {
			return nil, err
		}
		if bot.OwnerUserID == ownerUserID {
			out = append(out, bot)
		}
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BotID < out[j].BotID })
	return out, nil
}

func (s *Store) DeleteBot(_ context.Context, botID string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.BotAccount
	if ok, err := s.getJSON(botKey(botID), &prev); err != nil {
		return err
	} else if ok && prev.BotKeyHash != "" {
		if err := batch.Delete(botHashKey(prev.BotKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Delete(botKey(botID), pebble.Sync); err != nil {
		return err
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetBotAckSeq(_ context.Context, wsID, roomID, botID string) (int64, error) {
	var ack int64
	ok, err := s.getJSON(botAckKey(wsID, roomID, botID), &ack)
	if err != nil || !ok {
		return 0, err
	}
	return ack, nil
}

func (s *Store) SetBotAckSeq(_ context.Context, wsID, roomID, botID string, seq int64) error {
	key := botAckKey(wsID, roomID, botID)
	s.wmu.Lock()
	defer s.wmu.Unlock()

	var cur int64
	ok, err := s.getJSON(key, &cur)
	if err != nil {
		return err
	}
	if ok && seq <= cur {
		return nil
	}
	raw, err := json.Marshal(seq)
	if err != nil {
		return err
	}
	return s.db.Set(key, raw, pebble.Sync)
}

func (s *Store) SaveDelegation(_ context.Context, d domain.UserDelegation) error {
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	dk := delegKey(d.UserID, d.AgentID)
	var prev domain.UserDelegation
	if ok, err := s.getJSON(dk, &prev); err != nil {
		return err
	} else if ok && prev.DelegationKeyHash != "" && prev.DelegationKeyHash != d.DelegationKeyHash {
		if err := batch.Delete(delegHashKey(prev.DelegationKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Set(dk, raw, pebble.Sync); err != nil {
		return err
	}
	if d.DelegationKeyHash != "" {
		ref := []byte(d.UserID + "::" + d.AgentID)
		if err := batch.Set(delegHashKey(d.DelegationKeyHash), ref, pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetDelegation(_ context.Context, userID, agentID string) (domain.UserDelegation, bool, error) {
	var d domain.UserDelegation
	ok, err := s.getJSON(delegKey(userID, agentID), &d)
	return d, ok, err
}

func (s *Store) GetDelegationByKeyHash(_ context.Context, keyHash string) (domain.UserDelegation, bool, error) {
	if keyHash == "" {
		return domain.UserDelegation{}, false, nil
	}
	val, closer, err := s.db.Get(delegHashKey(keyHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.UserDelegation{}, false, nil
		}
		return domain.UserDelegation{}, false, err
	}
	ref := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.UserDelegation{}, false, err
	}
	parts := strings.SplitN(ref, "::", 2)
	if len(parts) != 2 {
		return domain.UserDelegation{}, false, nil
	}
	return s.GetDelegation(context.Background(), parts[0], parts[1])
}

func (s *Store) ListDelegationsByUser(_ context.Context, userID string) ([]domain.UserDelegation, error) {
	prefix := delegPrefix(userID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.UserDelegation, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var d domain.UserDelegation
		if err := json.Unmarshal(iter.Value(), &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AgentID < out[j].AgentID })
	return out, nil
}

func (s *Store) SaveUser(_ context.Context, u domain.UserAccount) error {
	if u.UserID == "" {
		return fmt.Errorf("user_id is required")
	}
	uname := strings.ToLower(strings.TrimSpace(u.Username))
	u.Username = uname

	raw, err := json.Marshal(u)
	if err != nil {
		return err
	}

	s.wmu.Lock()
	defer s.wmu.Unlock()

	if uname != "" {
		val, closer, err := s.db.Get(usernameKey(uname))
		if err == nil {
			existingID := string(append([]byte(nil), val...))
			if cerr := closer.Close(); cerr != nil {
				return cerr
			}
			if existingID != u.UserID {
				return domain.ErrUserExists
			}
		} else if !errors.Is(err, pebble.ErrNotFound) {
			return err
		}
	}

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.UserAccount
	if ok, err := s.getJSON(userKey(u.UserID), &prev); err != nil {
		return err
	} else if ok {
		prevName := strings.ToLower(strings.TrimSpace(prev.Username))
		if prevName != "" && prevName != uname {
			if err := batch.Delete(usernameKey(prevName), pebble.Sync); err != nil {
				return err
			}
		}
	}
	if err := batch.Set(userKey(u.UserID), raw, pebble.Sync); err != nil {
		return err
	}
	if uname != "" {
		if err := batch.Set(usernameKey(uname), []byte(u.UserID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetUser(_ context.Context, userID string) (domain.UserAccount, bool, error) {
	var u domain.UserAccount
	ok, err := s.getJSON(userKey(userID), &u)
	return u, ok, err
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (domain.UserAccount, bool, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return domain.UserAccount{}, false, nil
	}
	val, closer, err := s.db.Get(usernameKey(uname))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.UserAccount{}, false, nil
		}
		return domain.UserAccount{}, false, err
	}
	userID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.UserAccount{}, false, err
	}
	return s.GetUser(ctx, userID)
}

func (s *Store) ListUsers(_ context.Context) ([]domain.UserAccount, error) {
	prefix := []byte("user/")
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.UserAccount, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var u domain.UserAccount
		if err := json.Unmarshal(iter.Value(), &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func (s *Store) SearchUsers(ctx context.Context, query string, limit int) ([]domain.UserAccount, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]domain.UserAccount, 0)
	for _, u := range users {
		if q == "" ||
			strings.Contains(strings.ToLower(u.UserID), q) ||
			strings.Contains(strings.ToLower(u.Username), q) ||
			strings.Contains(strings.ToLower(u.DisplayName), q) {
			out = append(out, u)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *Store) SaveRefreshSession(_ context.Context, sess domain.RefreshSession) error {
	if sess.SessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	raw, err := json.Marshal(sess)
	if err != nil {
		return err
	}

	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.RefreshSession
	if ok, err := s.getJSON(rsesKey(sess.SessionID), &prev); err != nil {
		return err
	} else if ok {
		if prev.TokenHash != "" && prev.TokenHash != sess.TokenHash {
			if err := batch.Delete(rsesHashKey(prev.TokenHash), pebble.Sync); err != nil {
				return err
			}
		}
		if prev.UserID != "" && prev.UserID != sess.UserID {
			if err := batch.Delete(rsesUserKey(prev.UserID, sess.SessionID), pebble.Sync); err != nil {
				return err
			}
		}
	}

	if err := batch.Set(rsesKey(sess.SessionID), raw, pebble.Sync); err != nil {
		return err
	}
	if sess.TokenHash != "" {
		if err := batch.Set(rsesHashKey(sess.TokenHash), []byte(sess.SessionID), pebble.Sync); err != nil {
			return err
		}
	}
	if sess.UserID != "" {
		if err := batch.Set(rsesUserKey(sess.UserID, sess.SessionID), []byte(sess.SessionID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetRefreshSessionByHash(_ context.Context, tokenHash string) (domain.RefreshSession, bool, error) {
	if tokenHash == "" {
		return domain.RefreshSession{}, false, nil
	}
	val, closer, err := s.db.Get(rsesHashKey(tokenHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.RefreshSession{}, false, nil
		}
		return domain.RefreshSession{}, false, err
	}
	sessionID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.RefreshSession{}, false, err
	}
	var sess domain.RefreshSession
	ok, err := s.getJSON(rsesKey(sessionID), &sess)
	return sess, ok, err
}

func (s *Store) RevokeRefreshSession(_ context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	var sess domain.RefreshSession
	ok, err := s.getJSON(rsesKey(sessionID), &sess)
	if err != nil || !ok || sess.Revoked {
		return err
	}
	sess.Revoked = true
	raw, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.db.Set(rsesKey(sessionID), raw, pebble.Sync)
}

func (s *Store) RevokeAllUserRefreshSessions(_ context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	prefix := rsesUserPrefix(userID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return err
	}
	var sessionIDs []string
	for iter.First(); iter.Valid(); iter.Next() {
		sessionIDs = append(sessionIDs, string(append([]byte(nil), iter.Value()...)))
	}
	if err := iter.Error(); err != nil {
		_ = iter.Close()
		return err
	}
	if err := iter.Close(); err != nil {
		return err
	}
	if len(sessionIDs) == 0 {
		return nil
	}

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	changed := false
	for _, sid := range sessionIDs {
		var sess domain.RefreshSession
		ok, err := s.getJSON(rsesKey(sid), &sess)
		if err != nil {
			return err
		}
		if !ok || sess.Revoked {
			continue
		}
		sess.Revoked = true
		raw, err := json.Marshal(sess)
		if err != nil {
			return err
		}
		if err := batch.Set(rsesKey(sid), raw, pebble.Sync); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return batch.Commit(pebble.Sync)
}
