package kernel

import (
	"hash/fnv"
	"sync"
)

const stripeCount = 256

// StripedRoomLock provides 256-way sharded RWMutex synchronization keyed by (workspaceID, roomID)
// so concurrent writes across distinct rooms never contend on a global lock.
type StripedRoomLock struct {
	stripes [stripeCount]sync.RWMutex
}

func (l *StripedRoomLock) stripeIndex(wsID, roomID string) uint32 {
	if wsID == "" {
		wsID = "ws_default"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(wsID))
	_, _ = h.Write([]byte{'/'})
	_, _ = h.Write([]byte(roomID))
	return h.Sum32() & (stripeCount - 1)
}

func (l *StripedRoomLock) Lock(wsID, roomID string) {
	l.stripes[l.stripeIndex(wsID, roomID)].Lock()
}

func (l *StripedRoomLock) Unlock(wsID, roomID string) {
	l.stripes[l.stripeIndex(wsID, roomID)].Unlock()
}

func (l *StripedRoomLock) RLock(wsID, roomID string) {
	l.stripes[l.stripeIndex(wsID, roomID)].RLock()
}

func (l *StripedRoomLock) RUnlock(wsID, roomID string) {
	l.stripes[l.stripeIndex(wsID, roomID)].RUnlock()
}
