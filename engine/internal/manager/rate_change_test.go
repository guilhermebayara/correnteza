package manager_test

import (
	"bytes"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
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

func TestDownloadResumesImmediatelyAfterLimitChange(t *testing.T) {
	payload := bytes.Repeat([]byte("cor8"), 1<<20)
	_, _, raw := startLocalSeeder(t, "download.bin", payload)
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		DefaultSavePath: t.TempDir(),
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	slow, unlimited := int64(1), int64(0)
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{DownloadLimit: &slow}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AddTorrentBytes(raw, "", false); err != nil {
		t.Fatal(err)
	}
	received := func() int64 { return mgr.GetStats().LifetimeReceivedBytes }
	if !waitUntil(t, 4*time.Second, func() bool { return received() >= 32<<10 }) {
		t.Fatal("não houve tráfego para esgotar a reserva de recebimento")
	}
	time.Sleep(150 * time.Millisecond)
	atChange := received()
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{DownloadLimit: &unlimited}); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 900*time.Millisecond, func() bool { return received() > atChange+32<<10 }) {
		t.Fatalf("download preso no limite anterior: %d antes, %d depois", atChange, received())
	}
}

func TestUploadResumesImmediatelyAfterLimitChange(t *testing.T) {
	payload := bytes.Repeat([]byte("cor8"), 1<<20)
	raw := buildTestTorrent(t, "upload.bin", "", payload)
	saveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(saveDir, "upload.bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{DefaultSavePath: saveDir}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	slow, unlimited := int64(1), int64(0)
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{UploadLimit: &slow}); err != nil {
		t.Fatal(err)
	}
	added, err := mgr.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 3*time.Second, func() bool {
		torrent, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && torrent.IsCompleted && torrent.Status == model.StatusSeeding
	}) {
		t.Fatal("o torrent local não ficou disponível para upload")
	}
	newRateTestLeecher(t, raw, mgr.LocalPort(), 0)
	sent := func() int64 { return mgr.GetStats().LifetimeSentBytes }
	if !waitUntil(t, 4*time.Second, func() bool { return sent() >= 32<<10 }) {
		t.Fatal("não houve tráfego para esgotar a reserva de envio")
	}
	time.Sleep(150 * time.Millisecond)
	atChange := sent()
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{UploadLimit: &unlimited}); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 900*time.Millisecond, func() bool { return sent() > atChange+32<<10 }) {
		t.Fatalf("upload preso no limite anterior: %d antes, %d depois", atChange, sent())
	}
}

func TestUploadLimitChangeKeepsAcceptedLargeBlock(t *testing.T) {
	const block = 128 << 10
	payload := bytes.Repeat([]byte("cor8"), block/4)
	raw := buildTestTorrentWithPieceSize(t, "large.bin", "", payload, block)
	saveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(saveDir, "large.bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	var store *errInjectStorage
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		DefaultSavePath: saveDir,
		WrapStorage: func(base storage.ClientImplCloser) storage.ClientImplCloser {
			store = &errInjectStorage{ClientImplCloser: base}
			return store
		},
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	added, err := mgr.AddTorrentBytes(raw, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 2*time.Second, func() bool {
		got, err := mgr.GetTorrent(added.InfoHash)
		return err == nil && got.Status == model.StatusSeeding
	}) {
		t.Fatal("o arquivo local não ficou disponível para upload")
	}

	accepted, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	store.readError.Store(&readFault{before: sync.OnceFunc(func() {
		close(accepted)
		<-release
	})})
	lt := newRateTestLeecher(t, raw, mgr.LocalPort(), block)

	select {
	case <-accepted:
	case <-time.After(3 * time.Second):
		t.Fatal("a requisição de 128 KiB não chegou ao armazenamento")
	}

	// O bloco já passou pela validação com o limite ilimitado.
	slow := int64(1)
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{UploadLimit: &slow}); err != nil {
		t.Fatal(err)
	}
	unblock()
	time.Sleep(50 * time.Millisecond)

	unlimited := int64(0)
	if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{UploadLimit: &unlimited}); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 900*time.Millisecond, func() bool { return lt.BytesCompleted() == block }) {
		t.Fatal("o bloco de 128 KiB não foi enviado após a troca")
	}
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
