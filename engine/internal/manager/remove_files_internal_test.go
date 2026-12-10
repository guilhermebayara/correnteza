package manager

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/anacrolix/torrent/bencode"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
)

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func listed(plan trashPlan, path string) bool {
	return slices.Contains(plan.files, path)
}

func multiInfo(name string, files map[string]int64) *metainfo.Info {
	info := &metainfo.Info{Name: name, PieceLength: 16384}
	for p, n := range files {
		info.Files = append(info.Files, metainfo.FileInfo{Path: []string{p}, Length: n})
	}
	return info
}

var quiet = log.New(io.Discard, "", 0)

// conferido devolve o torrent como o motor o deixa depois de abrir o storage
// e conferir todas as peças.
func conferido(savePath string, info *metainfo.Info, infoHash string) torrentFiles {
	return torrentFiles{
		savePath:  savePath,
		info:      info,
		infoHash:  infoHash,
		opened:    true,
		pieceDone: func(int) bool { return true },
	}
}

// Árvore que o storage recusa (o nome final de um arquivo é o .part de
// outro): o motor nunca gravou o torrent, então nada vai para a Lixeira.
func TestPlanRefusesTreeRejectedByStorage(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("T", map[string]int64{"a": 4, "a.part": 4})
	writeTestFile(t, filepath.Join(save, "T", "a"), []byte("1234"))
	writeTestFile(t, filepath.Join(save, "T", "a.part"), []byte("abcd"))

	plan := planTrash(conferido(save, info, "x"), nil, quiet)
	if len(plan.files) != 0 || len(plan.dirs) != 0 || !plan.refused || plan.userMessage() == "" {
		t.Fatalf("esperava recusa sem listar: %+v", plan)
	}
}

// Outro item da fila usa, por um link no próprio arquivo, o mesmo dado que
// este torrent acharia como seu: o alvo fica fora.
func TestPlanSkipsFileOtherTorrentReachesByLink(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin"), bytes.Repeat([]byte("z"), 10))
	otherSave := t.TempDir()
	if err := os.Symlink(filepath.Join(save, "um.bin"), filepath.Join(otherSave, "dois.bin")); err != nil {
		t.Fatal(err)
	}
	target := conferido(save, &metainfo.Info{Name: "um.bin", Length: 10}, "a")
	other := conferido(otherSave, &metainfo.Info{Name: "dois.bin", Length: 10}, "b")
	if plan := planTrash(target, []torrentFiles{other}, quiet); len(plan.files) != 0 {
		t.Fatalf("o arquivo usado pelo outro item entrou: %+v", plan)
	}
}

// A pasta do torrent entra na limpeza; a que guarda um arquivo que ficou
// (um .DS_Store da própria lista com outro tamanho) não entra.
func TestPlanDirsSkipFoldersHoldingKeptFiles(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "Album", "cd1", "a.bin"), []byte("aaaa"))
	writeTestFile(t, filepath.Join(save, "Album", "capa", ".DS_Store"), []byte("1"))
	info := &metainfo.Info{Name: "Album", PieceLength: 16384, Files: []metainfo.FileInfo{
		{Path: []string{"cd1", "a.bin"}, Length: 4},
		{Path: []string{"capa", ".DS_Store"}, Length: 3},
	}}
	plan := planTrash(conferido(save, info, "a"), nil, quiet)
	if !listed(plan, filepath.Join(save, "Album", "cd1", "a.bin")) || listed(plan, filepath.Join(save, "Album", "capa", ".DS_Store")) {
		t.Fatalf("lista errada: %+v", plan.files)
	}
	want := []string{filepath.Join(save, "Album", "cd1")}
	if !slices.Equal(plan.dirs, want) {
		t.Fatalf("pastas: esperava %v, veio %v", want, plan.dirs)
	}
}

// Um link num pai acima de uma subpasta real: nem o arquivo nem a subpasta
// no alvo do link entram, para a limpeza não sair da árvore.
func TestPlanSkipsDirsBelowAncestorLink(t *testing.T) {
	save := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "sub", "f.bin"), []byte("ffff"))
	if err := os.MkdirAll(filepath.Join(save, "Pasta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(save, "Pasta", "meio")); err != nil {
		t.Fatal(err)
	}
	info := &metainfo.Info{Name: "Pasta", PieceLength: 16384, Files: []metainfo.FileInfo{
		{Path: []string{"meio", "sub", "f.bin"}, Length: 4},
	}}
	plan := planTrash(conferido(save, info, "a"), nil, quiet)
	if len(plan.files) != 0 {
		t.Fatalf("arquivo atrás de link entrou: %+v", plan.files)
	}
	for _, d := range plan.dirs {
		if d != filepath.Join(save, "Pasta") {
			t.Fatalf("pasta atrás de link entrou na limpeza: %v", plan.dirs)
		}
	}
}

// O nome "-" (metainfo.NoName) não entra no caminho, como no storage.
func TestPlanNoNameMultiFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "a.bin"), []byte("aaaa"))
	plan := planTrash(conferido(save, multiInfo(metainfo.NoName, map[string]int64{"a.bin": 4}), "a"), nil, quiet)
	if !slices.Equal(plan.files, []string{filepath.Join(save, "a.bin")}) {
		t.Fatalf("esperava a.bin direto no destino: %+v", plan)
	}
}

// Sem peça concluída no banco do motor, nada é dele: o arquivo final com o
// tamanho exato e o .part menor ficam fora.
func TestPlanSkipsFilesWithoutVerifiedPieces(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("Pasta", map[string]int64{"a.bin": 4, "b.bin": 8})
	writeTestFile(t, filepath.Join(save, "Pasta", "a.bin"), []byte("1234"))
	writeTestFile(t, filepath.Join(save, "Pasta", "b.bin.part"), []byte("12"))
	target := conferido(save, info, "a")
	target.pieceDone = func(int) bool { return false }
	if plan := planTrash(target, nil, quiet); len(plan.files) != 0 || len(plan.dirs) != 0 {
		t.Fatalf("entrou sem peça conferida: %+v", plan)
	}
}

// Com peça conferida, o .part maior que o arquivo do torrent não é dele.
func TestPlanSkipsPartLargerThanFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin.part"), []byte("123456"))
	if plan := planTrash(conferido(save, &metainfo.Info{Name: "um.bin", Length: 4}, "a"), nil, quiet); len(plan.files) != 0 {
		t.Fatalf("o .part maior entrou: %+v", plan)
	}
}

// Sem o storage aberto nesta execução nada entra, mesmo com peças marcadas
// no banco, e a resposta diz que não mexeu em arquivos.
func TestPlanNothingWhenStorageNotOpened(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("V", map[string]int64{"vazio": 0, "a.bin": 4})
	writeTestFile(t, filepath.Join(save, "V", "vazio"), nil)
	writeTestFile(t, filepath.Join(save, "V", "a.bin"), []byte("1234"))
	target := conferido(save, info, "a")
	target.opened = false
	plan := planTrash(target, nil, quiet)
	if len(plan.files) != 0 || len(plan.dirs) != 0 || !strings.Contains(plan.userMessage(), "sem mexer em arquivos") {
		t.Fatalf("listou sem o storage aberto: %+v %q", plan, plan.userMessage())
	}
	target.opened = true
	if plan := planTrash(target, nil, quiet); len(plan.files) != 2 {
		t.Fatalf("com o storage aberto e as peças conferidas, os dois arquivos deviam entrar: %+v", plan)
	}
}

// No lugar de um arquivo do torrent há uma pasta: nada entra.
func TestPlanSkipsDirectoryInPlaceOfFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin", "pessoal.txt"), []byte("x"))
	if plan := planTrash(conferido(save, &metainfo.Info{Name: "um.bin", Length: 4}, "a"), nil, quiet); len(plan.files) != 0 {
		t.Fatalf("a pasta no lugar do arquivo entrou: %+v", plan)
	}
}

// Quinta leitura: a falha de leitura de uma peça só vira aviso quando segura
// o arquivo dela. O parcial que outra peça conferida já autoriza entra sem
// aviso; o final que dependia da peça ilegível fica, com aviso.
func TestPlanPieceReadErrorCountsPerFile(t *testing.T) {
	readFail := errors.New("banco fechado")
	withErr := func(tf torrentFiles) torrentFiles {
		tf.pieceDone = func(i int) bool { return i == 0 }
		tf.pieceErr = func(i int) error {
			if i == 1 {
				return readFail
			}
			return nil
		}
		return tf
	}
	info := &metainfo.Info{Name: "um.bin", Length: 8, PieceLength: 4}

	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin.part"), []byte("1234"))
	plan := planTrash(withErr(conferido(save, info, "a")), nil, quiet)
	if len(plan.files) != 1 || plan.firstErr != nil {
		t.Fatalf("o parcial com peça conferida devia entrar sem aviso: %+v", plan)
	}

	save = t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin"), []byte("12345678"))
	plan = planTrash(withErr(conferido(save, info, "a")), nil, quiet)
	if len(plan.files) != 0 || plan.firstErr == nil || !strings.Contains(plan.firstErr.Error(), "registro de peças") {
		t.Fatalf("o final devia ficar com aviso da leitura: %+v", plan)
	}

	// Sexta leitura: com o tamanho errado o arquivo fica de qualquer jeito, e a
	// falha de leitura não vira aviso.
	save = t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin"), []byte("123"))
	writeTestFile(t, filepath.Join(save, "um.bin.part"), []byte("123456789"))
	plan = planTrash(withErr(conferido(save, info, "a")), nil, quiet)
	if len(plan.files) != 0 || plan.firstErr != nil {
		t.Fatalf("tamanho errado não devia gerar aviso de leitura: %+v", plan)
	}
}

// Quinta leitura: o .torrent guardado de um item só v2 é reconhecido pelo
// hash v2 truncado que a fila usa; um hash de outro item continua recusado.
func TestCachedInfoAcceptsV2Key(t *testing.T) {
	m, err := NewWithOptions(t.TempDir(), Options{DefaultSavePath: t.TempDir(), VolumesRoot: t.TempDir()}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	info := metainfo.Info{Name: "v2.bin", Length: 4, PieceLength: 16384, Pieces: make([]byte, 20)}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	sum := sha256.Sum256(infoBytes)
	key := hex.EncodeToString(sum[:20])
	write := func(k string) {
		f, err := os.Create(m.torrentCachePath(k))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := mi.Write(f); err != nil {
			t.Fatal(err)
		}
	}
	write(key)
	if got, err := m.cachedInfo(key); err != nil || got == nil || got.Name != "v2.bin" {
		t.Fatalf("o cache v2 devia valer: %+v %v", got, err)
	}
	other := strings.Repeat("ab", 20)
	write(other)
	if _, err := m.cachedInfo(other); err == nil {
		t.Fatalf("o cache de outro hash devia ser recusado")
	}
}
