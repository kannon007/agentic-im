package memory

import (
	"context"
	"errors"
	"hash/fnv"
	"sync"

	"github.com/kannon007/agentic-im/server/internal/ports"
)

type brokerMsg struct {
	partitionKey string
	payload      []byte
}

type subscriber struct {
	mu      sync.RWMutex
	id      uint64
	stream  string
	group   string
	ch      chan brokerMsg
	done    chan struct{}
	cancel  context.CancelFunc
	closed  bool
	handler func(ctx context.Context, partitionKey string, payload []byte)
}

func (s *subscriber) enqueue(msg brokerMsg) {
	s.mu.RLock()
	if !s.closed {
		select {
		case s.ch <- msg:
		default:
			// Bounded channel backpressure: drop live frame if subscriber cannot keep up.
		}
	}
	s.mu.RUnlock()
}

func (s *subscriber) shutdown() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.cancel()
		close(s.ch)
	}
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

type Broker struct {
	mu     sync.RWMutex
	closed bool
	nextID uint64
	groups map[string]map[string][]*subscriber // stream -> group -> subs
}

var _ ports.EventBroker = (*Broker)(nil)

func NewBroker() *Broker {
	return &Broker{
		groups: make(map[string]map[string][]*subscriber),
	}
}

func (b *Broker) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	var subs []*subscriber
	for _, gMap := range b.groups {
		for _, list := range gMap {
			subs = append(subs, list...)
		}
	}
	b.groups = make(map[string]map[string][]*subscriber)
	b.mu.Unlock()

	for _, s := range subs {
		s.shutdown()
	}
	return nil
}

func (b *Broker) Publish(_ context.Context, stream, partitionKey string, payload []byte) error {
	if stream == "" {
		return errors.New("stream must not be empty")
	}
	cp := append([]byte(nil), payload...)

	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return errors.New("broker closed")
	}
	gMap := b.groups[stream]
	targets := make([]*subscriber, 0, len(gMap))
	for _, list := range gMap {
		if len(list) == 0 {
			continue
		}
		idx := 0
		if len(list) > 1 && partitionKey != "" {
			h := fnv.New32a()
			_, _ = h.Write([]byte(partitionKey))
			idx = int(h.Sum32()) % len(list)
		}
		targets = append(targets, list[idx])
	}
	b.mu.RUnlock()

	msg := brokerMsg{partitionKey: partitionKey, payload: cp}
	for _, sub := range targets {
		sub.enqueue(msg)
	}
	return nil
}

func (b *Broker) Subscribe(ctx context.Context, stream, group string, handler func(ctx context.Context, partitionKey string, payload []byte)) (func() error, error) {
	if stream == "" {
		return nil, errors.New("stream must not be empty")
	}
	if handler == nil {
		return nil, errors.New("handler must not be nil")
	}
	if group == "" {
		group = "default"
	}

	subCtx, cancel := context.WithCancel(ctx)
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		cancel()
		return nil, errors.New("broker closed")
	}
	b.nextID++
	sub := &subscriber{
		id:      b.nextID,
		stream:  stream,
		group:   group,
		ch:      make(chan brokerMsg, 256),
		done:    make(chan struct{}),
		cancel:  cancel,
		handler: handler,
	}
	if b.groups[stream] == nil {
		b.groups[stream] = make(map[string][]*subscriber)
	}
	b.groups[stream][group] = append(b.groups[stream][group], sub)
	b.mu.Unlock()

	go func() {
		defer close(sub.done)
		for {
			select {
			case <-subCtx.Done():
				return
			case msg, ok := <-sub.ch:
				if !ok {
					return
				}
				sub.handler(subCtx, msg.partitionKey, msg.payload)
			}
		}
	}()

	var once sync.Once
	unsub := func() error {
		once.Do(func() {
			b.mu.Lock()
			if gMap, ok := b.groups[stream]; ok {
				list := gMap[group]
				for i, candidate := range list {
					if candidate.id == sub.id {
						list = append(list[:i], list[i+1:]...)
						break
					}
				}
				if len(list) == 0 {
					delete(gMap, group)
				} else {
					gMap[group] = list
				}
			}
			b.mu.Unlock()
			sub.shutdown()
		})
		return nil
	}
	return unsub, nil
}
