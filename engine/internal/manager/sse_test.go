package manager

import (
	"context"
	"os"
	"path/filepath"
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
		m.broadcastPeriodicSnapshot(model.SnapshotEvent{})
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
