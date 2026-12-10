package manager_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

func boolPtr(v bool) *bool                             { return &v }
func prioPtr(v model.FilePriority) *model.FilePriority { return &v }

func buildTestTorrent(t *testing.T, name string, announce string, content []byte) []byte {
	t.Helper()
	return buildTestTorrentWithPieceSize(t, name, announce, content, 16384)
}

func buildTestTorrentWithPieceSize(t *testing.T, name string, announce string, content []byte, pieceLen int) []byte {
	t.Helper()
	numPieces := (len(content) + pieceLen - 1) / pieceLen
	if numPieces == 0 {
		numPieces = 1
	}
	pieces := make([]byte, 0, numPieces*sha1.Size)
	for off := 0; off < len(content); off += pieceLen {
		end := min(off+pieceLen, len(content))
		sum := sha1.Sum(content[off:end])
		pieces = append(pieces, sum[:]...)
	}
	info := metainfo.Info{
		Name:        name,
		Length:      int64(len(content)),
		PieceLength: int64(pieceLen),
		Pieces:      pieces,
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatalf("marshal info: %v", err)
	}
	mi := metainfo.MetaInfo{
		Announce:  announce,
		InfoBytes: infoBytes,
	}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatalf("write metainfo: %v", err)
	}
	return buf.Bytes()
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return cond()
}

func TestSamplerRunsOnlyDuringTransfer(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath: saveDir,
		TickerInterval:  20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	// Paused torrent -> no sampler running.
	raw := buildTestTorrent(t, "paused-no-sub.bin", "", bytes.Repeat([]byte("a"), 32768))
	added, err := mgr.AddTorrentBytes(raw, saveDir, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := mgr.ActiveTickers(); got != 0 {
		t.Fatalf("expected 0 active samplers for paused torrent, got %d", got)
	}
	if hist := mgr.GetSpeedHistory(); len(hist.Samples) != 0 {
		t.Fatalf("expected 0 speed samples while paused, got %d", len(hist.Samples))
	}

	// Resuming an incomplete torrent starts sampling even with no SSE subscriber (for speed history).
	if _, err := mgr.Resume(added.InfoHash); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !waitUntil(t, time.Second, func() bool {
		return mgr.ActiveTickers() == 1 && len(mgr.GetSpeedHistory().Samples) > 0
	}) {
		t.Fatalf("expected sampler running and recording history without subscriber")
	}

	// Pausing again stops sampling.
	if _, err := mgr.Pause(added.InfoHash); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveTickers() == 0 }) {
		t.Fatalf("expected sampler to stop after pause, got %d", mgr.ActiveTickers())
	}
}

func TestIdleQueueEmitsOnlyDiscreteSnapshots(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	raw1 := buildTestTorrent(t, "idle-one.bin", "", bytes.Repeat([]byte("1"), 32768))
	if _, err := mgr.AddTorrentBytes(raw1, saveDir, true); err != nil {
		t.Fatalf("AddTorrentBytes 1: %v", err)
	}

	ch, unsub := mgr.Subscribe()
	defer unsub()

	select {
	case evt := <-ch:
		snap := evt.Data.(model.SnapshotEvent)
		if len(snap.Torrents) != 1 {
			t.Fatalf("expected 1 torrent in initial snapshot, got %d", len(snap.Torrents))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial snapshot")
	}

	if got := mgr.ActiveTickers(); got != 0 {
		t.Fatalf("expected 0 active tickers for idle queue, got %d", got)
	}

	// Verify no periodic snapshots arrive while idle
	select {
	case extra := <-ch:
		t.Fatalf("unexpected periodic snapshot while idle: %+v", extra)
	case <-time.After(120 * time.Millisecond):
	}

	// Adding another paused torrent keeps queue idle but emits one discrete snapshot immediately
	raw2 := buildTestTorrent(t, "idle-two.bin", "", bytes.Repeat([]byte("2"), 32768))
	if _, err := mgr.AddTorrentBytes(raw2, saveDir, true); err != nil {
		t.Fatalf("AddTorrentBytes 2: %v", err)
	}

	select {
	case evt := <-ch:
		snap := evt.Data.(model.SnapshotEvent)
		if len(snap.Torrents) != 2 {
			t.Fatalf("expected 2 torrents in discrete snapshot, got %d", len(snap.Torrents))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for discrete snapshot after add")
	}

	if got := mgr.ActiveTickers(); got != 0 {
		t.Fatalf("expected 0 active tickers after discrete add, got %d", got)
	}
}

func TestTickerSwitchNeverConcurrent(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath: saveDir,
		TickerInterval:  10 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	raw := buildTestTorrent(t, "race-ticker.bin", "", bytes.Repeat([]byte("r"), 32768))
	added, err := mgr.AddTorrentBytes(raw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 25 {
			if i%2 == 0 {
				_, _ = mgr.Pause(added.InfoHash)
			} else {
				_, _ = mgr.Resume(added.InfoHash)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for range 20 {
			_, unsub := mgr.Subscribe()
			time.Sleep(6 * time.Millisecond)
			unsub()
		}
	}()
	wg.Wait()

	if maxTickers := mgr.MaxConcurrentTickers(); maxTickers > 1 {
		t.Fatalf("detected concurrent tickers: max=%d (want <= 1)", maxTickers)
	}
}

func TestPieceCompletionWatchDemandDrivenAndLocalSwarm(t *testing.T) {
	// Start local seeder on 127.0.0.1 with local HTTP tracker
	seederDir := t.TempDir()
	payload := make([]byte, 64*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	const fileName = "swarm-complete.bin"
	if err := os.WriteFile(filepath.Join(seederDir, fileName), payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	seederCfg := torrent.NewDefaultClientConfig()
	seederCfg.DataDir = t.TempDir()
	seederCfg.ListenHost = func(string) string { return "127.0.0.1" }
	seederCfg.ListenPort = 0
	seederCfg.NoDHT = true
	seederCfg.NoDefaultPortForwarding = true
	seederCfg.DisableIPv6 = true
	seederCfg.Seed = true
	seederCfg.DefaultStorage = storage.NewFile(seederDir)
	seederClient, err := torrent.NewClient(seederCfg)
	if err != nil {
		t.Fatalf("seeder NewClient: %v", err)
	}
	defer seederClient.Close()

	seederPort := seederClient.LocalPort()
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compact := make([]byte, 6)
		copy(compact[:4], net.ParseIP("127.0.0.1").To4())
		binary.BigEndian.PutUint16(compact[4:6], uint16(seederPort))
		b, _ := bencode.Marshal(map[string]any{
			"interval": 1,
			"peers":    string(compact),
		})
		_, _ = w.Write(b)
	}))
	defer tracker.Close()

	rawTorrent := buildTestTorrent(t, fileName, tracker.URL+"/announce", payload)
	mi, err := metainfo.Load(bytes.NewReader(rawTorrent))
	if err != nil {
		t.Fatalf("metainfo.Load: %v", err)
	}
	st, err := seederClient.AddTorrent(mi)
	if err != nil {
		t.Fatalf("seeder AddTorrent: %v", err)
	}
	<-st.GotInfo()
	st.VerifyData()

	// Part A: demand-driven subscription checks on paused torrent
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	// Part A: demand-driven subscription checks on an unseeded incomplete torrent
	unseededRaw := buildTestTorrent(t, "unseeded-watch.bin", "", bytes.Repeat([]byte("w"), 32768))
	unseeded, err := mgr.AddTorrentBytes(unseededRaw, saveDir, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes unseeded: %v", err)
	}

	if got := mgr.ActiveCompletionWatchers(); got != 0 {
		t.Fatalf("expected 0 watchers without listeners, got %d", got)
	}

	// Unpaused with full subscriber (ticker running) -> 0 watchers
	if _, err := mgr.Resume(unseeded.InfoHash); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	_, unsubFull := mgr.Subscribe()
	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveTickers() == 1 }) {
		t.Fatalf("expected active ticker with mode=full subscriber")
	}
	if got := mgr.ActiveCompletionWatchers(); got != 0 {
		t.Fatalf("expected 0 watchers while mode=full ticker runs, got %d", got)
	}
	unsubFull()

	// Pause first, subscribe lifecycle -> still 0 (paused), then resume -> 1 watcher
	if _, err := mgr.Pause(unseeded.InfoHash); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	_, unsubLC := mgr.SubscribeLifecycle()
	if got := mgr.ActiveCompletionWatchers(); got != 0 {
		t.Fatalf("expected 0 watchers for paused torrent, got %d", got)
	}

	if _, err := mgr.Resume(unseeded.InfoHash); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveCompletionWatchers() == 1 }) {
		t.Fatalf("expected 1 watcher when mode=lifecycle is active, got %d", mgr.ActiveCompletionWatchers())
	}

	// Unsubscribing drops watchers back to 0
	unsubLC()
	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveCompletionWatchers() == 0 }) {
		t.Fatalf("expected watchers to return to 0 after unsubscribe, got %d", mgr.ActiveCompletionWatchers())
	}
	if _, err := mgr.Remove(unseeded.InfoHash, false); err != nil {
		t.Fatalf("Remove unseeded: %v", err)
	}

	// Part B: local swarm completion under mode=lifecycle
	lcCh, unsubLC2 := mgr.SubscribeLifecycle()
	defer unsubLC2()

	added, err := mgr.AddTorrentBytes(rawTorrent, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes seeded: %v", err)
	}

	select {
	case sseEvt := <-lcCh:
		evt, ok := sseEvt.Data.(model.CompletedEvent)
		if !ok || evt.InfoHash != added.InfoHash || evt.Name != fileName {
			t.Fatalf("unexpected completed event: %+v", sseEvt)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for local swarm completion event")
	}

	if !waitUntil(t, time.Second, func() bool { return mgr.ActiveCompletionWatchers() == 0 }) {
		t.Fatalf("expected 0 watchers after completion, got %d", mgr.ActiveCompletionWatchers())
	}
}

func TestPersistListenPort(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	// 1. First launch picks a free port in [49152, 65535] and persists it
	mgr1, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath:   saveDir,
		PersistListenPort: true,
	}, logger)
	if err != nil {
		t.Fatalf("mgr1: %v", err)
	}
	port1 := mgr1.LocalPort()
	if port1 < 49152 || port1 > 65535 {
		mgr1.Close()
		t.Fatalf("expected port in [49152, 65535], got %d", port1)
	}
	if settings := mgr1.GetSettings(); settings.ListenPort != port1 {
		mgr1.Close()
		t.Fatalf("GetSettings().ListenPort=%d, want %d", settings.ListenPort, port1)
	}
	if err := mgr1.Close(); err != nil {
		t.Fatalf("mgr1.Close: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dataDir, "state.json"))
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	var persisted model.PersistedState
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("unmarshal state.json: %v", err)
	}
	if persisted.ListenPort != port1 {
		t.Fatalf("state.json listenPort=%d, want %d", persisted.ListenPort, port1)
	}

	// Wait briefly for OS socket teardown before reopening mgr2 on port1.
	reopenDeadline := time.Now().Add(2 * time.Second)
	for {
		ln, lErr := net.Listen("tcp", fmt.Sprintf(":%d", port1))
		if lErr == nil {
			_ = ln.Close()
			pc, pErr := net.ListenPacket("udp", fmt.Sprintf(":%d", port1))
			if pErr == nil {
				_ = pc.Close()
				break
			}
		}
		if time.Now().After(reopenDeadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// 2. Second launch reuses the exact same port
	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath:   saveDir,
		PersistListenPort: true,
	}, logger)
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	if mgr2.LocalPort() != port1 {
		mgr2.Close()
		t.Fatalf("expected reused port %d, got %d", port1, mgr2.LocalPort())
	}
	_ = mgr2.Close()

	// 3. Occupy port1 and verify fallback picks a new port, saves it, and logs warning
	var occupier net.Listener
	deadline := time.Now().Add(2 * time.Second)
	for {
		occupier, err = net.Listen("tcp", fmt.Sprintf(":%d", port1))
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("occupy port %d: %v", port1, err)
	}
	defer occupier.Close()

	var logBuf bytes.Buffer
	warnLogger := log.New(&logBuf, "", 0)
	mgr3, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath:   saveDir,
		PersistListenPort: true,
	}, warnLogger)
	if err != nil {
		t.Fatalf("mgr3 fallback: %v", err)
	}
	port3 := mgr3.LocalPort()
	_ = mgr3.Close()

	if port3 == port1 || port3 < 49152 || port3 > 65535 {
		t.Fatalf("expected new fallback port != %d in [49152, 65535], got %d", port1, port3)
	}
	if !strings.Contains(logBuf.String(), fmt.Sprintf("%d", port1)) {
		t.Fatalf("expected warning log mentioning occupied port %d, got %q", port1, logBuf.String())
	}

	raw3, _ := os.ReadFile(filepath.Join(dataDir, "state.json"))
	var persisted3 model.PersistedState
	_ = json.Unmarshal(raw3, &persisted3)
	if persisted3.ListenPort != port3 {
		t.Fatalf("expected updated listenPort %d in state.json, got %d", port3, persisted3.ListenPort)
	}

	// 4. Debug mode (PersistListenPort=false) does not persist listenPort in state.json
	debugDir := t.TempDir()
	mgrDebug, err := manager.NewWithOptions(debugDir, manager.Options{
		DefaultSavePath:   saveDir,
		ListenPort:        0,
		PersistListenPort: false,
	}, logger)
	if err != nil {
		t.Fatalf("mgrDebug: %v", err)
	}
	if mgrDebug.LocalPort() <= 0 {
		mgrDebug.Close()
		t.Fatalf("expected ephemeral port > 0, got %d", mgrDebug.LocalPort())
	}
	_ = mgrDebug.Close()

	rawDebug, err := os.ReadFile(filepath.Join(debugDir, "state.json"))
	if err != nil {
		t.Fatalf("read debug state.json: %v", err)
	}
	var persistedDebug model.PersistedState
	_ = json.Unmarshal(rawDebug, &persistedDebug)
	if persistedDebug.ListenPort != 0 {
		t.Fatalf("expected Debug state.json listenPort=0/omitted, got %d", persistedDebug.ListenPort)
	}
}

func startLocalSeeder(t *testing.T, fileName string, payload []byte) (*torrent.Client, *httptest.Server, []byte) {
	t.Helper()
	seederDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(seederDir, fileName), payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = t.TempDir()
	cfg.ListenHost = func(string) string { return "127.0.0.1" }
	cfg.ListenPort = 0
	cfg.NoDHT = true
	cfg.NoDefaultPortForwarding = true
	cfg.DisableIPv6 = true
	cfg.Seed = true
	cfg.DefaultStorage = storage.NewFile(seederDir)
	cl, err := torrent.NewClient(cfg)
	if err != nil {
		t.Fatalf("seeder NewClient: %v", err)
	}
	t.Cleanup(func() { cl.Close() })

	seederPort := cl.LocalPort()
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compact := make([]byte, 6)
		copy(compact[:4], net.ParseIP("127.0.0.1").To4())
		binary.BigEndian.PutUint16(compact[4:6], uint16(seederPort))
		b, _ := bencode.Marshal(map[string]any{
			"interval": 1,
			"peers":    string(compact),
		})
		_, _ = w.Write(b)
	}))
	t.Cleanup(tracker.Close)

	rawTorrent := buildTestTorrent(t, fileName, tracker.URL+"/announce", payload)
	mi, err := metainfo.Load(bytes.NewReader(rawTorrent))
	if err != nil {
		t.Fatalf("metainfo.Load: %v", err)
	}
	st, err := cl.AddTorrent(mi)
	if err != nil {
		t.Fatalf("seeder AddTorrent: %v", err)
	}
	<-st.GotInfo()
	st.VerifyData()
	return cl, tracker, rawTorrent
}

func TestTransferCountersAccumulateAcrossRestarts(t *testing.T) {
	payload := make([]byte, 64*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	seederClient, _, rawTorrent := startLocalSeeder(t, "counters.bin", payload)

	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr1, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr1: %v", err)
	}

	added, err := mgr1.AddTorrentBytes(rawTorrent, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr1.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted && got.ReceivedBytes >= int64(len(payload))
	}) {
		got, _ := mgr1.GetTorrent(added.InfoHash)
		mgr1.Close()
		t.Fatalf("timed out waiting for download completion, got=%+v", got)
	}

	beforeRestart, _ := mgr1.GetTorrent(added.InfoHash)
	if err := mgr1.Close(); err != nil {
		t.Fatalf("mgr1.Close: %v", err)
	}
	seederClient.Close()

	// Reopen and attach a leecher so mgr2 uploads to it on top of persisted counters.
	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	defer mgr2.Close()

	restored, err := mgr2.GetTorrent(added.InfoHash)
	if err != nil {
		t.Fatalf("GetTorrent after restart: %v", err)
	}
	if restored.ReceivedBytes != beforeRestart.ReceivedBytes {
		t.Fatalf("receivedBytes across restart = %d, want %d", restored.ReceivedBytes, beforeRestart.ReceivedBytes)
	}

	// Leecher downloads from mgr2 so sentBytes increases on top of persisted base.
	leechDir := t.TempDir()
	leechCfg := torrent.NewDefaultClientConfig()
	leechCfg.DataDir = t.TempDir()
	leechCfg.ListenHost = func(string) string { return "127.0.0.1" }
	leechCfg.ListenPort = 0
	leechCfg.NoDHT = true
	leechCfg.NoDefaultPortForwarding = true
	leechCfg.DisableIPv6 = true
	leechCfg.DefaultStorage = storage.NewFile(leechDir)
	leechClient, err := torrent.NewClient(leechCfg)
	if err != nil {
		t.Fatalf("leechClient: %v", err)
	}
	defer leechClient.Close()

	mi, _ := metainfo.Load(bytes.NewReader(rawTorrent))
	lt, err := leechClient.AddTorrent(mi)
	if err != nil {
		t.Fatalf("leecher AddTorrent: %v", err)
	}
	<-lt.GotInfo()
	lt.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: mgr2.LocalPort()}}})
	lt.DownloadAll()

	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr2.GetTorrent(added.InfoHash)
		return err == nil && got.SentBytes >= beforeRestart.SentBytes+int64(len(payload)) && got.Ratio >= 1.0
	}) {
		got, _ := mgr2.GetTorrent(added.InfoHash)
		t.Fatalf("timed out waiting for upload counters and ratio >= 1.0, got=%+v", got)
	}
}

func TestRatioWithPreexistingFilesAndZeroReceived(t *testing.T) {
	payload := make([]byte, 32*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	const fileName = "preexisting.bin"
	rawTorrent := buildTestTorrent(t, fileName, "", payload)

	saveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(saveDir, fileName), payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	dataDir := t.TempDir()
	// Pre-populate piece-completion.db using a raw client so mgr sees preexisting completed data on disk with receivedBytes == 0.
	preCfg := torrent.NewDefaultClientConfig()
	preCfg.DataDir = dataDir
	preCfg.ListenPort = 0
	preCfg.NoDHT = true
	preCfg.NoDefaultPortForwarding = true
	preCfg.DisableIPv6 = true
	preCfg.DefaultStorage = storage.NewFile(saveDir)
	preClient, err := torrent.NewClient(preCfg)
	if err != nil {
		t.Fatalf("preClient: %v", err)
	}
	mi, _ := metainfo.Load(bytes.NewReader(rawTorrent))
	pt, err := preClient.AddTorrent(mi)
	if err != nil {
		preClient.Close()
		t.Fatalf("preClient AddTorrent: %v", err)
	}
	<-pt.GotInfo()
	pt.VerifyData()
	preClient.Close()

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	added, err := mgr.AddTorrentBytes(rawTorrent, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if added.ReceivedBytes != 0 || added.DownloadedBytes != int64(len(payload)) {
		t.Fatalf("expected received=0 downloaded=%d, got received=%d downloaded=%d", len(payload), added.ReceivedBytes, added.DownloadedBytes)
	}

	// Leecher downloads from mgr so sentBytes grows while receivedBytes remains 0.
	leechCfg := torrent.NewDefaultClientConfig()
	leechCfg.DataDir = t.TempDir()
	leechCfg.ListenHost = func(string) string { return "127.0.0.1" }
	leechCfg.ListenPort = 0
	leechCfg.NoDHT = true
	leechCfg.NoDefaultPortForwarding = true
	leechCfg.DisableIPv6 = true
	leechCfg.DefaultStorage = storage.NewFile(t.TempDir())
	leechClient, err := torrent.NewClient(leechCfg)
	if err != nil {
		t.Fatalf("leechClient: %v", err)
	}
	defer leechClient.Close()

	lt, err := leechClient.AddTorrent(mi)
	if err != nil {
		t.Fatalf("leechClient AddTorrent: %v", err)
	}
	<-lt.GotInfo()
	lt.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: mgr.LocalPort()}}})
	lt.DownloadAll()

	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.SentBytes >= int64(len(payload)) && got.Ratio >= 1.0 && got.ReceivedBytes == 0
	}) {
		got, _ := mgr.GetTorrent(added.InfoHash)
		t.Fatalf("expected meaningful ratio with receivedBytes=0, got=%+v", got)
	}
}

func TestReturnedAtRatioOnePersistsAndEmitsOnce(t *testing.T) {
	payload := make([]byte, 32*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}

	// Build a two-file torrent so we can verify returned stays true after changing file selection.
	const pieceLen = 16384
	partA := payload[:16*1024]
	partB := payload[16*1024:]
	pieces := make([]byte, 0, 2*sha1.Size)
	sumA := sha1.Sum(partA)
	sumB := sha1.Sum(partB)
	pieces = append(pieces, sumA[:]...)
	pieces = append(pieces, sumB[:]...)
	info := metainfo.Info{
		Name:        "multi-returned",
		PieceLength: pieceLen,
		Pieces:      pieces,
		Files: []metainfo.FileInfo{
			{Length: int64(len(partA)), Path: []string{"part-a.bin"}},
			{Length: int64(len(partB)), Path: []string{"part-b.bin"}},
		},
	}
	infoBytes, _ := bencode.Marshal(info)
	var buf bytes.Buffer
	miMulti := metainfo.MetaInfo{InfoBytes: infoBytes}
	_ = miMulti.Write(&buf)
	multiRaw := buf.Bytes()

	saveDir := t.TempDir()
	bundleDir := filepath.Join(saveDir, "multi-returned")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(bundleDir, "part-a.bin"), partA, 0o644)
	_ = os.WriteFile(filepath.Join(bundleDir, "part-b.bin"), partB, 0o644)

	dataDir := t.TempDir()
	preCfg := torrent.NewDefaultClientConfig()
	preCfg.DataDir = dataDir
	preCfg.ListenPort = 0
	preCfg.NoDHT = true
	preCfg.NoDefaultPortForwarding = true
	preCfg.DisableIPv6 = true
	preCfg.DefaultStorage = storage.NewFile(saveDir)
	preClient, err := torrent.NewClient(preCfg)
	if err != nil {
		t.Fatalf("preClient: %v", err)
	}
	mi, _ := metainfo.Load(bytes.NewReader(multiRaw))
	pt, _ := preClient.AddTorrent(mi)
	<-pt.GotInfo()
	pt.VerifyData()
	preClient.Close()

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}

	added, err := mgr.AddTorrentBytes(multiRaw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	// Deselect part-b initially so ratio reaches 1.0 after seeding only part-a (16 KiB).
	if _, err := mgr.UpdateFiles(added.InfoHash, []model.FileSelectionUpdate{{Index: model.FileIndex(1), Selected: boolPtr(false)}}); err != nil {
		t.Fatalf("UpdateFiles: %v", err)
	}

	fullCh, unsubFull := mgr.Subscribe()
	defer unsubFull()
	lcCh, unsubLC := mgr.SubscribeLifecycle()
	defer unsubLC()

	// Drain initial snapshot.
	select {
	case <-fullCh:
	case <-time.After(time.Second):
		t.Fatal("expected initial snapshot")
	}

	// Leecher downloads part-a so mgr reaches ratio >= 1.0.
	leechCfg := torrent.NewDefaultClientConfig()
	leechCfg.DataDir = t.TempDir()
	leechCfg.ListenHost = func(string) string { return "127.0.0.1" }
	leechCfg.ListenPort = 0
	leechCfg.NoDHT = true
	leechCfg.NoDefaultPortForwarding = true
	leechCfg.DisableIPv6 = true
	leechCfg.DefaultStorage = storage.NewFile(t.TempDir())
	leechClient, err := torrent.NewClient(leechCfg)
	if err != nil {
		t.Fatalf("leechClient: %v", err)
	}
	defer leechClient.Close()

	lt, _ := leechClient.AddTorrent(mi)
	<-lt.GotInfo()
	lt.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: mgr.LocalPort()}}})
	lt.Files()[0].SetPriority(torrent.PiecePriorityNormal)
	lt.Files()[1].SetPriority(torrent.PiecePriorityNone)

	var fullReturned, lcReturned int
	deadline := time.Now().Add(15 * time.Second)
	for (fullReturned == 0 || lcReturned == 0) && time.Now().Before(deadline) {
		_, _ = mgr.GetTorrent(added.InfoHash)
		select {
		case evt := <-fullCh:
			if evt.Name == "returned" {
				ret := evt.Data.(model.ReturnedEvent)
				if ret.InfoHash != added.InfoHash {
					t.Fatalf("unexpected infoHash in full returned event: %+v", ret)
				}
				fullReturned++
			}
		case evt := <-lcCh:
			if evt.Name == "returned" {
				ret := evt.Data.(model.ReturnedEvent)
				if ret.InfoHash != added.InfoHash {
					t.Fatalf("unexpected infoHash in lifecycle returned event: %+v", ret)
				}
				lcReturned++
			}
		case <-time.After(25 * time.Millisecond):
		}
	}
	if fullReturned != 1 || lcReturned != 1 {
		t.Fatalf("expected 1 returned event in both modes, got full=%d lifecycle=%d", fullReturned, lcReturned)
	}

	got, _ := mgr.GetTorrent(added.InfoHash)
	if !got.Returned || got.Status != model.StatusSeeding || got.ReturnedAt == nil {
		t.Fatalf("expected returned=true, seeding status and non-nil returnedAt, got %+v", got)
	}

	// Re-select part-b (ratio drops below 1.0): returned must remain true and never re-emit.
	updated, err := mgr.UpdateFiles(added.InfoHash, []model.FileSelectionUpdate{{Index: model.FileIndex(1), Selected: boolPtr(true)}})
	if err != nil {
		t.Fatalf("reselect part-b: %v", err)
	}
	if !updated.Returned || updated.ReturnedAt == nil {
		t.Fatalf("expected returned to remain true after changing file selection, got %+v", updated)
	}

	extraDeadline := time.After(150 * time.Millisecond)
drainLoop:
	for {
		select {
		case evt := <-fullCh:
			if evt.Name == "returned" {
				t.Fatalf("unexpected second returned event on mode=full")
			}
		case evt := <-lcCh:
			if evt.Name == "returned" {
				t.Fatalf("unexpected second returned event on mode=lifecycle")
			}
		case <-extraDeadline:
			break drainLoop
		}
	}

	unsubFull()
	unsubLC()
	if err := mgr.Close(); err != nil {
		t.Fatalf("mgr.Close: %v", err)
	}

	// Persistence across restart.
	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	defer mgr2.Close()

	restored, err := mgr2.GetTorrent(added.InfoHash)
	if err != nil {
		t.Fatalf("mgr2.GetTorrent: %v", err)
	}
	if !restored.Returned || restored.ReturnedAt == nil {
		t.Fatalf("expected returned=true after restart, got %+v", restored)
	}
}

func TestLifetimeTotalsPersistAfterRemoval(t *testing.T) {
	payload := make([]byte, 32*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	_, _, raw := startLocalSeeder(t, "lifetime.bin", payload)

	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr1, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr1: %v", err)
	}

	added, err := mgr1.AddTorrentBytes(raw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr1.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted && got.ReceivedBytes >= int64(len(payload))
	}) {
		mgr1.Close()
		t.Fatal("timed out waiting for completion")
	}

	beforeRemove, _ := mgr1.GetTorrent(added.InfoHash)
	statsBefore := mgr1.GetStats()
	if statsBefore.LifetimeReceivedBytes < beforeRemove.ReceivedBytes {
		mgr1.Close()
		t.Fatalf("expected lifetimeReceivedBytes >= %d, got %d", beforeRemove.ReceivedBytes, statsBefore.LifetimeReceivedBytes)
	}

	if _, err := mgr1.Remove(added.InfoHash, true); err != nil {
		mgr1.Close()
		t.Fatalf("Remove: %v", err)
	}

	statsAfter := mgr1.GetStats()
	if statsAfter.LifetimeReceivedBytes != statsBefore.LifetimeReceivedBytes || statsAfter.LifetimeSentBytes != statsBefore.LifetimeSentBytes {
		mgr1.Close()
		t.Fatalf("expected lifetime totals preserved after remove: before=%+v after=%+v", statsBefore, statsAfter)
	}
	snapAfter := mgr1.Snapshot()
	if snapAfter.LifetimeReceivedBytes != statsAfter.LifetimeReceivedBytes || snapAfter.LifetimeSentBytes != statsAfter.LifetimeSentBytes {
		mgr1.Close()
		t.Fatalf("snapshot lifetime mismatch: snap=%+v stats=%+v", snapAfter, statsAfter)
	}

	if err := mgr1.Close(); err != nil {
		t.Fatalf("mgr1.Close: %v", err)
	}

	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
	}, logger)
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	defer mgr2.Close()

	statsRestart := mgr2.GetStats()
	if statsRestart != statsAfter {
		t.Fatalf("expected lifetime totals across restart %+v, got %+v", statsAfter, statsRestart)
	}
}

func TestRateLimitsAndLightModeSwarm(t *testing.T) {
	// 1. Settings persistence and defaults.
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr1, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    50 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr1: %v", err)
	}

	s0 := mgr1.GetSettings()
	if s0.LightDownloadLimit != model.DefaultLightDownloadLimit || s0.LightUploadLimit != model.DefaultLightUploadLimit {
		mgr1.Close()
		t.Fatalf("unexpected default light limits: %+v", s0)
	}

	dlLimit := int64(250_000)
	ulLimit := int64(150_000)
	lightOn := true
	lightDL := int64(100_000)
	lightUL := int64(80_000)
	if _, err := mgr1.UpdateSettings(model.PatchSettingsRequest{
		DownloadLimit:      &dlLimit,
		UploadLimit:        &ulLimit,
		LightMode:          &lightOn,
		LightDownloadLimit: &lightDL,
		LightUploadLimit:   &lightUL,
	}); err != nil {
		mgr1.Close()
		t.Fatalf("UpdateSettings: %v", err)
	}
	if err := mgr1.Close(); err != nil {
		t.Fatalf("mgr1.Close: %v", err)
	}

	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    100 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	defer mgr2.Close()

	s2 := mgr2.GetSettings()
	if s2.DownloadLimit != dlLimit || s2.UploadLimit != ulLimit || !s2.LightMode || s2.LightDownloadLimit != lightDL || s2.LightUploadLimit != lightUL {
		t.Fatalf("persisted settings mismatch: %+v", s2)
	}

	// 2. Local swarm proof: verify limit holds speed in reasonable margin and toggling lightMode changes speed within a few seconds.
	// Use 2 MiB payload so download lasts long enough to observe both throttled and unthrottled phases.
	payload := make([]byte, 2*1024*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	_, _, raw := startLocalSeeder(t, "ratelimit.bin", payload)

	// Start with lightMode ON and lightDownloadLimit = 200_000 B/s (~200 KB/s).
	limit200k := int64(200_000)
	zero := int64(0)
	if _, err := mgr2.UpdateSettings(model.PatchSettingsRequest{
		DownloadLimit:      &zero,
		UploadLimit:        &zero,
		LightMode:          &lightOn,
		LightDownloadLimit: &limit200k,
	}); err != nil {
		t.Fatalf("UpdateSettings swarm: %v", err)
	}

	subCh, unsub := mgr2.Subscribe()
	defer unsub()

	startAt := time.Now()
	added, err := mgr2.AddTorrentBytes(raw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}

	// Measure over ~2.2 seconds while lightMode is ON (200 KB/s).
	// Even including initial 100 KB burst, total bytes read in ~2.2s should stay well below 800 KB.
	var lightPhaseBytes int64
	lightTimer := time.NewTimer(2 * time.Second)
	defer lightTimer.Stop()
	for {
		select {
		case <-subCh:
		case <-lightTimer.C:
			got, _ := mgr2.GetTorrent(added.InfoHash)
			lightPhaseBytes = got.DownloadedBytes
			goto checkLight
		}
	}

checkLight:
	elapsedLight := time.Since(startAt).Seconds()
	lightRate := float64(lightPhaseBytes) / elapsedLight
	// Reasonable margin around 200_000 B/s (accounting for initial burst): [70_000, 450_000].
	if lightRate < 70_000 || lightRate > 450_000 {
		t.Fatalf("lightMode rate %.0f B/s outside reasonable margin around 200000 B/s (downloaded=%d in %.2fs)", lightRate, lightPhaseBytes, elapsedLight)
	}

	// Turn lightMode OFF (unlimited downloadLimit=0): remaining ~1.5 MiB should finish within a few seconds at much higher speed.
	lightOff := false
	unlimitStart := time.Now()
	if _, err := mgr2.UpdateSettings(model.PatchSettingsRequest{
		LightMode: &lightOff,
	}); err != nil {
		t.Fatalf("disable lightMode: %v", err)
	}

	if !waitUntil(t, 5*time.Second, func() bool {
		select {
		case <-subCh:
		default:
		}
		got, err := mgr2.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted
	}) {
		got, _ := mgr2.GetTorrent(added.InfoHash)
		t.Fatalf("expected download to accelerate and finish within 5s after disabling lightMode, got=%+v", got)
	}
	unlimitElapsed := time.Since(unlimitStart).Seconds()
	unlimitBytes := int64(len(payload)) - lightPhaseBytes
	unlimitRate := float64(unlimitBytes) / unlimitElapsed
	if unlimitRate <= lightRate*1.5 {
		t.Fatalf("expected unthrottled rate (%.0f B/s) to be significantly faster than lightMode (%.0f B/s)", unlimitRate, lightRate)
	}
}

func TestFilePriorityPersistsAndUnselectedNeverDownloads(t *testing.T) {
	const pieceLen = 16384
	partA := bytes.Repeat([]byte("A"), pieceLen)
	partB := bytes.Repeat([]byte("B"), pieceLen)
	pieces := make([]byte, 0, 2*sha1.Size)
	sumA := sha1.Sum(partA)
	sumB := sha1.Sum(partB)
	pieces = append(pieces, sumA[:]...)
	pieces = append(pieces, sumB[:]...)

	seederDir := t.TempDir()
	bundleDir := filepath.Join(seederDir, "prio-bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(bundleDir, "a.bin"), partA, 0o644)
	_ = os.WriteFile(filepath.Join(bundleDir, "b.bin"), partB, 0o644)

	seederCfg := torrent.NewDefaultClientConfig()
	seederCfg.DataDir = t.TempDir()
	seederCfg.ListenHost = func(string) string { return "127.0.0.1" }
	seederCfg.ListenPort = 0
	seederCfg.NoDHT = true
	seederCfg.NoDefaultPortForwarding = true
	seederCfg.DisableIPv6 = true
	seederCfg.Seed = true
	seederCfg.DefaultStorage = storage.NewFile(seederDir)
	seederClient, err := torrent.NewClient(seederCfg)
	if err != nil {
		t.Fatalf("seederClient: %v", err)
	}
	defer seederClient.Close()

	seederPort := seederClient.LocalPort()
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compact := make([]byte, 6)
		copy(compact[:4], net.ParseIP("127.0.0.1").To4())
		binary.BigEndian.PutUint16(compact[4:6], uint16(seederPort))
		b, _ := bencode.Marshal(map[string]any{"interval": 1, "peers": string(compact)})
		_, _ = w.Write(b)
	}))
	defer tracker.Close()

	info := metainfo.Info{
		Name:        "prio-bundle",
		PieceLength: pieceLen,
		Pieces:      pieces,
		Files: []metainfo.FileInfo{
			{Length: int64(len(partA)), Path: []string{"a.bin"}},
			{Length: int64(len(partB)), Path: []string{"b.bin"}},
		},
	}
	infoBytes, _ := bencode.Marshal(info)
	mi := metainfo.MetaInfo{Announce: tracker.URL + "/announce", InfoBytes: infoBytes}
	var buf bytes.Buffer
	_ = mi.Write(&buf)
	raw := buf.Bytes()

	st, err := seederClient.AddTorrent(&mi)
	if err != nil {
		t.Fatalf("seeder AddTorrent: %v", err)
	}
	<-st.GotInfo()
	st.VerifyData()

	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr1, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr1: %v", err)
	}

	added, err := mgr1.AddTorrentBytes(raw, saveDir, true)
	if err != nil {
		mgr1.Close()
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	for _, f := range added.Files {
		if f.Priority != model.FilePriorityNormal {
			mgr1.Close()
			t.Fatalf("expected default priority normal, got %q", f.Priority)
		}
	}

	// Update file 0 priority only (without selected), and file 1 selected=false with priority=high.
	updated, err := mgr1.UpdateFiles(added.InfoHash, []model.FileSelectionUpdate{
		{Index: model.FileIndex(0), Priority: prioPtr(model.FilePriorityHigh)},
		{Index: model.FileIndex(1), Selected: boolPtr(false), Priority: prioPtr(model.FilePriorityHigh)},
	})
	if err != nil {
		mgr1.Close()
		t.Fatalf("UpdateFiles: %v", err)
	}
	if !updated.Files[0].Selected || updated.Files[0].Priority != model.FilePriorityHigh {
		mgr1.Close()
		t.Fatalf("unexpected file 0 after update: %+v", updated.Files[0])
	}
	if updated.Files[1].Selected || updated.Files[1].Priority != model.FilePriorityHigh {
		mgr1.Close()
		t.Fatalf("unexpected file 1 after update: %+v", updated.Files[1])
	}

	if err := mgr1.Close(); err != nil {
		t.Fatalf("mgr1.Close: %v", err)
	}

	// Restart and resume: persisted priorities must apply and unselected file 1 must stay at 0 bytes.
	mgr2, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("mgr2: %v", err)
	}
	defer mgr2.Close()

	restored, err := mgr2.GetTorrent(added.InfoHash)
	if err != nil {
		t.Fatalf("GetTorrent after restart: %v", err)
	}
	if restored.Files[0].Priority != model.FilePriorityHigh || restored.Files[1].Priority != model.FilePriorityHigh || restored.Files[1].Selected {
		t.Fatalf("restored priorities/selection mismatch: %+v", restored.Files)
	}

	resumed, err := mgr2.Resume(added.InfoHash)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resumed.Files[0].Priority != model.FilePriorityHigh || resumed.Files[1].Selected {
		t.Fatalf("resumed priorities/selection mismatch: %+v", resumed.Files)
	}

	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr2.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted
	}) {
		got, _ := mgr2.GetTorrent(added.InfoHash)
		t.Fatalf("timed out waiting for selected file 0 download, got=%+v", got)
	}

	final, _ := mgr2.GetTorrent(added.InfoHash)
	if final.Files[0].CompletedBytes != pieceLen {
		t.Fatalf("expected file 0 complete (%d), got %d", pieceLen, final.Files[0].CompletedBytes)
	}
	if final.Files[1].CompletedBytes != 0 {
		t.Fatalf("expected unselected file 1 (with priority=high) to remain 0 bytes, got %d", final.Files[1].CompletedBytes)
	}
}

type errInjectStorage struct {
	storage.ClientImplCloser
	writeErr  atomic.Pointer[error]
	readError atomic.Pointer[readFault]
}

func (s *errInjectStorage) OpenTorrent(ctx context.Context, info *metainfo.Info, infoHash metainfo.Hash) (storage.TorrentImpl, error) {
	ti, err := s.ClientImplCloser.OpenTorrent(ctx, info, infoHash)
	if err != nil {
		return ti, err
	}
	origPiece := ti.Piece
	ti.Piece = func(p metainfo.Piece) storage.PieceImpl {
		return &errInjectPiece{PieceImpl: origPiece(p), parent: s}
	}
	return ti, nil
}

type errInjectPiece struct {
	storage.PieceImpl
	parent *errInjectStorage
}

func (p *errInjectPiece) WriteAt(b []byte, off int64) (int, error) {
	if ep := p.parent.writeErr.Load(); ep != nil && *ep != nil {
		return 0, *ep
	}
	return p.PieceImpl.WriteAt(b, off)
}

func TestErrorCodesAndRecoveryOnResume(t *testing.T) {
	payload := make([]byte, 32*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	_, _, raw := startLocalSeeder(t, "errcodes.bin", payload)
	logger := log.New(io.Discard, "", 0)

	// 1. missing_folder on reopen + recovery on Resume.
	dataMissing := t.TempDir()
	saveMissing := filepath.Join(t.TempDir(), "folder-to-delete")
	if err := os.MkdirAll(saveMissing, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	m1, err := manager.NewWithOptions(dataMissing, manager.Options{UseIncompletePath: new(false), DefaultSavePath: saveMissing}, logger)
	if err != nil {
		t.Fatalf("m1: %v", err)
	}
	added1, err := m1.AddTorrentBytes(raw, saveMissing, true)
	if err != nil {
		m1.Close()
		t.Fatalf("AddTorrentBytes missing: %v", err)
	}
	_ = m1.Close()
	if err := os.RemoveAll(saveMissing); err != nil {
		t.Fatalf("RemoveAll saveMissing: %v", err)
	}
	m2, err := manager.NewWithOptions(dataMissing, manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir()}, logger)
	if err != nil {
		t.Fatalf("m2: %v", err)
	}
	gotMissing, err := m2.GetTorrent(added1.InfoHash)
	if err != nil {
		m2.Close()
		t.Fatalf("GetTorrent missing: %v", err)
	}
	if gotMissing.Status != model.StatusError || gotMissing.Error == nil || gotMissing.Error.Code != model.TorrentErrorMissingFolder {
		m2.Close()
		t.Fatalf("expected missing_folder error, got status=%s err=%+v", gotMissing.Status, gotMissing.Error)
	}
	// Calling Resume while still missing keeps error.
	stillErr, _ := m2.Resume(added1.InfoHash)
	if stillErr.Status != model.StatusError {
		m2.Close()
		t.Fatalf("expected error to persist while folder still missing, got %s", stillErr.Status)
	}
	// Restore folder and Resume -> exits error.
	if err := os.MkdirAll(saveMissing, 0o755); err != nil {
		m2.Close()
		t.Fatalf("recreate saveMissing: %v", err)
	}
	recovered, err := m2.Resume(added1.InfoHash)
	if err != nil {
		m2.Close()
		t.Fatalf("Resume recovered: %v", err)
	}
	if recovered.Status == model.StatusError || recovered.Error != nil {
		m2.Close()
		t.Fatalf("expected error cleared after Resume, got status=%s err=%+v", recovered.Status, recovered.Error)
	}
	_ = m2.Close()

	// 2. volume_offline on reopen + recovery on Resume.
	volRoot := t.TempDir()
	volDir := filepath.Join(volRoot, "ExtDisk")
	volSave := filepath.Join(volDir, "Torrents")
	if err := os.MkdirAll(volSave, 0o755); err != nil {
		t.Fatalf("mkdir volSave: %v", err)
	}
	dataVol := t.TempDir()
	v1, err := manager.NewWithOptions(dataVol, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		VolumesRoot:       volRoot,
	}, logger)
	if err != nil {
		t.Fatalf("v1: %v", err)
	}
	addedVol, err := v1.AddTorrentBytes(raw, volSave, true)
	if err != nil {
		v1.Close()
		t.Fatalf("AddTorrentBytes vol: %v", err)
	}
	_ = v1.Close()
	if err := os.RemoveAll(volDir); err != nil {
		t.Fatalf("RemoveAll volDir: %v", err)
	}
	v2, err := manager.NewWithOptions(dataVol, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		VolumesRoot:       volRoot,
	}, logger)
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	gotVol, _ := v2.GetTorrent(addedVol.InfoHash)
	if gotVol.Status != model.StatusError || gotVol.Error == nil || gotVol.Error.Code != model.TorrentErrorVolumeOffline {
		v2.Close()
		t.Fatalf("expected volume_offline error, got status=%s err=%+v", gotVol.Status, gotVol.Error)
	}
	if err := os.MkdirAll(volSave, 0o755); err != nil {
		v2.Close()
		t.Fatalf("recreate volSave: %v", err)
	}
	recVol, _ := v2.Resume(addedVol.InfoHash)
	if recVol.Status == model.StatusError || recVol.Error != nil {
		v2.Close()
		t.Fatalf("expected volume_offline cleared after Resume, got status=%s err=%+v", recVol.Status, recVol.Error)
	}
	_ = v2.Close()

	// 3. disk_full via WriteChunk error callback, then clear and recover on Resume.
	var injDisk *errInjectStorage
	mDisk, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		WrapStorage: func(inner storage.ClientImplCloser) storage.ClientImplCloser {
			injDisk = &errInjectStorage{ClientImplCloser: inner}
			var e error = syscall.ENOSPC
			injDisk.writeErr.Store(&e)
			return injDisk
		},
	}, logger)
	if err != nil {
		t.Fatalf("mDisk: %v", err)
	}
	defer mDisk.Close()

	addedDisk, err := mDisk.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatalf("AddTorrentBytes disk_full: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mDisk.GetTorrent(addedDisk.InfoHash)
		return err == nil && got.Status == model.StatusError && got.Error != nil && got.Error.Code == model.TorrentErrorDiskFull
	}) {
		got, _ := mDisk.GetTorrent(addedDisk.InfoHash)
		t.Fatalf("expected disk_full error, got status=%s err=%+v", got.Status, got.Error)
	}
	injDisk.writeErr.Store(nil)
	if _, err := mDisk.Resume(addedDisk.InfoHash); err != nil {
		t.Fatalf("Resume after disk_full: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mDisk.GetTorrent(addedDisk.InfoHash)
		return err == nil && got.IsCompleted && got.Error == nil
	}) {
		got, _ := mDisk.GetTorrent(addedDisk.InfoHash)
		t.Fatalf("expected download completion after clearing disk_full, got=%+v", got)
	}

	// 4. other error via WriteChunk error callback.
	mOther, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		WrapStorage: func(inner storage.ClientImplCloser) storage.ClientImplCloser {
			inj := &errInjectStorage{ClientImplCloser: inner}
			e := errors.New("simulated io failure")
			inj.writeErr.Store(&e)
			return inj
		},
	}, logger)
	if err != nil {
		t.Fatalf("mOther: %v", err)
	}
	defer mOther.Close()

	addedOther, err := mOther.AddTorrentBytes(raw, "", true)
	if err != nil {
		t.Fatalf("AddTorrentBytes other: %v", err)
	}
	if _, err := mOther.AddTorrentBytes(raw, "", true); err != nil {
		t.Fatalf("adicionar o mesmo torrent novamente: %v", err)
	}
	if _, err := mOther.Resume(addedOther.InfoHash); err != nil {
		t.Fatalf("retomar o torrent após a inclusão duplicada: %v", err)
	}
	if !waitUntil(t, 5*time.Second, func() bool {
		got, err := mOther.GetTorrent(addedOther.InfoHash)
		return err == nil && got.Status == model.StatusError && got.Error != nil && got.Error.Code == model.TorrentErrorOther
	}) {
		got, _ := mOther.GetTorrent(addedOther.InfoHash)
		t.Fatalf("expected other error, got status=%s err=%+v", got.Status, got.Error)
	}
}

func TestVerifyTransitionsAndDetectsCorruption(t *testing.T) {
	payload := make([]byte, 512*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	seederClient, _, raw := startLocalSeeder(t, "verify.bin", payload)

	saveDir := t.TempDir()
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    20 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	added, err := mgr.AddTorrentBytes(raw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted && got.Status == model.StatusSeeding
	}) {
		t.Fatal("timed out waiting for download completion")
	}

	// Verify while seeding: immediately returns verifying status, then returns to seeding.
	verifyingRes, err := mgr.Verify(added.InfoHash)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verifyingRes.Status != model.StatusVerifying {
		t.Fatalf("expected status verifying immediately, got %s", verifyingRes.Status)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.Status == model.StatusSeeding && got.IsCompleted
	}) {
		got, _ := mgr.GetTorrent(added.InfoHash)
		t.Fatalf("expected return to seeding after verify, got status=%s", got.Status)
	}

	// Stop seeder and corrupt downloaded file on disk; verify must detect missing/bad pieces and enter downloading.
	seederClient.Close()
	targetFile := filepath.Join(saveDir, "verify.bin")
	_ = os.Chmod(targetFile, 0o644)
	corrupted := make([]byte, len(payload))
	if err := os.WriteFile(targetFile, corrupted, 0o644); err != nil {
		t.Fatalf("WriteFile corrupt: %v", err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatalf("Verify after corruption: %v", err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.Status == model.StatusDownloading && !got.IsCompleted
	}) {
		got, _ := mgr.GetTorrent(added.InfoHash)
		t.Fatalf("expected status downloading and isCompleted=false after verifying corrupted file, got status=%s completed=%v", got.Status, got.IsCompleted)
	}
}

func TestSpeedHistoryRingMax600AndSnapshotLatestSample(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		DefaultSavePath: saveDir,
		TickerInterval:  2 * time.Millisecond,
	}, logger)
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	// Unpaused incomplete torrent samples continuously into the 600-slot ring.
	raw := buildTestTorrent(t, "ring600.bin", "", bytes.Repeat([]byte("z"), 32768))
	if _, err := mgr.AddTorrentBytes(raw, saveDir, false); err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}

	// Wait until more than 620 ticks have fired so wrap-around occurs.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if len(mgr.GetSpeedHistory().Samples) == 600 {
			time.Sleep(150 * time.Millisecond)
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	hist := mgr.GetSpeedHistory()
	if len(hist.Samples) != 600 {
		t.Fatalf("expected speed history ring capped at 600 samples, got %d", len(hist.Samples))
	}
	for i := 1; i < len(hist.Samples); i++ {
		prevT, err1 := time.Parse(time.RFC3339, hist.Samples[i-1].Timestamp)
		curT, err2 := time.Parse(time.RFC3339, hist.Samples[i].Timestamp)
		if err1 != nil || err2 != nil {
			t.Fatalf("invalid timestamp in speed history: %v %v", err1, err2)
		}
		if curT.Before(prevT) {
			t.Fatalf("expected oldest-first ordering at index %d: %v before %v", i, curT, prevT)
		}
	}

	snap := mgr.Snapshot()
	if snap.LatestSpeedSample == nil {
		t.Fatalf("expected non-nil SnapshotEvent.LatestSpeedSample")
	}
	last := hist.Samples[len(hist.Samples)-1]
	if *snap.LatestSpeedSample != last {
		t.Fatalf("expected LatestSpeedSample=%+v to match last ring sample=%+v", *snap.LatestSpeedSample, last)
	}
}

func TestSeedingIdleZeroPauseAndInstantWakeOnTransfer(t *testing.T) {
	payload := make([]byte, 32*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	raw := buildTestTorrent(t, "idle-seed.bin", "", payload)

	saveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(saveDir, "idle-seed.bin"), payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	dataDir := t.TempDir()
	preCfg := torrent.NewDefaultClientConfig()
	preCfg.DataDir = dataDir
	preCfg.ListenPort = 0
	preCfg.NoDHT = true
	preCfg.NoDefaultPortForwarding = true
	preCfg.DisableIPv6 = true
	preCfg.DefaultStorage = storage.NewFile(saveDir)
	preClient, err := torrent.NewClient(preCfg)
	if err != nil {
		t.Fatalf("preClient: %v", err)
	}
	mi, _ := metainfo.Load(bytes.NewReader(raw))
	pt, _ := preClient.AddTorrent(mi)
	<-pt.GotInfo()
	pt.VerifyData()
	preClient.Close()

	mgr, err := manager.NewWithOptions(dataDir, manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   saveDir,
		TickerInterval:    25 * time.Millisecond,
		IdleZeroThreshold: 3,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	added, err := mgr.AddTorrentBytes(raw, saveDir, false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}

	// Seeding with 0 peers -> sampler does not run.
	time.Sleep(80 * time.Millisecond)
	if mgr.ActiveTickers() != 0 {
		t.Fatalf("expected 0 active samplers while seeding with 0 peers, got %d", mgr.ActiveTickers())
	}

	// Connect an idle BitTorrent peer over TCP (68-byte handshake) that stays connected without requesting pieces.
	ihBytes, err := hex.DecodeString(added.InfoHash)
	if err != nil {
		t.Fatalf("hex.DecodeString: %v", err)
	}
	idleConn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mgr.LocalPort()), 2*time.Second)
	if err != nil {
		t.Fatalf("dial mgr: %v", err)
	}
	defer idleConn.Close()
	handshake := make([]byte, 68)
	handshake[0] = 19
	copy(handshake[1:20], "BitTorrent protocol")
	copy(handshake[28:48], ihBytes)
	copy(handshake[48:68], []byte("-TEST01-000000000001"))
	if _, err := idleConn.Write(handshake); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	// Drain mgr's handshake in background so TCP buffers never stall.
	go func() {
		buf := make([]byte, 1024)
		for {
			if _, rErr := idleConn.Read(buf); rErr != nil {
				return
			}
		}
	}()

	// Wait for peer connection to register while sending 0 B/s.
	if !waitUntil(t, 5*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.ActivePeers > 0
	}) {
		t.Fatal("timed out waiting for idle peer connection")
	}

	// Subscribe briefly to trigger syncTickerLocked while peer is connected at 0 B/s,
	// then wait for IdleZeroThreshold (3 ticks * 25ms) to shut down the sampler.
	lcCh, unsubLC := mgr.SubscribeLifecycle()
	defer unsubLC()
	_, unsub := mgr.Subscribe()
	unsub()

	if !waitUntil(t, 3*time.Second, func() bool {
		return mgr.ActiveTickers() == 0 && len(mgr.GetSpeedHistory().Samples) >= 3
	}) {
		t.Fatalf("expected sampler to shut down after 3 zero ticks while seeding with idle peer (tickers=%d samples=%d)",
			mgr.ActiveTickers(), len(mgr.GetSpeedHistory().Samples))
	}

	// Now a real leecher connects and downloads: storage ReadAt/WriteTo wakes sampler automatically and emits returned without polling GetTorrent!
	leechCfg := torrent.NewDefaultClientConfig()
	leechCfg.DataDir = t.TempDir()
	leechCfg.ListenHost = func(string) string { return "127.0.0.1" }
	leechCfg.ListenPort = 0
	leechCfg.NoDHT = true
	leechCfg.NoDefaultPortForwarding = true
	leechCfg.DisableIPv6 = true
	leechCfg.DefaultStorage = storage.NewFile(t.TempDir())
	leechClient, err := torrent.NewClient(leechCfg)
	if err != nil {
		t.Fatalf("leechClient: %v", err)
	}
	defer leechClient.Close()

	lt, _ := leechClient.AddTorrent(mi)
	<-lt.GotInfo()
	lt.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: mgr.LocalPort()}}})
	lt.DownloadAll()
	select {
	case sseEvt := <-lcCh:
		if sseEvt.Name != "returned" {
			t.Fatalf("expected returned event on lifecycle stream after wake, got %+v", sseEvt)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for automatic wake and returned event")
	}
}
