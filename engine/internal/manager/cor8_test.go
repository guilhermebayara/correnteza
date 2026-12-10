package manager_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

func TestShortTransferFlushesWithoutClose(t *testing.T) {
	dataDir, saveDir := t.TempDir(), t.TempDir()
	_, tracker, raw := startLocalSeeder(t, "short.bin", bytes.Repeat([]byte("12345678"), 16384))
	release := make(chan struct{})
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-release:
		case <-req.Context().Done():
			return
		}
		res, err := http.Get(tracker.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer res.Body.Close()
		_, _ = io.Copy(w, res.Body)
	}))
	defer gate.Close()
	var releaseOnce sync.Once
	connect := func() { releaseOnce.Do(func() { close(release) }) }
	defer connect()
	mi, err := metainfo.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	mi.Announce = gate.URL
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatal(err)
	}
	raw = buf.Bytes()
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir, TickerInterval: 20 * time.Millisecond,
		CounterFlushInterval: 3 * time.Second,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	if _, err := mgr.AddTorrentBytes(raw, saveDir, false); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 2*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(dataDir, "state.json"))
		return err == nil
	}) {
		t.Fatal("a gravação da inclusão não ocorreu")
	}
	connect()
	if !waitUntil(t, 2*time.Second, func() bool {
		return mgr.ActiveTickers() == 0 && mgr.GetStats().LifetimeReceivedBytes == 131072
	}) {
		t.Fatal("a transferência curta não terminou antes do prazo de gravação")
	}
	if !waitUntil(t, 4*time.Second, func() bool {
		raw, err := os.ReadFile(filepath.Join(dataDir, "state.json"))
		var state model.PersistedState
		return err == nil && json.Unmarshal(raw, &state) == nil &&
			len(state.Torrents) == 1 && state.Torrents[0].ReceivedBytes == 131072
	}) {
		t.Fatal("o sampler parou e os bytes ficaram pendentes no state.json")
	}
}

func TestVerifyReportsReadEIO(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want model.TorrentStatus
	}{
		{"falha de leitura", syscall.EIO, model.StatusError},
		{"peça incompleta", io.ErrUnexpectedEOF, model.StatusPaused},
		{"arquivo ausente", syscall.ENOENT, model.StatusPaused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mgr, added, inject := newReadErrorTorrent(t)
			inject.readError.Store(&readFault{err: tc.err})
			if _, err := mgr.Verify(added.InfoHash); err != nil {
				t.Fatal(err)
			}
			if !waitUntil(t, 2*time.Second, func() bool {
				got, err := mgr.GetTorrent(added.InfoHash)
				return err == nil && got.Status != model.StatusVerifying
			}) {
				t.Fatal("verificação não terminou")
			}
			got, err := mgr.GetTorrent(added.InfoHash)
			if err != nil || got.Status != tc.want {
				t.Fatalf("resultado da verificação: %+v, %v", got, err)
			}
			if tc.want == model.StatusError {
				if got.Error == nil || got.Error.Code != model.TorrentErrorOther ||
					!strings.Contains(got.Error.Message, tc.err.Error()) {
					t.Fatalf("o erro da verificação perdeu a mensagem: %+v", got.Error)
				}
			} else if got.Error != nil {
				t.Fatalf("peça incompleta virou erro do torrent: %+v", got.Error)
			}
		})
	}
}

func TestRemoveDuringVerifyReadEIO(t *testing.T) {
	mgr, added, inject := newReadErrorTorrent(t)
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	finishRead := func() { releaseOnce.Do(func() { close(release) }) }
	defer finishRead()
	inject.readError.Store(&readFault{err: syscall.EIO, before: sync.OnceFunc(func() {
		close(started)
		<-release
	})})
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("a verificação não chegou ao armazenamento")
	}
	finished := make(chan error, 1)
	go func() {
		_, err := mgr.Remove(added.InfoHash, false)
		finished <- err
	}()
	// Dê a Drop tempo de esperar pela leitura bloqueada.
	time.Sleep(50 * time.Millisecond)
	finishRead()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Remove travou ao esperar pela leitura com EIO")
	}

}

func newReadErrorTorrent(t *testing.T) (*manager.Manager, model.Torrent, *errInjectStorage) {
	t.Helper()
	content := bytes.Repeat([]byte("cor8"), 4096)
	saveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(saveDir, "verification.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	var inject *errInjectStorage
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		WrapStorage: func(base storage.ClientImplCloser) storage.ClientImplCloser {
			inject = &errInjectStorage{ClientImplCloser: base}
			return inject
		},
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	// Evite bloquear o processo de teste ao reproduzir o deadlock original.
	t.Cleanup(func() {
		closed := make(chan struct{})
		go func() {
			_ = mgr.Close()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(time.Second):
			t.Error("o motor não encerrou")
		}
	})
	added, err := mgr.AddTorrentBytes(buildTestTorrent(t, "verification.bin", "", content), saveDir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 2*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.Status == model.StatusPaused && got.IsCompleted
	}) {
		t.Fatal("o arquivo de teste não foi verificado")
	}
	return mgr, added, inject
}

type readFault struct {
	err    error
	before func()
}

func (p *errInjectPiece) ReadAt(b []byte, off int64) (int, error) {
	if fault := p.parent.readError.Load(); fault != nil {
		if fault.before != nil {
			fault.before()
		}
		if fault.err != nil {
			return 0, fault.err
		}
	}
	return p.PieceImpl.ReadAt(b, off)
}

func TestSamplerStopsWithNoSelectedFiles(t *testing.T) {
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		DefaultSavePath: t.TempDir(), TickerInterval: 20 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	raw := buildTestTorrent(t, "unselected.bin", "", make([]byte, 32768))
	added, err := mgr.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveTickers() == 1 }) {
		t.Fatal("o sampler não começou com o arquivo selecionado")
	}
	got, err := mgr.UpdateFiles(added.InfoHash, []model.FileSelectionUpdate{
		{Index: model.FileIndex(0), Selected: boolPtr(false)},
	})
	if err != nil || got.TotalBytes != 0 {
		t.Fatalf("torrent depois de desmarcar: %+v, %v", got, err)
	}
	if !waitUntil(t, 300*time.Millisecond, func() bool { return mgr.ActiveTickers() == 0 }) {
		t.Fatal("o sampler continuou ativo com todos os arquivos desmarcados e sem envio")
	}
}
