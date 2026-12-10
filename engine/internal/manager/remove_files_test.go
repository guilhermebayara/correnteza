package manager_test

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		VolumesRoot:       volRoot,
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
	if err != nil || !res.Deleted || trashed(res) {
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
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir()}, logger)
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
	if err != nil || !res.Deleted || trashed(res) || res.FilesError != "" {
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
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir()}, log.New(io.Discard, "", 0))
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

func trashed(res model.DeleteTorrentResponse) bool { return len(res.TrashFiles) > 0 }

func listedIn(res model.DeleteTorrentResponse, path string) bool {
	return slices.Contains(res.TrashFiles, path) || slices.Contains(res.TrashDirs, path)
}

// mustStay: o caminho continua no disco e não vai para a Lixeira.
func mustStay(t *testing.T, res model.DeleteTorrentResponse, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("%s devia continuar no disco: %v", path, err)
	}
	if listedIn(res, path) {
		t.Fatalf("%s não devia ir para a Lixeira: %+v", path, res)
	}
}

// mustBeListed: o caminho vai para a Lixeira (arquivo) ou para a limpeza (pasta).
func mustBeListed(t *testing.T, res model.DeleteTorrentResponse, path string) {
	t.Helper()
	if !listedIn(res, path) {
		t.Fatalf("%s devia ir para a Lixeira: %+v", path, res)
	}
	// O motor só lista: quem move é o app.
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("%s listado devia continuar no disco até o app mover: %v", path, err)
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
	if err != nil || !trashed(res) || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeListed(t, res, filepath.Join(save, "Album", "cd1", "a.flac"))
	mustBeListed(t, res, filepath.Join(save, "Album", "capa", "b.jpg"))
	mustBeListed(t, res, filepath.Join(save, "Album", "cd1"))
	mustBeListed(t, res, filepath.Join(save, "Album", "capa"))
	mustStay(t, res, filepath.Join(save, "Album", "minhas notas.txt"))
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
	if err != nil || !trashed(res) || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeListed(t, res, filepath.Join(save, "Lote", "a.bin.part"))
	mustStay(t, res, filepath.Join(save, "Lote", "b.bin.part"))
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
	if err != nil || trashed(res) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(save, "igual.bin"))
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
	if err != nil || trashed(res) || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(save, "filme.mkv.part", "foto.jpg"))
	mustStay(t, res, filepath.Join(save, "filme.mkv"))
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
	if err != nil || trashed(res) || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(save, "serie.part"))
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
	if err != nil || trashed(res) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(outside, "f.bin"))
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
	if err != nil || trashed(res) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(elsewhere, "Docs", "contrato.pdf"))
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
	if err != nil || !trashed(res) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustBeListed(t, res, filepath.Join(save, added.InfoHash))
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
	if err != nil || trashed(res) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(save, "comum.bin"))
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
	if err != nil || !res.Deleted || trashed(res) || !strings.Contains(res.FilesError, "sem mexer em arquivos") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	mustStay(t, res, filepath.Join(save, "x.bin"))
}

// Destino acessível com os arquivos num volume que saiu (destino acima da
// raiz dos volumes): recusa com o mesmo 409 e o torrent fica na fila.
func TestRemoveWithFilesRefusesWhenFileVolumeOffline(t *testing.T) {
	volRoot := filepath.Join(t.TempDir(), "Vols")
	content := bytes.Repeat([]byte("v"), 16384)
	if err := os.MkdirAll(filepath.Join(volRoot, "ExtDisk"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir(), VolumesRoot: volRoot}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	parent := filepath.Dir(volRoot)
	raw := buildMultiFileTorrent(t, "Vols", []fileSpec{{[]string{"ExtDisk", "a.bin"}, content}})
	added := addVerified(t, mgr, raw, parent, map[string][]byte{filepath.Join("Vols", "ExtDisk", "a.bin"): content}, 1)
	if err := os.RemoveAll(filepath.Join(volRoot, "ExtDisk")); err != nil {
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

// Remoção pendente cujo .torrent guardado sumiu ou é de outro torrent: os
// arquivos dela não ficam desprotegidos, e nada vai para a Lixeira.
func TestRemoveWithFilesPendingWithoutTrustedCache(t *testing.T) {
	for name, cache := range map[string]func(t *testing.T) []byte{
		"sumiu": func(t *testing.T) []byte { return nil },
		"outro": func(t *testing.T) []byte {
			return buildTestTorrent(t, "outro.bin", "", bytes.Repeat([]byte("o"), 16384))
		},
	} {
		t.Run(name, func(t *testing.T) {
			mgr := newRemoveManager(t)
			save := t.TempDir()
			content := bytes.Repeat([]byte("c"), 16384)
			added := addVerified(t, mgr, buildTestTorrent(t, "comum.bin", "", content), save, map[string][]byte{"comum.bin": content}, 1)
			ih := strings.Repeat("cd", 20)
			pending := model.PersistedTorrent{InfoHash: ih, Name: "comum.bin", HasTorrentFile: true, SavePath: save}
			if err := manager.AddPendingRemovalForTest(mgr, pending, cache(t)); err != nil {
				t.Fatal(err)
			}
			res, err := mgr.Remove(added.InfoHash, true)
			if err != nil || trashed(res) || !strings.Contains(res.FilesError, "sem mexer em arquivos") {
				t.Fatalf("res=%+v err=%v", res, err)
			}
		})
	}
}

// Quinta leitura: só o .part está num disco que saiu (o parcial é link para
// ele). O DELETE com arquivos recusa com 409 e a fila continua intacta.
func TestRemoveWithFilesRefusesWhenPartVolumeOffline(t *testing.T) {
	volRoot := filepath.Join(t.TempDir(), "Vols")
	if err := os.MkdirAll(filepath.Join(volRoot, "ExtDisk"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir(), VolumesRoot: volRoot}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	save := t.TempDir()
	content := bytes.Repeat([]byte("p"), 16384)
	added := addVerified(t, mgr, buildTestTorrent(t, "parcial.bin", "", content), save, map[string][]byte{"parcial.bin": content}, 1)
	for _, n := range []string{"parcial.bin", "parcial.bin.part"} {
		_ = os.Rename(filepath.Join(save, n), filepath.Join(save, n+".antes"))
	}
	if err := os.Symlink(filepath.Join(volRoot, "ExtDisk", "parcial.bin.part"), filepath.Join(save, "parcial.bin.part")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(volRoot, "ExtDisk")); err != nil {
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

// Sexta leitura: sem permissão para atravessar uma subpasta, o motor não
// consegue conferir o disco dos arquivos dela. O DELETE com arquivos recusa
// com 409 e a fila continua, para repetir quando o acesso voltar.
func TestRemoveWithFilesRefusesWhenLookupIsInconclusive(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root a permissão não bloqueia a consulta")
	}
	mgr := newRemoveManager(t)
	save := t.TempDir()
	content := bytes.Repeat([]byte("s"), 16384)
	raw := buildMultiFileTorrent(t, "Album", []fileSpec{{[]string{"sub", "a.bin"}, content}})
	added := addVerified(t, mgr, raw, save, map[string][]byte{filepath.Join("Album", "sub", "a.bin"): content}, 1)
	sub := filepath.Join(save, "Album", "sub")
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })

	_, err := mgr.Remove(added.InfoHash, true)
	if !errors.Is(err, manager.ErrFilesUnreachable) {
		t.Fatalf("esperava ErrFilesUnreachable, veio %v", err)
	}
	if _, err := mgr.GetTorrent(added.InfoHash); err != nil {
		t.Fatalf("o torrent devia continuar na lista: %v", err)
	}
}
