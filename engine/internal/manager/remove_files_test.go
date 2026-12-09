package manager_test

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

// Com o disco desconectado, apagar com os arquivos recusa e deixa o torrent
// na lista; tirar só da lista continua funcionando.
func TestRemoveWithFilesRefusesWhenVolumeOffline(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	raw := buildTestTorrent(t, "offline.bin", "", bytes.Repeat([]byte("o"), 32768))

	volRoot := t.TempDir()
	volDir := filepath.Join(volRoot, "ExtDisk")
	volSave := filepath.Join(volDir, "Torrents")
	if err := os.MkdirAll(volSave, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		DefaultSavePath: t.TempDir(),
		VolumesRoot:     volRoot,
	}, logger)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	defer mgr.Close()

	added, err := mgr.AddTorrentBytes(raw, volSave, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if err := os.RemoveAll(volDir); err != nil {
		t.Fatalf("desconectar: %v", err)
	}

	_, err = mgr.Remove(added.InfoHash, true)
	var unreachable *manager.FilesUnreachableError
	if !errors.Is(err, manager.ErrFilesUnreachable) || !errors.As(err, &unreachable) || unreachable.Message == "" {
		t.Fatalf("esperava ErrFilesUnreachable com mensagem, veio %v", err)
	}
	if _, err := mgr.GetTorrent(added.InfoHash); err != nil {
		t.Fatalf("o torrent devia continuar na lista: %v", err)
	}

	res, err := mgr.Remove(added.InfoHash, false)
	if err != nil || !res.Deleted || res.DeletedFiles {
		t.Fatalf("tirar só da lista: res=%+v err=%v", res, err)
	}
	if _, err := mgr.GetTorrent(added.InfoHash); !errors.Is(err, manager.ErrNotFound) {
		t.Fatalf("esperava fora da lista, veio %v", err)
	}
}

// Pasta apagada num disco presente não tem o que apagar: sai da lista sem erro.
func TestRemoveWithFilesMissingFolderStillRemoves(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	raw := buildTestTorrent(t, "missing.bin", "", bytes.Repeat([]byte("m"), 32768))
	saveDir := filepath.Join(t.TempDir(), "sumiu")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{DefaultSavePath: t.TempDir()}, logger)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	defer mgr.Close()

	added, err := mgr.AddTorrentBytes(raw, saveDir, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if err := os.RemoveAll(saveDir); err != nil {
		t.Fatalf("apagar pasta: %v", err)
	}
	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || !res.Deleted || res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

type fileSpec struct {
	path    []string
	content []byte
}

// buildMultiFileTorrent monta um .torrent de várias partes com os conteúdos dados.
func buildMultiFileTorrent(t *testing.T, name string, files []fileSpec) []byte {
	t.Helper()
	const pieceLen = 16384
	var all []byte
	info := metainfo.Info{Name: name, PieceLength: pieceLen}
	for _, f := range files {
		all = append(all, f.content...)
		info.Files = append(info.Files, metainfo.FileInfo{Path: f.path, Length: int64(len(f.content))})
	}
	for off := 0; off < len(all); off += pieceLen {
		sum := sha1.Sum(all[off:min(off+pieceLen, len(all))])
		info.Pieces = append(info.Pieces, sum[:]...)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatalf("marshal info: %v", err)
	}
	var buf bytes.Buffer
	if err := (&metainfo.MetaInfo{InfoBytes: infoBytes}).Write(&buf); err != nil {
		t.Fatalf("write metainfo: %v", err)
	}
	return buf.Bytes()
}

func newRemoveManager(t *testing.T) *manager.Manager {
	t.Helper()
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{DefaultSavePath: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("%s devia continuar no disco: %v", path, err)
	}
}

func mustBeGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s devia ter sido apagado: %v", path, err)
	}
}

// addVerified grava os arquivos no destino, adiciona o torrent e espera o
// motor conferir as peças, como acontece com um download de verdade. Só o que
// o motor conferiu pode sair do disco.
func addVerified(t *testing.T, mgr *manager.Manager, raw []byte, save string, files map[string][]byte, want float64) model.Torrent {
	t.Helper()
	for p, data := range files {
		writeFile(t, filepath.Join(save, p), data)
	}
	added, err := mgr.AddTorrentBytes(raw, save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if _, err := mgr.Verify(added.InfoHash); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := mgr.GetTorrent(added.InfoHash)
		if err != nil {
			t.Fatalf("GetTorrent: %v", err)
		}
		if got.Status != model.StatusVerifying && got.Progress >= want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("o motor não conferiu as peças: status=%s progresso=%v", got.Status, got.Progress)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Torrent de várias partes: apaga os arquivos da lista e as pastas que ficam
// vazias, e preserva o arquivo pessoal que o Gui pôs dentro da pasta.
func TestRemoveWithFilesDeletesOnlyTorrentFiles(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	a := bytes.Repeat([]byte("a"), 16384)
	b := bytes.Repeat([]byte("b"), 5000)
	raw := buildMultiFileTorrent(t, "Album", []fileSpec{{[]string{"cd1", "a.flac"}, a}, {[]string{"capa", "b.jpg"}, b}})
	added := addVerified(t, mgr, raw, save, map[string][]byte{
		filepath.Join("Album", "cd1", "a.flac"): a,
		filepath.Join("Album", "capa", "b.jpg"): b,
	}, 1)
	writeFile(t, filepath.Join(save, "Album", "capa", ".DS_Store"), []byte("x"))
	writeFile(t, filepath.Join(save, "Album", "minhas notas.txt"), []byte("pessoal"))

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || !res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeGone(t, filepath.Join(save, "Album", "cd1"))
	mustBeGone(t, filepath.Join(save, "Album", "capa"))
	mustExist(t, filepath.Join(save, "Album", "minhas notas.txt"))
}

// O parcial com peça conferida pelo motor sai; o parcial pessoal menor, de um
// arquivo sem peça conferida, fica.
func TestRemoveWithFilesPartialOnlyWithVerifiedPiece(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	a := bytes.Repeat([]byte("a"), 32768)
	b := bytes.Repeat([]byte("b"), 16384)
	raw := buildMultiFileTorrent(t, "Lote", []fileSpec{{[]string{"a.bin"}, a}, {[]string{"b.bin"}, b}})
	half := append(append([]byte{}, a[:16384]...), make([]byte, 16384)...)
	added := addVerified(t, mgr, raw, save, map[string][]byte{
		filepath.Join("Lote", "a.bin.part"): half,
		filepath.Join("Lote", "b.bin.part"): []byte("meu"),
	}, 1.0/3)

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || !res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeGone(t, filepath.Join(save, "Lote", "a.bin.part"))
	mustExist(t, filepath.Join(save, "Lote", "b.bin.part"))
}

// Arquivo que aparece com o nome e o tamanho do torrent depois da abertura,
// sem peça conferida, fica no disco.
func TestRemoveWithFilesKeepsUnverifiedSameSizeFile(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("s"), 16384)
	added, err := mgr.AddTorrentBytes(buildTestTorrent(t, "igual.bin", "", content), save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	writeFile(t, filepath.Join(save, "igual.bin"), content)

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(save, "igual.bin"))
}

// Uma pasta pessoal com o nome do parcial e um arquivo pessoal com o nome do
// torrent mas outro tamanho ficam no disco.
func TestRemoveWithFilesKeepsHomonymousPersonalData(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("x"), 32768)
	raw := buildTestTorrent(t, "filme.mkv", "", content)
	added, err := mgr.AddTorrentBytes(raw, save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	writeFile(t, filepath.Join(save, "filme.mkv.part", "foto.jpg"), []byte("pessoal"))
	writeFile(t, filepath.Join(save, "filme.mkv"), []byte("outro arquivo com o mesmo nome"))

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(save, "filme.mkv.part", "foto.jpg"))
	mustExist(t, filepath.Join(save, "filme.mkv"))
}

// O parcial de um torrent pode ter o nome final de outro item da fila. Apagar
// o primeiro não leva o arquivo do segundo.
func TestRemoveWithFilesKeepsOtherTorrentFile(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("p"), 32768)
	first, err := mgr.AddTorrentBytes(buildTestTorrent(t, "serie", "", content), save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	other := bytes.Repeat([]byte("q"), 16384)
	if _, err := mgr.AddTorrentBytes(buildTestTorrent(t, "serie.part", "", other), save, true); err != nil {
		t.Fatalf("AddTorrentBytes outro: %v", err)
	}
	writeFile(t, filepath.Join(save, "serie.part"), other)

	res, err := mgr.Remove(first.InfoHash, true)
	if err != nil || res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(save, "serie.part"))
}

// Um link dentro da árvore do torrent não leva a exclusão para outra pasta.
func TestRemoveWithFilesDoesNotFollowLinkInsideTorrent(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	outside := t.TempDir()
	data := bytes.Repeat([]byte("l"), 16384)
	raw := buildMultiFileTorrent(t, "Pasta", []fileSpec{{[]string{"sub", "f.bin"}, data}})
	added := addVerified(t, mgr, raw, save, map[string][]byte{filepath.Join("Pasta", "sub", "f.bin"): data}, 1)
	// Depois do download, a subpasta vira link para outra pasta com um
	// arquivo igual.
	writeFile(t, filepath.Join(outside, "f.bin"), data)
	if err := os.RemoveAll(filepath.Join(save, "Pasta", "sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(save, "Pasta", "sub")); err != nil {
		t.Fatal(err)
	}

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(outside, "f.bin"))
}

// Destino que virou link para outra pasta depois do download: o que é pessoal
// e está fora da lista do torrent continua lá.
func TestRemoveWithFilesLinkedDestinationKeepsPersonalData(t *testing.T) {
	mgr := newRemoveManager(t)
	root := t.TempDir()
	save := filepath.Join(root, "Torrents")
	if err := os.MkdirAll(save, 0o755); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("d"), 16384)
	raw := buildMultiFileTorrent(t, "Docs", []fileSpec{{[]string{"a.bin"}, data}})
	added, err := mgr.AddTorrentBytes(raw, save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	elsewhere := t.TempDir()
	writeFile(t, filepath.Join(elsewhere, "Docs", "contrato.pdf"), []byte("pessoal"))
	if err := os.Remove(save); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, save); err != nil {
		t.Fatal(err)
	}

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(elsewhere, "Docs", "contrato.pdf"))
}

// Falha de I/O no meio: o que foi apagado aparece em deletedFiles e a
// mensagem diz que só parte ficou no disco.
func TestRemoveWithFilesPartialFailureIsReported(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	a := bytes.Repeat([]byte("1"), 16384)
	b := bytes.Repeat([]byte("2"), 16384)
	raw := buildMultiFileTorrent(t, "Par", []fileSpec{{[]string{"a.bin"}, a}, {[]string{"b.bin"}, b}})
	added := addVerified(t, mgr, raw, save, map[string][]byte{
		filepath.Join("Par", "a.bin"): a,
		filepath.Join("Par", "b.bin"): b,
	}, 1)
	restore := manager.SetRemoveFileForTest(func(p string) error {
		if filepath.Base(p) == "b.bin" {
			return &os.PathError{Op: "remove", Path: p, Err: syscall.EIO}
		}
		return os.Remove(p)
	})
	defer restore()

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || !res.DeletedFiles || !strings.Contains(res.FilesError, "parte dos arquivos foi apagada") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeGone(t, filepath.Join(save, "Par", "a.bin"))
	mustExist(t, filepath.Join(save, "Par", "b.bin"))
}

// Arquivo que some entre a consulta e a exclusão não conta como apagado.
func TestRemoveWithFilesVanishedFileIsNotCounted(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("v"), 16384)
	added := addVerified(t, mgr, buildTestTorrent(t, "some.bin", "", content), save, map[string][]byte{"some.bin": content}, 1)
	restore := manager.SetRemoveFileForTest(func(p string) error {
		_ = os.Remove(p)
		return &os.PathError{Op: "remove", Path: p, Err: syscall.ENOENT}
	})
	defer restore()

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Pasta sem permissão de leitura recusa apagar e mantém o torrent na lista.
func TestRemoveWithFilesRefusesUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root a pasta continua legível")
	}
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("u"), 16384)
	added, err := mgr.AddTorrentBytes(buildTestTorrent(t, "fechado.bin", "", content), save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if err := os.Chmod(save, 0o311); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(save, 0o755)

	_, err = mgr.Remove(added.InfoHash, true)
	if !errors.Is(err, manager.ErrFilesUnreachable) {
		t.Fatalf("esperava ErrFilesUnreachable, veio %v", err)
	}
	if _, err := mgr.GetTorrent(added.InfoHash); err != nil {
		t.Fatalf("o torrent devia continuar na lista: %v", err)
	}
}

// Arquivo único sem nome usável é gravado com o infohash; apagar leva ele.
func TestRemoveWithFilesNamelessSingleFile(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("n"), 16384)
	raw := buildTestTorrent(t, ".", "", content)
	mi, err := metainfo.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	ih := mi.HashInfoBytes().HexString()
	added := addVerified(t, mgr, raw, save, map[string][]byte{ih: content}, 1)

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || !res.DeletedFiles {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeGone(t, filepath.Join(save, added.InfoHash))
}

// Destino que virou link para um disco que saiu: recusa como disco
// desconectado e o torrent fica na lista, em vez de parecer pasta apagada.
func TestRemoveWithFilesDanglingLinkDestinationRefuses(t *testing.T) {
	mgr := newRemoveManager(t)
	root := t.TempDir()
	save := filepath.Join(root, "Torrents")
	if err := os.MkdirAll(save, 0o755); err != nil {
		t.Fatal(err)
	}
	added, err := mgr.AddTorrentBytes(buildTestTorrent(t, "link.bin", "", bytes.Repeat([]byte("k"), 16384)), save, true)
	if err != nil {
		t.Fatalf("AddTorrentBytes: %v", err)
	}
	if err := os.Remove(save); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "Volumes", "Externo", "Torrents"), save); err != nil {
		t.Fatal(err)
	}

	_, err = mgr.Remove(added.InfoHash, true)
	if !errors.Is(err, manager.ErrFilesUnreachable) {
		t.Fatalf("esperava ErrFilesUnreachable, veio %v", err)
	}
	if _, err := mgr.GetTorrent(added.InfoHash); err != nil {
		t.Fatalf("o torrent devia continuar na lista: %v", err)
	}
}

// Um item que ainda espera a remoção terminar usa o mesmo caminho: o arquivo
// fica, porque pode ser dele.
func TestRemoveWithFilesKeepsPendingRemovalFile(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("c"), 16384)
	added := addVerified(t, mgr, buildTestTorrent(t, "comum.bin", "", content), save, map[string][]byte{"comum.bin": content}, 1)

	otherRaw := buildTestTorrent(t, "comum.bin", "", bytes.Repeat([]byte("d"), 16384))
	mi, err := metainfo.Load(bytes.NewReader(otherRaw))
	if err != nil {
		t.Fatal(err)
	}
	pending := model.PersistedTorrent{InfoHash: mi.HashInfoBytes().HexString(), Name: "comum.bin", HasTorrentFile: true, SavePath: save}
	if err := manager.AddPendingRemovalForTest(mgr, pending, otherRaw); err != nil {
		t.Fatal(err)
	}

	res, err := mgr.Remove(added.InfoHash, true)
	if err != nil || res.DeletedFiles {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(save, "comum.bin"))
}

// Remoção pendente cujo .torrent no cache não abre: sai da lista e a resposta
// diz que os arquivos ficaram, em vez de dizer que deu certo.
func TestRemoveWithFilesReportsUnreadableCache(t *testing.T) {
	mgr := newRemoveManager(t)
	save := t.TempDir()
	ih := strings.Repeat("ab", 20)
	writeFile(t, filepath.Join(save, "x.bin"), []byte("dado"))
	pending := model.PersistedTorrent{InfoHash: ih, Name: "x.bin", HasTorrentFile: true, SavePath: save}
	if err := manager.AddPendingRemovalForTest(mgr, pending, []byte("isto não é um torrent")); err != nil {
		t.Fatal(err)
	}

	res, err := mgr.Remove(ih, true)
	if err != nil || !res.Deleted || res.DeletedFiles || !strings.Contains(res.FilesError, "ficaram no disco") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustExist(t, filepath.Join(save, "x.bin"))
}
