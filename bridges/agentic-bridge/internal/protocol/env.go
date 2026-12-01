package protocol

import (
	"os"
	"strings"
)

var secretEnvKeys = map[string]struct{}{
	"OPENIM_BOT_KEY":        {},
	"OPENIM_DELEGATION_KEY": {},
	"OPENIM_TOKEN":          {},
	"OPENIM_AUTH_SECRET":    {},
}

// FilterChildEnv strips sensitive IM credentials from parent environment variables
// before spawning any external desktop agent subprocess, then appends safe non-secret vars.
func FilterChildEnv(environ []string, extra map[string]string) []string {
	if environ == nil {
		environ = os.Environ()
	}
	overrideUpper := make(map[string]struct{}, len(secretEnvKeys)+len(extra))
	for k := range secretEnvKeys {
		overrideUpper[k] = struct{}{}
	}
	for k := range extra {
		if trimmed := strings.ToUpper(strings.TrimSpace(k)); trimmed != "" {
			overrideUpper[trimmed] = struct{}{}
		}
	}

	out := make([]string, 0, len(environ)+len(extra))
	for _, kv := range environ {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		upperKey := strings.ToUpper(kv[:eq])
		if _, skip := overrideUpper[upperKey]; skip {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}
