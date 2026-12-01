package pebble

import (
	"context"
	"os"
	"strings"

	"github.com/kannon007/agentic-im/server/internal/ports"
)

func init() {
	ports.RegisterStore("pebble", func(context.Context) (ports.EventStore, error) {
		dir := strings.TrimSpace(os.Getenv("OPENIM_PEBBLE_DIR"))
		if dir == "" {
			dir = "./data/pebble"
		}
		return Open(dir)
	})
}
