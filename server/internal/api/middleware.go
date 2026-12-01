package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func drainBodyShort(r *http.Request) {
	if r != nil && r.Body != nil {
		_, _ = io.CopyN(io.Discard, r.Body, 4096)
	}
}

func (s *Server) applyRateLimit(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if !s.rlCfg.Enabled || s.rl == nil || r.URL.Path == "/healthz" {
		return r, true
	}

	ip := clientIPFromRequest(r, s.rlCfg.TrustProxy)
	var actorID string
	if p, ok := auth.PrincipalFromContext(r.Context()); ok {
		actorID = p.ActorID
	} else if s.auth != nil {
		allowWS := r.URL.Path == "/v1/ws"
		if tok := auth.ExtractBearerToken(r, allowWS); tok != "" {
			if p, err := s.auth.AuthenticateToken(r.Context(), tok); err == nil {
				actorID = p.ActorID
				r = r.WithContext(auth.WithPrincipal(r.Context(), p))
			}
		}
	}

	tier, rps, burst := "api", s.rlCfg.RPS, s.rlCfg.Burst
	if isAuthOrUploadTier(r) {
		tier, rps, burst = "auth", s.rlCfg.AuthRPS, s.rlCfg.AuthBurst
	}
	key := tier + ":" + ip + "|" + actorID
	if ok, retryAfter := s.rl.Allow(key, rps, burst); !ok {
		drainBodyShort(r)
		if retryAfter < 1 {
			retryAfter = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "rate limit exceeded"})
		return r, false
	}
	return r, true
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.PrincipalFromContext(r.Context()); ok {
			next(w, r, p)
			return
		}
		tok := auth.ExtractBearerToken(r, false)
		if tok == "" {
			drainBodyShort(r)
			writeErr(w, http.StatusUnauthorized, auth.ErrMissingToken)
			return
		}
		p, err := s.auth.AuthenticateToken(r.Context(), tok)
		if err != nil {
			drainBodyShort(r)
			status := http.StatusUnauthorized
			if errors.Is(err, auth.ErrCredentialMuted) {
				status = http.StatusForbidden
			}
			writeErr(w, status, err)
			return
		}
		ctx := auth.WithPrincipal(r.Context(), p)
		next(w, r.WithContext(ctx), p)
	}
}

func (s *Server) requireHumanOnly(next func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if p.IsDelegated {
			drainBodyShort(r)
			writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
			return
		}
		if p.ActorKind != domain.ActorHuman {
			drainBodyShort(r)
			writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
			return
		}
		next(w, r, p)
	})
}

func denyDelegated(w http.ResponseWriter, p auth.Principal) bool {
	if p.IsDelegated {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return true
	}
	return false
}
