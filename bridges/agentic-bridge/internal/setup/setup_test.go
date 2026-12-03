package setup_test

import (
	"strings"
	"testing"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/setup"
)

func TestRenderSetupPathsAndAgentSkillsStandard(t *testing.T) {
	for _, client := range []string{"codex", "openclaw"} {
		out, err := setup.Render(setup.Options{
			Client:    client,
			ServerURL: "http://127.0.0.1:8090",
			BotID:     "bot_demo",
		})
		if err != nil {
			t.Fatalf("Render(%q) unexpected error: %v", client, err)
		}
		if strings.Contains(out, "./bridges/skills/") {
			t.Fatalf("Render(%q) still contains legacy ./bridges/skills/ path:\n%s", client, out)
		}
		for _, want := range []string{
			"./skills/agentic-im/SKILL.md",
			"~/.codex/skills/",
			"~/.openclaw/skills/",
			"agentskills.io",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("Render(%q) missing %q:\n%s", client, want, out)
			}
		}
	}
}
