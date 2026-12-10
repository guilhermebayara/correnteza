package manager

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"correnteza/engine/internal/model"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func NewOfflineForTest(t *testing.T, data, save string) *Manager {
	t.Helper()
	return testManager(t, data, Options{DefaultSavePath: save}, nil)
}

func testManager(t *testing.T, data string, opts Options, web http.RoundTripper) *Manager {
	t.Helper()
	opts.TickerInterval = 10 * time.Millisecond
	opts.newClient = func(cfg *torrent.ClientConfig) (*torrent.Client, error) {
		cfg.DisableTCP, cfg.DisableUTP, cfg.NoDHT = true, true, true
		cfg.DisableTrackers, cfg.NoDefaultPortForwarding = true, true
		cfg.WebTransport = web
		return torrent.NewClient(cfg)
	}
	m, err := NewWithOptions(data, opts, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func stageTorrent(t *testing.T) ([]byte, metainfo.MetaInfo) {
	t.Helper()
	h := sha1.Sum([]byte("mare"))
	info := metainfo.Info{Name: "Album", PieceLength: 4, Pieces: h[:], Files: []metainfo.FileInfo{{Path: []string{"vazio"}}, {Path: []string{"dados"}, Length: 4}}}
	b, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: b}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mi
}

func waitTorrent(t *testing.T, m *Manager, hash string, check func(model.Torrent) bool) model.Torrent {
	t.Helper()
	var got model.Torrent
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		var err error
		got, err = m.GetTorrent(hash)
		if err != nil {
			t.Fatal(err)
		}
		if check(got) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("torrent não chegou ao estado esperado: %+v erro=%+v", got, got.Error)
	return got
}

func TestEtapa3Espera(t *testing.T) {
	for _, magnet := range []bool{false, true} {
		t.Run(fmt.Sprint("magnet=", magnet), func(t *testing.T) {
			data, save := t.TempDir(), t.TempDir()
			m := NewOfflineForTest(t, data, save)
			raw, mi := stageTorrent(t)
			var item model.Torrent
			var err error
			if magnet {
				item, err = m.AddMagnet("magnet:?xt=urn:btih:"+mi.HashInfoBytes().HexString(), "", false, AddOptions{AwaitSelection: true})
				if err != nil || item.Status != model.StatusMetadata || !item.AwaitingSelection {
					t.Fatalf("magnet: %+v %v", item, err)
				}
				tor, _ := m.client.Torrent(mi.HashInfoBytes())
				if err = tor.SetInfoBytes(mi.InfoBytes); err != nil {
					t.Fatal(err)
				}
			} else {
				item, err = m.AddTorrentBytes(raw, "", false, AddOptions{AwaitSelection: true})
				if err != nil {
					t.Fatal(err)
				}
			}
			for attempt := 0; attempt < 2; attempt++ {
				if attempt == 1 {
					if err = m.Close(); err != nil {
						t.Fatal(err)
					}
					m = NewOfflineForTest(t, data, save)
				}
				_, cancel := m.SubscribeLifecycle()
				item = waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusAwaitingSelection && m.ActiveTickers() == 0 })
				if item.LastKnownPath != item.DownloadPath || item.SavePath != save || !item.AwaitingSelection || item.Files[0].Selected || item.Files[1].Selected || m.ActiveCompletionWatchers() != 0 {
					t.Fatalf("espera: %+v", item)
				}
				entries, err := os.ReadDir(item.DownloadPath)
				if err != nil || len(entries) != 0 {
					t.Fatalf("disco durante a espera: %v %v", entries, err)
				}
				item, err = m.UpdateFiles(item.InfoHash, nil)
				if err != nil || !item.AwaitingSelection {
					t.Fatalf("PUT vazio: %+v %v", item, err)
				}
				cancel()
			}
			if _, err = m.Pause(item.InfoHash); err != nil {
				t.Fatal(err)
			}
			item, err = m.UpdateFiles(item.InfoHash, []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}})
			if err != nil || item.AwaitingSelection || item.Status != model.StatusPaused || !item.Files[1].Selected || item.Files[0].Selected {
				t.Fatalf("escolha em pausa: %+v %v", item, err)
			}
			item, err = m.Resume(item.InfoHash)
			if err != nil || item.Status != model.StatusDownloading {
				t.Fatalf("retomada: %+v %v", item, err)
			}
		})
	}
}

// A abertura em espera deixa o teste preparar dados reais. A liberação verifica
// o hash e percorre o mesmo caminho de conclusão de uma transferência por peer.
func readyToMove(t *testing.T, m *Manager, save string) model.Torrent {
	t.Helper()
	raw, _ := stageTorrent(t)
	item, err := m.AddTorrentBytes(raw, save, false, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(item.DownloadPath, "Album")
	if err = os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "dados"), []byte("mare"), 0644); err != nil {
		t.Fatal(err)
	}
	return item
}
func selectData(t *testing.T, m *Manager, item model.Torrent) {
	t.Helper()
	if _, err := m.UpdateFiles(item.InfoHash, []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}}); err != nil {
		t.Fatal(err)
	}
}

func TestEtapa3Mover(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprint("conflito=", conflict), func(t *testing.T) {
			save := t.TempDir()
			m := NewOfflineForTest(t, t.TempDir(), save)
			item := readyToMove(t, m, save)
			src, dst := filepath.Join(item.DownloadPath, "Album", "dados"), filepath.Join(save, "Album", "dados")
			before, err := os.Stat(src)
			if err != nil {
				t.Fatal(err)
			}
			if conflict {
				if err = os.Mkdir(filepath.Dir(dst), 0755); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(dst, []byte("meu!"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			selectData(t, m, item)
			if conflict {
				got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Error != nil })
				content, err := os.ReadFile(dst)
				if got.Error.Code != model.TorrentErrorOther || !strings.Contains(got.Error.Message, "dados") || string(content) != "meu!" || err != nil {
					t.Fatalf("conflito: %+v %q %v", got.Error, content, err)
				}
				if _, err = os.Stat(src); err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(dst); err != nil {
					t.Fatal(err)
				}
				if _, err = m.Resume(item.InfoHash); err != nil {
					t.Fatal(err)
				}
			}
			got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
			after, err := os.Stat(dst)
			if err != nil || !os.SameFile(before, after) || got.LastKnownPath != save || got.DownloadPath != "" || got.ReceivedBytes != 0 {
				t.Fatalf("rename: %+v %v", got, err)
			}
			if _, err = os.Stat(src); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("origem: %v", err)
			}
		})
	}
}

func TestEtapa3Localizar(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		t.Run(fmt.Sprint("incompletos=", incomplete), func(t *testing.T) {
			data, save := t.TempDir(), t.TempDir()
			m := NewOfflineForTest(t, data, save)
			if _, err := m.UpdateSettings(model.PatchSettingsRequest{UseIncompletePath: &incomplete}); err != nil {
				t.Fatal(err)
			}
			raw, _ := stageTorrent(t)
			item, err := m.AddTorrentBytes(raw, "", true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = m.Location(item.InfoHash, save); !errors.Is(err, ErrConflict) {
				t.Fatalf("fora de erro: %v", err)
			}
			old := item.LastKnownPath
			newDir := filepath.Join(t.TempDir(), "pasta")
			if err = os.Rename(old, newDir); err != nil {
				t.Fatal(err)
			}
			item, err = m.Resume(item.InfoHash)
			if err != nil || item.Error == nil || item.Error.Code != model.TorrentErrorMissingFolder {
				t.Fatalf("pasta ausente: %+v %v", item, err)
			}
			if _, err = m.Location(item.InfoHash, data); !errors.Is(err, ErrBadRequest) {
				t.Fatalf("pasta protegida: %v", err)
			}
			if err = os.WriteFile(filepath.Join(newDir, "Album", "dados"), []byte("mare"), 0644); err != nil {
				t.Fatal(err)
			}
			item, err = m.Location(item.InfoHash, newDir)
			if err != nil || item.LastKnownPath != newDir || item.Status != model.StatusVerifying || incomplete && item.SavePath != save {
				t.Fatalf("localizar: %+v %v", item, err)
			}
			waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding && g.ReceivedBytes == 0 })
		})
	}
}

func TestEtapa3LocalizarDestinoDesconectado(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint("reinicio=", restart), func(t *testing.T) {
			data, save, volumes := t.TempDir(), t.TempDir(), t.TempDir()
			disk := filepath.Join(volumes, "Filmes")
			target := filepath.Join(disk, "Downloads")
			if err := os.MkdirAll(target, 0755); err != nil {
				t.Fatal(err)
			}
			opts := Options{DefaultSavePath: save, VolumesRoot: volumes}
			m := testManager(t, data, opts, nil)
			raw, mi := stageTorrent(t)
			item, err := m.AddTorrentBytes(raw, target, false, AddOptions{AwaitSelection: true})
			if err != nil {
				t.Fatal(err)
			}
			selectData(t, m, item)
			// Uma raiz de volumes isolada permite simular a desconexão
			// antes da última peça sem montar um disco nem abrir portas.
			if err := os.Rename(disk, filepath.Join(t.TempDir(), "desconectado")); err != nil {
				t.Fatal(err)
			}
			tor, _ := m.client.Torrent(mi.HashInfoBytes())
			piece := tor.Piece(0)
			if _, err := piece.Storage().WriteAt([]byte("mare"), 0); err != nil {
				t.Fatal(err)
			}
			if err := piece.VerifyData(); err != nil {
				t.Fatal(err)
			}
			failed := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusError })
			assertTargetError := func(g model.Torrent) {
				t.Helper()
				if g.Error == nil || g.Error.Code != model.TorrentErrorVolumeOffline || g.Error.Path != target ||
					g.LastKnownPath != target || g.DownloadPath != item.DownloadPath {
					t.Fatalf("erro do destino final: %+v erro=%+v", g, g.Error)
				}
			}
			assertTargetError(failed)
			source := filepath.Join(item.DownloadPath, "Album", "dados")
			before, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			if restart {
				if err := m.Close(); err != nil {
					t.Fatal(err)
				}
				stateBytes, err := os.ReadFile(filepath.Join(data, "state.json"))
				if err != nil {
					t.Fatal(err)
				}
				var state model.PersistedState
				if err = json.Unmarshal(stateBytes, &state); err != nil {
					t.Fatal(err)
				}
				if len(state.Torrents) != 1 || state.Torrents[0].ErrorPath != target || state.Torrents[0].Move == nil {
					t.Fatal("caminho do erro ou diário ausente no estado salvo")
				}
				m = testManager(t, data, opts, nil)
				failed, err = m.GetTorrent(item.InfoHash)
				if err != nil {
					t.Fatal(err)
				}
				assertTargetError(failed)
			}
			closedSource, _ := m.client.Torrent(mi.HashInfoBytes())
			newTarget := t.TempDir()
			moving, err := m.Location(item.InfoHash, newTarget)
			if err != nil || moving.Status != model.StatusMoving || moving.SavePath != newTarget ||
				moving.DownloadPath != item.DownloadPath {
				t.Fatalf("localizar destino: %+v %v", moving, err)
			}
			got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
			if !got.IsCompleted || got.ReceivedBytes != failed.ReceivedBytes || got.DownloadPath != "" ||
				got.LastKnownPath != newTarget {
				t.Fatalf("conclusão: %+v", got)
			}
			if sameTorrent, _ := m.client.Torrent(mi.HashInfoBytes()); sameTorrent != closedSource {
				t.Fatal("a localização religou o torrent antes de concluir a mudança")
			}
			dest := filepath.Join(newTarget, "Album", "dados")
			after, err := os.Stat(dest)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("o arquivo original não chegou ao destino: %v", err)
			}
			if content, err := os.ReadFile(dest); err != nil || string(content) != "mare" {
				t.Fatalf("conteúdo no destino: %q %v", content, err)
			}
			if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("origem depois da mudança: %v", err)
			}
		})
	}
}

func TestEtapa3RecuperaMudanca(t *testing.T) {
	data, save := t.TempDir(), t.TempDir()
	m := NewOfflineForTest(t, data, save)
	item := readyToMove(t, m, save)
	src := filepath.Join(item.DownloadPath, "Album", "dados")
	fi, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	id, err := regularID(fi)
	if err != nil {
		t.Fatal(err)
	}
	zero := filepath.Join(item.DownloadPath, "Album", "vazio")
	if err = os.WriteFile(zero, nil, 0600); err != nil {
		t.Fatal(err)
	}
	zfi, err := os.Stat(zero)
	if err != nil {
		t.Fatal(err)
	}
	zid, err := regularID(zfi)
	if err != nil {
		t.Fatal(err)
	}
	// Um arquivo já foi publicado e o outro continua na origem.
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(data, "state.json")
	b, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state model.PersistedState
	if err = json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	pt := &state.Torrents[0]
	pt.AwaitingSelection = false
	pt.SelectedFiles[1] = true
	pt.Move = &model.MovePlan{Files: []model.MoveFile{{Index: 1, Size: 4, Source: id}, {Index: 0, Source: zid}}}
	b, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(statePath, b, 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(save, "Album", "dados")
	if err = os.Mkdir(filepath.Dir(dst), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}
	m = NewOfflineForTest(t, data, save)
	got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
	if got.DownloadPath != "" || got.ReceivedBytes != 0 {
		t.Fatalf("recuperação: %+v", got)
	}
	published, err := os.Stat(filepath.Join(save, "Album", "vazio"))
	if err != nil || !os.SameFile(zfi, published) {
		t.Fatalf("segundo rename: %v", err)
	}
}

func TestEtapa3VolumeMontado(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("o disco de imagem deste teste depende do hdiutil do macOS")
	}
	checkDiskImage := func(out []byte, err error) {
		t.Helper()
		if err == nil {
			return
		}
		msg := strings.ToLower(string(out))
		if errors.Is(err, exec.ErrNotFound) || strings.Contains(msg, "device not configured") || strings.Contains(msg, "operation not permitted") || strings.Contains(msg, "permission denied") {
			t.Skipf("imagem de disco indisponível neste ambiente: %s (%v)", out, err)
		}
		t.Fatalf("hdiutil: %s (%v)", out, err)
	}
	image := filepath.Join(t.TempDir(), "volume.dmg")
	checkDiskImage(exec.Command("hdiutil", "create", "-size", "32m", "-fs", "HFS+", "-volname", "MareTeste", image).CombinedOutput())
	mount := t.TempDir()
	checkDiskImage(exec.Command("hdiutil", "attach", "-nobrowse", "-mountpoint", mount, image).CombinedOutput())
	t.Cleanup(func() {
		if out, err := exec.Command("hdiutil", "detach", mount).CombinedOutput(); err != nil {
			t.Errorf("desmontar: %s", out)
		}
	})
	m := NewOfflineForTest(t, t.TempDir(), t.TempDir())
	item := readyToMove(t, m, mount)
	selectData(t, m, item)
	waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
	b, err := os.ReadFile(filepath.Join(mount, "Album", "dados"))
	if err != nil || string(b) != "mare" {
		t.Fatalf("cópia entre volumes: %q %v", b, err)
	}
	if _, err = os.Stat(filepath.Join(item.DownloadPath, "Album", "dados")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("origem: %v", err)
	}
}

func TestEtapa3CopiaInterrompida(t *testing.T) {
	for _, diskFull := range []bool{true, false} {
		t.Run(fmt.Sprint("semEspaco=", diskFull), func(t *testing.T) {
			data, save := t.TempDir(), t.TempDir()
			m := NewOfflineForTest(t, data, save)
			item := readyToMove(t, m, save)
			entered := make(chan struct{})
			// Simula outro dispositivo e a falha após a escrita de parte do segundo
			// arquivo. Usa o mesmo temporário, diário e publicação da cópia em APFS.
			m.moveIO.device = func(string) (uint64, error) { return ^uint64(0), nil }
			calls := 0
			m.moveIO.copy = func(dst io.Writer, src io.Reader) (int64, error) {
				calls++
				if calls == 1 {
					return io.Copy(dst, src)
				}
				n, err := io.CopyN(dst, src, 2)
				if err != nil {
					return n, err
				}
				close(entered)
				if diskFull {
					return n, syscall.ENOSPC
				}
				<-m.ctx.Done()
				return n, m.ctx.Err()
			}
			src := filepath.Join(item.DownloadPath, "Album", "dados")
			dst := filepath.Join(save, "Album", "dados")
			selectData(t, m, item)
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("a cópia não começou")
			}
			if diskFull {
				got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusError })
				if got.Error.Code != model.TorrentErrorDiskFull {
					t.Fatalf("falta de espaço: %+v", got.Error)
				}
			} else {
				got, err := m.GetTorrent(item.InfoHash)
				if err != nil || got.Status != model.StatusMoving || got.IsCompleted {
					t.Fatalf("durante a cópia: %+v %v", got, err)
				}
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(src); err != nil || string(b) != "mare" {
				t.Fatalf("origem perdida: %q %v", b, err)
			}
			if _, err := os.Stat(filepath.Join(item.DownloadPath, "Album", "vazio")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("destino publicado pela metade: %v", err)
			}
			m = NewOfflineForTest(t, data, save)
			got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
			if b, err := os.ReadFile(dst); err != nil || string(b) != "mare" || got.ReceivedBytes != 0 {
				t.Fatalf("recuperação da cópia: %q %+v %v", b, got, err)
			}
			if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("origem após cópia: %v", err)
			}
			entries, err := os.ReadDir(filepath.Dir(dst))
			if err != nil || len(entries) != 2 {
				t.Fatalf("temporários após recuperar: %v %v", entries, err)
			}
		})
	}
}

// A primeira peça termina no segundo arquivo. Seu prefixo parcial precisa
// acompanhar o primeiro arquivo para a biblioteca semear a peça no destino.
func TestEtapa3PecaCompartilhada(t *testing.T) {
	save := t.TempDir()
	m := NewOfflineForTest(t, t.TempDir(), save)
	info := metainfo.Info{Name: "Dois", PieceLength: 4, Files: []metainfo.FileInfo{
		{Path: []string{"um"}, Length: 2}, {Path: []string{"dois"}, Length: 6},
	}}
	for _, b := range []string{"abcd", "efgh"} {
		h := sha1.Sum([]byte(b))
		info.Pieces = append(info.Pieces, h[:]...)
	}
	b, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: b}
	var raw bytes.Buffer
	if err = mi.Write(&raw); err != nil {
		t.Fatal(err)
	}
	item, err := m.AddTorrentBytes(raw.Bytes(), save, true, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.UpdateFiles(item.InfoHash, []model.FileSelectionUpdate{{Index: new(0), Selected: new(true)}}); err != nil {
		t.Fatal(err)
	}
	tor, _ := m.client.Torrent(mi.HashInfoBytes())
	writePiece := func(tor *torrent.Torrent, index int, block string) {
		t.Helper()
		piece := tor.Piece(index)
		if _, err := piece.Storage().WriteAt([]byte(block), 0); err != nil {
			t.Fatal(err)
		}
		if err := piece.VerifyData(); err != nil || !piece.State().Complete {
			t.Fatalf("hash da peça %d: %v", index, err)
		}
	}
	writePiece(tor, 0, "abcd")
	if _, err = m.Resume(item.InfoHash); err != nil {
		t.Fatal(err)
	}
	waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusSeeding })
	tor, _ = m.client.Torrent(mi.HashInfoBytes())
	buf := make([]byte, 4)
	if _, err := tor.Piece(0).Storage().ReadAt(buf, 0); err != nil || string(buf) != "abcd" {
		t.Fatalf("peça no destino: %q %v", buf, err)
	}
	item, err = m.UpdateFiles(item.InfoHash, []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}})
	if err != nil || item.DownloadPath != "" || item.LastKnownPath != save || item.IsCompleted {
		t.Fatalf("seleção posterior: %+v %v", item, err)
	}
	writePiece(tor, 1, "efgh")
	result, err := os.ReadFile(filepath.Join(save, "Dois", "dois"))
	if err != nil || string(result) != "cdefgh" {
		t.Fatalf("segundo arquivo: %q %v", result, err)
	}
}

func TestEtapa3LixeiraDosIncompletos(t *testing.T) {
	save := t.TempDir()
	m := NewOfflineForTest(t, t.TempDir(), save)
	item := readyToMove(t, m, save)
	if _, err := m.Pause(item.InfoHash); err != nil {
		t.Fatal(err)
	}
	selectData(t, m, item)
	tor, _ := m.client.Torrent(metainfo.NewHashFromHex(item.InfoHash))
	if err := tor.Piece(0).VerifyData(); err != nil {
		t.Fatal(err)
	}
	res, err := m.Remove(item.InfoHash, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.TrashFiles, filepath.Join(item.DownloadPath, "Album", "dados")) {
		t.Fatalf("lista da Lixeira: %+v", res)
	}
	for _, p := range res.TrashFiles {
		if !isInside(item.DownloadPath, p) {
			t.Fatalf("fora de incompletos: %q", p)
		}
	}
}

type testWebSeed struct {
	reads   atomic.Int64
	payload []byte
}

func (seed *testWebSeed) RoundTrip(req *http.Request) (*http.Response, error) {
	seed.reads.Add(1)
	w := httptest.NewRecorder()
	http.ServeContent(w, req, "mare.bin", time.Time{}, bytes.NewReader(seed.payload))
	return w.Result(), nil
}

func TestEtapa3TransferenciaAposEscolha(t *testing.T) {
	save := t.TempDir()
	seed := &testWebSeed{payload: bytes.Repeat([]byte("mare"), 16384)}
	m := testManager(t, t.TempDir(), Options{DefaultSavePath: save}, seed)
	const pieceSize = 16 << 10
	info := metainfo.Info{Name: "mare.bin", PieceLength: pieceSize, Length: int64(len(seed.payload))}
	for pos := 0; pos < len(seed.payload); pos += pieceSize {
		h := sha1.Sum(seed.payload[pos : pos+pieceSize])
		info.Pieces = append(info.Pieces, h[:]...)
	}
	b, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: b, UrlList: []string{"http://fonte.invalid/mare.bin"}}
	var raw bytes.Buffer
	if err = mi.Write(&raw); err != nil {
		t.Fatal(err)
	}
	events, cancel := m.SubscribeLifecycle()
	defer cancel()
	item, err := m.AddTorrentBytes(raw.Bytes(), "", false, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	if seed.reads.Load() != 0 || item.ReceivedBytes != 0 {
		t.Fatal("houve transferência durante a espera")
	}
	target := t.TempDir()
	if _, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{
		SavePath:   &target,
		Sequential: new(true),
		Files:      []model.FileSelectionUpdate{{Index: new(0), Selected: new(true)}},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Name != "completed" {
			t.Fatalf("evento inesperado: %s", ev.Name)
		}
	case <-time.After(5 * time.Second):
		got, _ := m.GetTorrent(item.InfoHash)
		t.Fatalf("sem conclusão: %+v, erro=%+v", got, got.Error)
	}
	got, err := m.GetTorrent(item.InfoHash)
	if err != nil || got.Status != model.StatusSeeding || !got.Sequential || got.DownloadPath != "" || got.SavePath != target ||
		seed.reads.Load() == 0 || got.ReceivedBytes != info.Length {
		t.Fatalf("conclusão: %+v %v", got, err)
	}
	final, err := os.ReadFile(filepath.Join(target, "mare.bin"))
	if err != nil || !bytes.Equal(final, seed.payload) {
		t.Fatalf("conteúdo final: %v", err)
	}
}
