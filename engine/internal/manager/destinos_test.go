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

// Item restaurado cuja abertura a proteção recusa (o .part virou link para
// a pasta de dados) aparece com erro e não grava nada.
func TestRestoredRefusedOpenShowsError(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "Mare")
	logger := log.New(io.Discard, "", 0)
	info := metainfo.Info{Name: "Album", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Path: []string{"a.bin"}, Length: 1024}}}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := (&metainfo.MetaInfo{InfoBytes: infoBytes}).Write(&buf); err != nil {
		t.Fatal(err)
	}
	m, err := NewWithOptions(dataDir, Options{DefaultSavePath: t.TempDir(), VolumesRoot: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	added, err := m.AddTorrentBytes(buf.Bytes(), parent, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dataDir, "alvo.bin")
	if err := os.WriteFile(target, []byte("do Maré"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}

	m2, err := NewWithOptions(dataDir, Options{DefaultSavePath: t.TempDir(), VolumesRoot: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	got, err := m2.GetTorrent(added.InfoHash)
	if err != nil || got.Error == nil || !strings.Contains(got.Error.Message, "do próprio Maré") {
		t.Fatalf("esperava o erro da pasta protegida: %+v %v", got.Error, err)
	}
	if _, err := m2.Resume(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	if got, _ := m2.GetTorrent(added.InfoHash); got.Error == nil {
		t.Fatal("retomar não pode limpar a recusa")
	}
	if b, _ := os.ReadFile(target); string(b) != "do Maré" {
		t.Fatalf("o arquivo da pasta de dados mudou: %q", b)
	}
}

// Um alvo de link com outro link seguido de "..": sobe a partir do alvo real
// do link do meio, e não do texto.
func TestResolvePathDotDotAfterLink(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	if err := os.MkdirAll(filepath.Join(b, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(b, "sub"), filepath.Join(a, "meio")); err != nil {
		t.Fatal(err)
	}
	// a/fora -> a/meio/../x: o ".." sai de b/sub para b, e não volta para a.
	if err := os.Symlink(filepath.Join(a, "meio")+"/../x", filepath.Join(a, "fora")); err != nil {
		t.Fatal(err)
	}
	realB, err := filepath.EvalSymlinks(b)
	if err != nil {
		t.Fatal(err)
	}
	got := resolvePath(filepath.Join(a, "fora", "f.bin"))
	if got != filepath.Join(realB, "x", "f.bin") {
		t.Fatalf("esperava %s, veio %s", filepath.Join(realB, "x", "f.bin"), got)
	}
}

// Caminho escrito num volume presente, com link para outro volume ausente:
// vale o volume ausente.
func TestCheckVolumeFollowsLinkToOtherVolume(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Um", "Pasta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "Dois", "Dados"), filepath.Join(root, "Um", "Pasta", "atalho")); err != nil {
		t.Fatal(err)
	}
	te := checkVolumePath(root, filepath.Join(root, "Um", "Pasta", "atalho", "a.bin"))
	if te == nil || te.Code != "volume_offline" {
		t.Fatalf("esperava volume_offline, veio %+v", te)
	}
}
