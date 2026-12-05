package manager

import (
	"context"
	"sync"
	"testing"

	"correnteza/engine/internal/model"
)

func TestSubscribeDuringStopSSE(t *testing.T) {
	for range 1500 {
		m := Manager{
			ctx:                  context.Background(),
			fullSubscribers:      make(map[chan model.SSEEvent]struct{}),
			lifecycleSubscribers: make(map[chan model.SSEEvent]struct{}),
		}
		var workers sync.WaitGroup
		workers.Add(2)
		go func() {
			defer workers.Done()
			ch, cancel := m.Subscribe()
			defer cancel()
			for range ch {
			}
		}()
		go func() {
			defer workers.Done()
			m.StopSSE()
		}()
		workers.Wait()
	}
}
