package manager

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// Uma pasta comum dentro da raiz dos volumes, no mesmo dispositivo, é o que
// sobra num ponto de montagem sem disco: não conta como volume montado.
func TestLeftoverMountFolderIsNotAMount(t *testing.T) {
	root := t.TempDir()
	leftover := filepath.Join(root, "ExtDisk")
	if err := os.Mkdir(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(leftover)
	if err != nil {
		t.Fatal(err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if isMountPoint(rootInfo, fi) {
		t.Fatal("pasta comum no mesmo dispositivo foi tratada como volume montado")
	}
}

// O 400 de um .torrent que o storage recusa solta o torrent no cliente da
// biblioteca e não deixa cache nem linha no state.json, conferido logo depois
// da recusa.
func TestRefusedUploadLeavesNothingBehind(t *testing.T) {
	dataDir := t.TempDir()
	m, err := NewWithOptions(dataDir, Options{DefaultSavePath: t.TempDir(), VolumesRoot: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	save := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(save, "Fora")); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{Name: "Fora", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Path: []string{"a.bin"}, Length: 1024}}}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	mi := &metainfo.MetaInfo{InfoBytes: infoBytes}
	if err := mi.Write(&buf); err != nil {
		t.Fatal(err)
	}
	ih := mi.HashInfoBytes().HexString()

	if _, err := m.AddTorrentBytes(buf.Bytes(), save, true); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("esperava ErrBadRequest, veio %v", err)
	}
	if n := len(m.client.Torrents()); n != 0 {
		t.Fatalf("o cliente ainda guarda %d torrent(s)", n)
	}
	if _, err := os.Stat(m.torrentCachePath(ih)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sobrou cache: %v", err)
	}
	m.mu.Lock()
	saveErr := m.saveStateLocked()
	m.mu.Unlock()
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	if raw, _ := os.ReadFile(filepath.Join(dataDir, "state.json")); strings.Contains(string(raw), ih) {
		t.Fatalf("o torrent recusado ficou no state.json: %s", raw)
	}
}

// Grafias diferentes da mesma pasta (link, e maiúsculas onde o sistema de
// arquivos não diferencia) contam como a pasta protegida.
func TestProtectedRootByIdentity(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "Dados")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "atalho")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(data, "x"),
		filepath.Join(link, "Dados", "novo", "y"),
	} {
		if !insideProtected(p, []string{data}) {
			t.Fatalf("%s devia contar como dentro da pasta protegida", p)
		}
	}
	if insideProtected(filepath.Join(root, "Outra"), []string{data}) {
		t.Fatal("pasta vizinha contou como protegida")
	}
}
