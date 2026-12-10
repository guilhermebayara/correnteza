package manager_test

import (
	"bytes"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/peer_protocol"
	"github.com/anacrolix/torrent/storage"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

const (
	rateTestMinimum     = 64_000
	rateTestMaxBlock    = 256 << 10
	rateTestPayloadSize = 8 << 20
)

func TestPeerDownloadRecoversFromMinimum(t *testing.T) {
	_, _, raw := startLocalSeeder(t, "download.bin", bytes.Repeat([]byte("cor9"), rateTestPayloadSize/4))
	mgr := newRateTestManager(t, nil)
	minimum, unlimited := int64(rateTestMinimum), int64(0)
	updateRateTestSettings(t, mgr, model.PatchSettingsRequest{DownloadLimit: &minimum})
	added, err := mgr.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatal(err)
	}

	received := func() int64 { return mgr.GetStats().LifetimeReceivedBytes }
	// Passe do burst inicial de 128 KiB para que haja uma leitura retardada.
	waitForRateTestBytes(t, received, (128<<10)+(32<<10))
	measureRateTestRecovery(t, received, func() {
		updateRateTestSettings(t, mgr, model.PatchSettingsRequest{DownloadLimit: &unlimited})
	})
	if !waitUntil(t, 5*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted
	}) {
		t.Fatal("o download não terminou após a retomada")
	}
}

func TestWebSeedDownloadRecoversFromMinimum(t *testing.T) {
	const fileName = "webseed.bin"
	payload := bytes.Repeat([]byte("cor11web"), rateTestPayloadSize/8)
	seed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, fileName, time.Time{}, bytes.NewReader(payload))
	}))
	defer seed.Close()
	mi, err := metainfo.Load(bytes.NewReader(buildTestTorrent(t, fileName, "", payload)))
	if err != nil {
		t.Fatal(err)
	}
	mi.UrlList = []string{seed.URL + "/" + fileName}
	var raw bytes.Buffer
	if err := mi.Write(&raw); err != nil {
		t.Fatal(err)
	}

	mgr := newRateTestManager(t, nil)
	minimum, unlimited := int64(rateTestMinimum), int64(0)
	updateRateTestSettings(t, mgr, model.PatchSettingsRequest{DownloadLimit: &minimum})
	added, err := mgr.AddTorrentBytes(raw.Bytes(), "", false)
	if err != nil {
		t.Fatal(err)
	}

	received := func() int64 { return mgr.GetStats().LifetimeReceivedBytes }
	waitForRateTestBytes(t, received, (128<<10)+(32<<10))
	measureRateTestRecovery(t, received, func() {
		updateRateTestSettings(t, mgr, model.PatchSettingsRequest{DownloadLimit: &unlimited})
	})
	if !waitUntil(t, 5*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted
	}) {
		t.Fatal("o download pela web seed não terminou após a retomada")
	}
}

func TestPeerUploadRecoversFromMinimumWithMaxBlock(t *testing.T) {
	mgr := newRateTestManager(t, nil)
	raw := addRateTestSeed(t, mgr, "upload.bin")
	minimum, unlimited := int64(rateTestMinimum), int64(0)
	updateRateTestSettings(t, mgr, model.PatchSettingsRequest{UploadLimit: &minimum})
	leecher := newRateTestLeecher(t, raw, mgr.LocalPort(), rateTestMaxBlock)

	sent := func() int64 { return mgr.GetStats().LifetimeSentBytes }
	waitForRateTestBytes(t, sent, rateTestMaxBlock)
	// Dê ao escritor tempo para agendar a tentativa do segundo bloco,
	// sem dar ao limitador tempo para repor o burst.
	time.Sleep(50 * time.Millisecond)
	if got := sent(); got != rateTestMaxBlock {
		t.Fatalf("esperava um único bloco enviado antes da troca, obtive %d bytes", got)
	}
	measureRateTestRecovery(t, sent, func() {
		updateRateTestSettings(t, mgr, model.PatchSettingsRequest{UploadLimit: &unlimited})
	})
	if !waitUntil(t, 5*time.Second, func() bool { return leecher.BytesCompleted() == rateTestPayloadSize }) {
		t.Fatal("o peer não recebeu todos os blocos após a retomada")
	}
}

func TestLightModeTogglesDuringBidirectionalTransfer(t *testing.T) {
	before := rateTestPeerWorkers()
	t.Run("enxame", func(t *testing.T) {
		var store *errInjectStorage
		mgr := newRateTestManager(t, func(base storage.ClientImplCloser) storage.ClientImplCloser {
			store = &errInjectStorage{ClientImplCloser: base}
			return store
		})
		up := addRateTestSeed(t, mgr, "send.bin")
		accepted, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		store.readError.Store(&readFault{before: sync.OnceFunc(func() {
			close(accepted)
			<-release
		})})
		leecher := newRateTestLeecher(t, up, mgr.LocalPort(), rateTestMaxBlock)
		select {
		case <-accepted:
		case <-time.After(5 * time.Second):
			t.Fatal("o bloco de 256 KiB não chegou ao armazenamento com envio ilimitado")
		}
		store.readError.Store(nil)

		// O bloco já foi aceito sem limite e ainda precisa ser reservado
		// pelo escritor quando o modo leve estiver ativo.
		lightOn, lightOff := true, false
		minimum, normal, unlimited := int64(rateTestMinimum), int64(96_000), int64(0)
		updateRateTestSettings(t, mgr, model.PatchSettingsRequest{
			LightMode: &lightOn, LightDownloadLimit: &minimum, LightUploadLimit: &minimum,
			DownloadLimit: &normal, UploadLimit: &normal,
		})
		unblock()

		_, _, down := startLocalSeeder(t, "receive.bin", bytes.Repeat([]byte("cor9"), rateTestPayloadSize/4))
		added, err := mgr.AddTorrentBytes(down, "", false)
		if err != nil {
			t.Fatal(err)
		}
		sent := func() int64 { return mgr.GetStats().LifetimeSentBytes }
		received := func() int64 { return mgr.GetStats().LifetimeReceivedBytes }
		waitForRateTestBytes(t, sent, rateTestMaxBlock)
		waitForRateTestBytes(t, received, (128<<10)+(32<<10))
		for range 8 {
			updateRateTestSettings(t, mgr, model.PatchSettingsRequest{LightMode: &lightOff})
			time.Sleep(15 * time.Millisecond)
			updateRateTestSettings(t, mgr, model.PatchSettingsRequest{LightMode: &lightOn})
			time.Sleep(15 * time.Millisecond)
		}
		if sent() >= rateTestPayloadSize || received() >= rateTestPayloadSize {
			t.Fatal("uma das transferências terminou durante os acionamentos do modo leve")
		}

		updateRateTestSettings(t, mgr, model.PatchSettingsRequest{
			LightMode: &lightOff, DownloadLimit: &unlimited, UploadLimit: &unlimited,
		})
		if !waitUntil(t, 5*time.Second, func() bool {
			got, err := mgr.GetTorrent(added.InfoHash)
			return err == nil && got.IsCompleted && leecher.BytesCompleted() == rateTestPayloadSize
		}) {
			t.Fatalf("transferência pendurada: %d bytes recebidos e %d enviados", received(), sent())
		}
	})
	if !waitUntil(t, 5*time.Second, func() bool { return rateTestPeerWorkers() <= before }) {
		t.Fatalf("goroutines de peers após encerrar o enxame: %d antes, %d depois", before, rateTestPeerWorkers())
	}
}

func newRateTestManager(t *testing.T, wrapStorage func(storage.ClientImplCloser) storage.ClientImplCloser) *manager.Manager {
	t.Helper()
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		WrapStorage:       wrapStorage,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mgr.Close(); err != nil {
			t.Error(err)
		}
	})
	return mgr
}

func addRateTestSeed(t *testing.T, mgr *manager.Manager, name string) []byte {
	t.Helper()
	payload := bytes.Repeat([]byte("cor9"), rateTestPayloadSize/4)
	raw := buildTestTorrentWithPieceSize(t, name, "", payload, rateTestMaxBlock)
	if err := os.WriteFile(filepath.Join(mgr.GetSettings().DefaultSavePath, name), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	added, err := mgr.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 5*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.IsCompleted && got.Status == model.StatusSeeding
	}) {
		t.Fatal("o torrent local não ficou disponível para upload")
	}
	return raw
}

func updateRateTestSettings(t *testing.T, mgr *manager.Manager, req model.PatchSettingsRequest) {
	t.Helper()
	if _, err := mgr.UpdateSettings(req); err != nil {
		t.Fatal(err)
	}
}

func waitForRateTestBytes(t *testing.T, counter func() int64, minimum int64) {
	t.Helper()
	if !waitUntil(t, 5*time.Second, func() bool { return counter() >= minimum }) {
		t.Fatalf("tráfego insuficiente, obtive %d bytes e esperava pelo menos %d", counter(), minimum)
	}
}

func measureRateTestRecovery(t *testing.T, counter func() int64, change func()) {
	t.Helper()
	const deadline = 5 * time.Second
	previous := counter()
	start := time.Now()
	change()
	var firstProgress time.Duration
	ok := waitUntil(t, time.Until(start.Add(deadline)), func() bool {
		gain := counter() - previous
		if firstProgress == 0 && gain > 0 {
			firstProgress = time.Since(start)
		}
		return gain >= 2<<20
	})
	elapsed := time.Since(start)
	if !ok || elapsed > deadline {
		t.Fatalf("após %v, transferiu %d bytes dos 2 MiB esperados", elapsed, counter()-previous)
	}
	t.Logf("Primeiro progresso em %v. 2 MiB transferidos após %v", firstProgress, elapsed)
}

func rateTestPeerWorkers() int {
	var stacks bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&stacks, 2)
	text := stacks.String()
	return strings.Count(text, "github.com/anacrolix/torrent.(*PeerConn).mainReadLoop(") +
		strings.Count(text, "github.com/anacrolix/torrent.(*PeerConn).peerRequestServer(") +
		strings.Count(text, "github.com/anacrolix/torrent.(*peerConnMsgWriter).run(")
}

func newRateTestLeecher(t *testing.T, raw []byte, port, chunkSize int) *torrent.Torrent {
	t.Helper()
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = t.TempDir()
	cfg.ListenHost = func(string) string { return "127.0.0.1" }
	cfg.ListenPort = 0
	cfg.NoDHT = true
	cfg.NoDefaultPortForwarding = true
	cfg.DisableIPv6 = true
	cfg.DisableUTP = true
	cfg.DefaultStorage = storage.NewFile(t.TempDir())
	client, err := torrent.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	mi, err := metainfo.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		t.Fatal(err)
	}
	spec.ChunkSize = peer_protocol.Integer(chunkSize)
	lt, _, err := client.AddTorrentSpec(spec)
	if err != nil {
		t.Fatal(err)
	}
	lt.DownloadAll()
	lt.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{
		IP: net.IPv4(127, 0, 0, 1), Port: port,
	}, Trusted: true}})
	return lt
}
