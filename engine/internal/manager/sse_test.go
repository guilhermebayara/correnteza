package manager

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"correnteza/engine/internal/model"
)

func TestSubscribeDuringStopSSE(t *testing.T) {
	for range 1500 {
		m := Manager{
			ctx:                  context.Background(),
			fullSubscribers:      make(map[*sseSubscriber]struct{}),
			lifecycleSubscribers: make(map[*sseSubscriber]struct{}),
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

func TestSSEKeepsTransitionsWithSlowSubscribers(t *testing.T) {
	m := Manager{
		ctx:                  context.Background(),
		fullSubscribers:      make(map[*sseSubscriber]struct{}),
		lifecycleSubscribers: make(map[*sseSubscriber]struct{}),
	}
	full, cancelFull := m.Subscribe()
	defer cancelFull()
	lifecycle, cancelLifecycle := m.SubscribeLifecycle()
	defer cancelLifecycle()
	for range 16 {
		m.broadcastSnapshot(model.SnapshotEvent{})
	}
	const transitions = 24
	for i := range transitions {
		name := strconv.Itoa(i)
		m.broadcastCompleted(model.CompletedEvent{Name: name})
		m.broadcastReturned(model.ReturnedEvent{Name: name})
	}

	for _, tc := range []struct {
		name string
		ch   <-chan model.SSEEvent
	}{
		{"full", full},
		{"lifecycle", lifecycle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			timeout := time.NewTimer(500 * time.Millisecond)
			defer timeout.Stop()
			var returned, completed int
			for returned < transitions || (tc.name == "lifecycle" && completed < transitions) {
				select {
				case event := <-tc.ch:
					switch value := event.Data.(type) {
					case model.ReturnedEvent:
						if value.Name != strconv.Itoa(returned) {
							t.Fatalf("returned fora de ordem: %v", value)
						}
						returned++
					case model.CompletedEvent:
						if value.Name != strconv.Itoa(completed) {
							t.Fatalf("completed fora de ordem: %v", value)
						}
						completed++
					}
				case <-timeout.C:
					t.Fatalf("entregues %d returned e %d completed", returned, completed)
				}
			}
		})
	}
}

func TestStorageErrorRequiresMissingDestination(t *testing.T) {
	root := t.TempDir()
	volume := filepath.Join(root, "mounted")
	if err := os.Mkdir(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop", filepath.Join(root, "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("folder-loop", filepath.Join(volume, "folder-loop")); err != nil {
		t.Fatal(err)
	}
	noAccess := filepath.Join(root, "protected")
	if err := os.Mkdir(noAccess, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(noAccess, 0o700)
	tests := []struct {
		name string
		dest string
		code model.TorrentErrorCode
		text string
	}{
		{"volume ausente", filepath.Join(root, "missing", "data"), model.TorrentErrorVolumeOffline, ""},
		{"falha no stat do volume", filepath.Join(root, "loop", "data"), model.TorrentErrorOther, syscall.ELOOP.Error()},
		{"pasta ausente", filepath.Join(volume, "missing"), model.TorrentErrorMissingFolder, ""},
		{"falha no stat da pasta", filepath.Join(volume, "folder-loop"), model.TorrentErrorOther, syscall.ELOOP.Error()},
		{"pasta sem acesso", filepath.Join(noAccess, "folder"), model.TorrentErrorOther, syscall.EACCES.Error()},
		{"ENOENT de escrita com destino presente", volume, model.TorrentErrorOther, syscall.ENOENT.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyStorageError(root, tt.dest, syscall.ENOENT)
			if got.Code != tt.code || !strings.Contains(got.Message, tt.text) {
				t.Fatalf("classificação: %+v, esperava %s %q", got, tt.code, tt.text)
			}
		})
	}
}

func TestSSECoalescesAdjacentSnapshots(t *testing.T) {
	for _, interleaved := range []bool{false, true} {
		name := "rajada antes de returned"
		if interleaved {
			name = "snapshots entre transições"
		}
		t.Run(name, func(t *testing.T) {
			m := Manager{
				ctx:                  context.Background(),
				fullSubscribers:      make(map[*sseSubscriber]struct{}),
				lifecycleSubscribers: make(map[*sseSubscriber]struct{}),
			}
			full, cancelFull := m.Subscribe()
			defer cancelFull()
			lifecycle, cancelLifecycle := m.SubscribeLifecycle()
			defer cancelLifecycle()

			initial := m.fullSubscribers
			var first model.SSEEvent
			for subscriber := range initial {
				item, ok := subscriber.front()
				if !ok || !item.initial {
					t.Fatal("snapshot inicial ausente")
				}
				first = item.event
			}
			snapshots := func(base int) model.SnapshotEvent {
				var last model.SnapshotEvent
				for i := range 20 {
					last = model.SnapshotEvent{Timestamp: strconv.Itoa(base + i)}
					m.broadcastSnapshot(last)
				}
				return last
			}
			returned := model.ReturnedEvent{Name: "voltou"}
			completed := model.CompletedEvent{Name: "concluiu"}
			last := snapshots(0)
			m.broadcastReturned(returned)
			wantFull := []model.SSEEvent{first, {Name: "snapshot", Data: last}, {Name: "returned", Data: returned}}
			wantLifecycle := []model.SSEEvent{{Name: "returned", Data: returned}}

			if interleaved {
				last = snapshots(20)
				// Full recebe a conclusão pelo próximo snapshot. Enfileire também
				// a transição nesse inscrito para testar a ordem da fila diretamente.
				m.broadcast(model.SSEEvent{Name: "completed", Data: completed}, true, true)
				latest := snapshots(40)
				m.broadcastReturned(model.ReturnedEvent{Name: "voltou de novo"})
				wantFull = append(wantFull, model.SSEEvent{Name: "snapshot", Data: last},
					model.SSEEvent{Name: "completed", Data: completed},
					model.SSEEvent{Name: "snapshot", Data: latest},
					model.SSEEvent{Name: "returned", Data: model.ReturnedEvent{Name: "voltou de novo"}})
				wantLifecycle = append(wantLifecycle, model.SSEEvent{Name: "completed", Data: completed},
					model.SSEEvent{Name: "returned", Data: model.ReturnedEvent{Name: "voltou de novo"}})
			}

			for _, stream := range []struct {
				name   string
				events <-chan model.SSEEvent
				want   []model.SSEEvent
			}{{"full", full, wantFull}, {"lifecycle", lifecycle, wantLifecycle}} {
				timeout := time.After(time.Second)
				for i, want := range stream.want {
					select {
					case got := <-stream.events:
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("%s evento %d: recebi %+v, esperava %+v", stream.name, i, got, want)
						}
					case <-timeout:
						t.Fatalf("%s evento %d ausente", stream.name, i)
					}
				}
			}
		})
	}
}

func TestTotalsOnlyWhenThePairChanges(t *testing.T) {
	m := Manager{
		ctx:                  context.Background(),
		fullSubscribers:      make(map[*sseSubscriber]struct{}),
		lifecycleSubscribers: make(map[*sseSubscriber]struct{}),
		totalsSubscribers:    make(map[*sseSubscriber]struct{}),
	}
	ch, cancel := m.SubscribeTotals()
	defer cancel()
	next := func() (model.TotalsEvent, bool) {
		select {
		case event := <-ch:
			if event.Name != "totals" {
				t.Fatalf("evento inesperado em mode=totals: %q", event.Name)
			}
			return event.Data.(model.TotalsEvent), true
		case <-time.After(100 * time.Millisecond):
			return model.TotalsEvent{}, false
		}
	}
	if first, ok := next(); !ok || first != (model.TotalsEvent{}) {
		t.Fatalf("a inscrição começa com o par atual zerado, veio %+v (%v)", first, ok)
	}
	m.mu.Lock()
	m.broadcastTotalsLocked(0, 0)
	m.mu.Unlock()
	if got, ok := next(); ok {
		t.Fatalf("par igual não devia gerar evento, veio %+v", got)
	}
	m.mu.Lock()
	m.broadcastTotalsLocked(1000, 200)
	m.broadcastTotalsLocked(1000, 200)
	m.mu.Unlock()
	if got, ok := next(); !ok || got != (model.TotalsEvent{TotalDownloadSpeed: 1000, TotalUploadSpeed: 200}) {
		t.Fatalf("esperava 1000/200, veio %+v (%v)", got, ok)
	}
	if got, ok := next(); ok {
		t.Fatalf("o par repetido não devia gerar outro evento, veio %+v", got)
	}
	m.broadcastSnapshot(model.SnapshotEvent{})
	m.broadcastCompleted(model.CompletedEvent{Name: "x"})
	if got, ok := next(); ok {
		t.Fatalf("mode=totals não recebe snapshot nem conclusão, veio %+v", got)
	}
	m.StopSSE()
	if _, open := <-ch; open {
		t.Fatal("StopSSE devia fechar o canal de mode=totals")
	}
}
