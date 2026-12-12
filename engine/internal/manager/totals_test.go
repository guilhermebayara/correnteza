package manager_test

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

// O modo totals avisa a velocidade enquanto baixa e volta a zero quando para,
// sem snapshot da fila.
func TestTotalsStreamFollowsTransferAndReturnsToZero(t *testing.T) {
	seederDir := t.TempDir()
	payload := make([]byte, 8*1024*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	const fileName = "totais.bin"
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
	// Envio limitado, para a transferência durar vários ticks do amostrador.
	seederCfg.MaxAllocPeerRequestDataPerConn = 256 * 1024
	seederCfg.UploadRateLimiter = rate.NewLimiter(2*1024*1024, seederCfg.MaxAllocPeerRequestDataPerConn)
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
		b, _ := bencode.Marshal(map[string]any{"interval": 1, "peers": string(compact)})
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

	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		TickerInterval:    200 * time.Millisecond,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer mgr.Close()

	ch, unsub := mgr.SubscribeTotals()
	defer unsub()
	first := <-ch
	if first.Name != "totals" || first.Data.(model.TotalsEvent) != (model.TotalsEvent{}) {
		t.Fatalf("primeiro evento devia ser o par zerado, veio %+v", first)
	}

	added, err := mgr.AddTorrentBytes(rawTorrent, "", false)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	deadline := time.After(20 * time.Second)
	sawDownload := false
	for !sawDownload {
		select {
		case event := <-ch:
			if event.Name != "totals" {
				t.Fatalf("mode=totals só manda totais, veio %q", event.Name)
			}
			sawDownload = event.Data.(model.TotalsEvent).TotalDownloadSpeed > 0
		case <-deadline:
			list := mgr.ListTorrents()
			t.Fatalf("nenhum total com download durante a transferência: %+v", list)
		}
	}
	if _, err := mgr.Pause(added.InfoHash); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	for {
		select {
		case event := <-ch:
			if event.Data.(model.TotalsEvent) == (model.TotalsEvent{}) {
				return
			}
		case <-deadline:
			t.Fatal("o total não voltou a zero depois da pausa")
		}
	}
}
