package manager

import (
	"sync"
	"time"

	"correnteza/engine/internal/model"
)

type sseSubscriber struct {
	events chan model.SSEEvent
	ready  chan struct{}
	stop   chan struct{}
	done   chan struct{}

	mu       sync.Mutex
	reliable []model.SSEEvent
	periodic *model.SSEEvent
}

func newSSESubscriber() *sseSubscriber {
	s := &sseSubscriber{
		events: make(chan model.SSEEvent), ready: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	go s.deliver()
	return s
}

func (s *sseSubscriber) enqueue(event model.SSEEvent, periodic bool) {
	s.mu.Lock()
	if periodic {
		if s.periodic == nil {
			s.periodic = &event
		} else {
			*s.periodic = event
		}
	} else {
		if event.Name == "snapshot" {
			s.periodic = nil
		}
		s.reliable = append(s.reliable, event)
	}
	s.mu.Unlock()
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *sseSubscriber) dequeue() (model.SSEEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reliable) > 0 {
		event := s.reliable[0]
		s.reliable[0] = model.SSEEvent{}
		if len(s.reliable) == 1 {
			s.reliable = nil
		} else {
			s.reliable = s.reliable[1:]
		}
		return event, true
	}
	if s.periodic != nil {
		event := *s.periodic
		s.periodic = nil
		return event, true
	}
	return model.SSEEvent{}, false
}

// Roda sozinho: entrega eventos somente quando há dados e enquanto a inscrição SSE existir.
func (s *sseSubscriber) deliver() {
	defer close(s.done)
	defer close(s.events)
	for {
		select {
		case <-s.stop:
			return
		case <-s.ready:
		}
		for {
			event, ok := s.dequeue()
			if !ok {
				break
			}
			select {
			case <-s.stop:
				return
			case s.events <- event:
			}
		}
	}
}

func (s *sseSubscriber) close() {
	close(s.stop)
	<-s.done
}

// StopSSE closes all active SSE subscriber channels cleanly.
func (m *Manager) StopSSE() {
	m.sseMu.Lock()
	if m.sseStopped {
		m.sseMu.Unlock()
		return
	}
	m.sseStopped = true
	for s := range m.fullSubscribers {
		delete(m.fullSubscribers, s)
		s.close()
	}
	for s := range m.lifecycleSubscribers {
		delete(m.lifecycleSubscribers, s)
		s.close()
	}
	m.sseMu.Unlock()

	m.mu.Lock()
	if m.tickerCancel != nil {
		m.tickerStopping = true
		m.tickerCancel()
	}
	m.syncCompletionWatchersLocked()
	m.mu.Unlock()
}

// Subscribe returns snapshots and returned events for the open window.
func (m *Manager) Subscribe() (<-chan model.SSEEvent, func()) {
	return m.subscribe(true)
}

// SubscribeLifecycle returns completed and returned events with no periodic snapshots.
func (m *Manager) SubscribeLifecycle() (<-chan model.SSEEvent, func()) {
	return m.subscribe(false)
}

func (m *Manager) subscribe(full bool) (<-chan model.SSEEvent, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var initial model.SSEEvent
	if full {
		initial = model.SSEEvent{Name: "snapshot", Data: m.buildSnapshotLocked(time.Now().UTC())}
	}

	m.sseMu.Lock()
	if m.sseStopped {
		m.sseMu.Unlock()
		ch := make(chan model.SSEEvent)
		close(ch)
		return ch, func() {}
	}
	s := newSSESubscriber()
	subscribers := m.lifecycleSubscribers
	if full {
		subscribers = m.fullSubscribers
		s.enqueue(initial, false)
	}
	subscribers[s] = struct{}{}
	m.sseMu.Unlock()

	if full {
		m.syncTickerLocked()
	} else {
		m.syncCompletionWatchersLocked()
	}
	return s.events, func() {
		m.sseMu.Lock()
		if _, ok := subscribers[s]; ok {
			delete(subscribers, s)
			s.close()
		}
		m.sseMu.Unlock()

		m.mu.Lock()
		defer m.mu.Unlock()
		if full {
			m.syncTickerLocked()
		} else {
			m.syncCompletionWatchersLocked()
		}
	}
}

func (m *Manager) broadcastSnapshot(snap model.SnapshotEvent) {
	m.broadcast(model.SSEEvent{Name: "snapshot", Data: snap}, true, false, false)
}

func (m *Manager) broadcastPeriodicSnapshot(snap model.SnapshotEvent) {
	m.broadcast(model.SSEEvent{Name: "snapshot", Data: snap}, true, false, true)
}

func (m *Manager) broadcastCompleted(evt model.CompletedEvent) {
	m.broadcast(model.SSEEvent{Name: "completed", Data: evt}, false, true, false)
}

func (m *Manager) broadcastReturned(evt model.ReturnedEvent) {
	m.broadcast(model.SSEEvent{Name: "returned", Data: evt}, true, true, false)
}

func (m *Manager) broadcast(event model.SSEEvent, full, lifecycle, periodic bool) {
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if full {
		for s := range m.fullSubscribers {
			s.enqueue(event, periodic)
		}
	}
	if lifecycle {
		for s := range m.lifecycleSubscribers {
			s.enqueue(event, false)
		}
	}
}
