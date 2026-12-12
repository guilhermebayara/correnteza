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

	mu     sync.Mutex
	queue  []queuedSSEEvent
	lastID uint64
}

type queuedSSEEvent struct {
	event   model.SSEEvent
	id      uint64
	initial bool
}

func newSSESubscriber() *sseSubscriber {
	s := &sseSubscriber{
		events: make(chan model.SSEEvent), ready: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	go s.deliver()
	return s
}

func (s *sseSubscriber) enqueue(event model.SSEEvent, initial bool) {
	s.mu.Lock()
	s.lastID++
	item := queuedSSEEvent{event: event, id: s.lastID, initial: initial}
	last := len(s.queue) - 1
	if last >= 0 && !s.queue[last].initial && s.queue[last].event.Name == event.Name && (event.Name == "snapshot" || event.Name == "totals") {
		s.queue[last] = item
	} else {
		s.queue = append(s.queue, item)
	}
	s.mu.Unlock()
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *sseSubscriber) front() (queuedSSEEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return queuedSSEEvent{}, false
	}
	return s.queue[0], true
}

func (s *sseSubscriber) removeDelivered(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Um snapshot mais novo pode ter ocupado esta posição durante a entrega.
	if s.queue[0].id == id {
		s.queue[0] = queuedSSEEvent{}
		s.queue = s.queue[1:]
	}
}

// Roda sozinho: entrega eventos ao chegar trabalho, enquanto a inscrição SSE
// existir. Se a fila mudar enquanto o leitor está ocupado, consulta a fila de novo.
func (s *sseSubscriber) deliver() {
	defer close(s.done)
	defer close(s.events)
	for {
		item, ok := s.front()
		if !ok {
			select {
			case <-s.stop:
				return
			case <-s.ready:
			}
			continue
		}
		select {
		case <-s.stop:
			return
		case <-s.ready:
		case s.events <- item.event:
			s.removeDelivered(item.id)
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
	for s := range m.totalsSubscribers {
		delete(m.totalsSubscribers, s)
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
		s.enqueue(initial, true)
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

// SubscribeTotals returns only the summed speeds: one event on subscribe and
// one each time the pair changes. Nothing is sent while nothing moves.
func (m *Manager) SubscribeTotals() (<-chan model.SSEEvent, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if m.sseStopped {
		ch := make(chan model.SSEEvent)
		close(ch)
		return ch, func() {}
	}
	s := newSSESubscriber()
	s.enqueue(model.SSEEvent{Name: "totals", Data: m.lastTotals}, true)
	m.totalsSubscribers[s] = struct{}{}
	return s.events, func() {
		m.sseMu.Lock()
		defer m.sseMu.Unlock()
		if _, ok := m.totalsSubscribers[s]; ok {
			delete(m.totalsSubscribers, s)
			s.close()
		}
	}
}

// broadcastTotalsLocked avisa os inscritos em mode=totals só quando o par muda.
// Chamado com m.mu travado, pelo amostrador ou quando ele para.
func (m *Manager) broadcastTotalsLocked(down, up int64) {
	next := model.TotalsEvent{TotalDownloadSpeed: down, TotalUploadSpeed: up}
	if next == m.lastTotals {
		return
	}
	m.lastTotals = next
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	for s := range m.totalsSubscribers {
		s.enqueue(model.SSEEvent{Name: "totals", Data: next}, false)
	}
}

func (m *Manager) broadcastSnapshot(snap model.SnapshotEvent) {
	m.broadcast(model.SSEEvent{Name: "snapshot", Data: snap}, true, false)
}

func (m *Manager) broadcastCompleted(evt model.CompletedEvent) {
	m.broadcast(model.SSEEvent{Name: "completed", Data: evt}, false, true)
}

func (m *Manager) broadcastReturned(evt model.ReturnedEvent) {
	m.broadcast(model.SSEEvent{Name: "returned", Data: evt}, true, true)
}

func (m *Manager) broadcast(event model.SSEEvent, full, lifecycle bool) {
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if full {
		for s := range m.fullSubscribers {
			s.enqueue(event, false)
		}
	}
	if lifecycle {
		for s := range m.lifecycleSubscribers {
			s.enqueue(event, false)
		}
	}
}
