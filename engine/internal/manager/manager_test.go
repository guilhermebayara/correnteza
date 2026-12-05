package manager_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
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
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

func buildTestTorrent(t *testing.T, name string, announce string, content []byte) []byte {
	t.Helper()
	const pieceLen = 16384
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
		PieceLength: pieceLen,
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

func TestNoTickerWithoutSubscriber(t *testing.T) {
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

	raw := buildTestTorrent(t, "active-no-sub.bin", "", bytes.Repeat([]byte("a"), 32768))
	if _, err := mgr.AddTorrentBytes(raw, saveDir, false); err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	if got := mgr.ActiveTickers(); got != 0 {
		t.Fatalf("expected 0 active tickers without subscriber, got %d", got)
	}
}

func TestIdleQueueEmitsOnlyDiscreteSnapshots(t *testing.T) {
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

	raw1 := buildTestTorrent(t, "idle-one.bin", "", bytes.Repeat([]byte("1"), 32768))
	if _, err := mgr.AddTorrentBytes(raw1, saveDir, true); err != nil {
		t.Fatalf("AddTorrentBytes 1: %v", err)
	}

	ch, unsub := mgr.Subscribe()
	defer unsub()

	select {
	case snap := <-ch:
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
	case snap := <-ch:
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
		DefaultSavePath: saveDir,
		TickerInterval:  20 * time.Millisecond,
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
	case evt := <-lcCh:
		if evt.InfoHash != added.InfoHash || evt.Name != fileName {
			t.Fatalf("unexpected completed event: %+v", evt)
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
