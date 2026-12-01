package domain

import (
	"errors"
	"testing"
)

func TestValidateDelegationScopes(t *testing.T) {
	if err := ValidateDelegationScopes([]string{"read:messages", "draft:reply", "reply:allowlist"}); err != nil {
		t.Fatalf("expected valid scopes to pass, got %v", err)
	}
	for _, bad := range [][]string{
		nil,
		{},
		{"unknown:scope"},
		{"read:messages", "reply" + ":all"},
	} {
		if err := ValidateDelegationScopes(bad); !errors.Is(err, ErrProhibitedScope) {
			t.Fatalf("expected ErrProhibitedScope for %v, got %v", bad, err)
		}
	}
}
