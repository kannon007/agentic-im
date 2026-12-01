package memory

import (
	"context"

	"github.com/kannon007/agentic-im/server/internal/ports"
)

func init() {
	ports.RegisterStore("memory", func(context.Context) (ports.EventStore, error) {
		return NewStore(), nil
	})
	ports.RegisterCache("memory", func(context.Context) (ports.StateCache, error) {
		return NewCache(), nil
	})
	ports.RegisterBroker("memory", func(context.Context) (ports.EventBroker, error) {
		return NewBroker(), nil
	})
}
