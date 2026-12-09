package manager

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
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

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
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
// outro): o motor nunca gravou o torrent, então nada sai do disco.
func TestDeleteRefusesTreeRejectedByStorage(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("T", map[string]int64{"a": 4, "a.part": 4})
	writeTestFile(t, filepath.Join(save, "T", "a"), []byte("1234"))
	writeTestFile(t, filepath.Join(save, "T", "a.part"), []byte("abcd"))

	res := deleteTorrentData(conferido(save, info, "x"), nil, quiet)
	if res.removed != 0 {
		t.Fatalf("esperava recusa sem apagar: %+v", res)
	}
	if !exists(filepath.Join(save, "T", "a")) || !exists(filepath.Join(save, "T", "a.part")) {
		t.Fatal("arquivos da árvore recusada foram apagados")
	}
}

// Outro item da fila usa, por um link no próprio arquivo, o mesmo dado que
// este torrent acharia como seu: o alvo fica.
func TestDeleteKeepsFileOtherTorrentReachesByLink(t *testing.T) {
	save := t.TempDir()
	data := bytes.Repeat([]byte("z"), 10)
	writeTestFile(t, filepath.Join(save, "um.bin"), data)
	otherSave := t.TempDir()
	if err := os.Symlink(filepath.Join(save, "um.bin"), filepath.Join(otherSave, "dois.bin")); err != nil {
		t.Fatal(err)
	}
	target := conferido(save, &metainfo.Info{Name: "um.bin", Length: 10}, "a")
	other := conferido(otherSave, &metainfo.Info{Name: "dois.bin", Length: 10}, "b")

	res := deleteTorrentData(target, []torrentFiles{other}, quiet)
	if res.removed != 0 || !exists(filepath.Join(save, "um.bin")) {
		t.Fatalf("o arquivo usado pelo outro item saiu: %+v", res)
	}
}

// O .DS_Store que sobra só sai se for arquivo comum e de ninguém da fila.
func TestDeleteDSStoreOnlyWhenUnclaimedRegularFile(t *testing.T) {
	t.Run("de outro item", func(t *testing.T) {
		save := t.TempDir()
		writeTestFile(t, filepath.Join(save, "Album", "a.bin"), []byte("aaaa"))
		writeTestFile(t, filepath.Join(save, "Album", ".DS_Store"), []byte("d"))
		target := conferido(save, multiInfo("Album", map[string]int64{"a.bin": 4}), "a")
		other := conferido(filepath.Join(save, "Album"), &metainfo.Info{Name: ".DS_Store", Length: 1}, "b")
		deleteTorrentData(target, []torrentFiles{other}, quiet)
		if !exists(filepath.Join(save, "Album", ".DS_Store")) {
			t.Fatal("o .DS_Store de outro item saiu")
		}
	})
	t.Run("pasta", func(t *testing.T) {
		save := t.TempDir()
		writeTestFile(t, filepath.Join(save, "Album", "a.bin"), []byte("aaaa"))
		if err := os.MkdirAll(filepath.Join(save, "Album", ".DS_Store"), 0o755); err != nil {
			t.Fatal(err)
		}
		target := conferido(save, multiInfo("Album", map[string]int64{"a.bin": 4}), "a")
		deleteTorrentData(target, nil, quiet)
		if !exists(filepath.Join(save, "Album", ".DS_Store")) {
			t.Fatal("uma pasta chamada .DS_Store saiu")
		}
	})
	t.Run("do Finder", func(t *testing.T) {
		save := t.TempDir()
		writeTestFile(t, filepath.Join(save, "Album", "a.bin"), []byte("aaaa"))
		writeTestFile(t, filepath.Join(save, "Album", ".DS_Store"), []byte("d"))
		target := conferido(save, multiInfo("Album", map[string]int64{"a.bin": 4}), "a")
		deleteTorrentData(target, nil, quiet)
		if exists(filepath.Join(save, "Album")) {
			t.Fatal("a pasta com só o .DS_Store do Finder devia sair")
		}
	})
}

// O nome "-" (metainfo.NoName) não entra no caminho, como no storage.
func TestDeleteNoNameMultiFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "a.bin"), []byte("aaaa"))
	info := multiInfo(metainfo.NoName, map[string]int64{"a.bin": 4})
	res := deleteTorrentData(conferido(save, info, "a"), nil, quiet)
	if res.removed != 1 || exists(filepath.Join(save, "a.bin")) {
		t.Fatalf("esperava apagar a.bin direto no destino: %+v", res)
	}
}

// Sem peça concluída no banco do motor, nada é dele: o arquivo final com o
// tamanho exato e o .part menor ficam.
func TestDeleteKeepsFilesWithoutVerifiedPieces(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("Pasta", map[string]int64{"a.bin": 4, "b.bin": 8})
	writeTestFile(t, filepath.Join(save, "Pasta", "a.bin"), []byte("1234"))
	writeTestFile(t, filepath.Join(save, "Pasta", "b.bin.part"), []byte("12"))
	target := conferido(save, info, "a")
	target.pieceDone = func(int) bool { return false }

	res := deleteTorrentData(target, nil, quiet)
	if res.removed != 0 {
		t.Fatalf("apagou sem peça conferida: %+v", res)
	}
	if !exists(filepath.Join(save, "Pasta", "a.bin")) || !exists(filepath.Join(save, "Pasta", "b.bin.part")) {
		t.Fatal("arquivo sem peça conferida saiu")
	}
}

// Com peça conferida, o .part maior que o arquivo do torrent não é dele.
func TestDeleteKeepsPartLargerThanFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin.part"), []byte("123456"))
	res := deleteTorrentData(conferido(save, &metainfo.Info{Name: "um.bin", Length: 4}, "a"), nil, quiet)
	if res.removed != 0 || !exists(filepath.Join(save, "um.bin.part")) {
		t.Fatalf("o .part maior saiu: %+v", res)
	}
}

// Arquivo vazio do torrent só sai se o storage abriu nesta execução.
func TestDeleteZeroLengthOnlyWhenOpened(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("V", map[string]int64{"vazio": 0})
	writeTestFile(t, filepath.Join(save, "V", "vazio"), nil)
	target := conferido(save, info, "a")
	target.opened = false
	deleteTorrentData(target, nil, quiet)
	if !exists(filepath.Join(save, "V", "vazio")) {
		t.Fatal("arquivo vazio saiu sem o storage ter aberto")
	}
	target.opened = true
	deleteTorrentData(target, nil, quiet)
	if exists(filepath.Join(save, "V", "vazio")) {
		t.Fatal("arquivo vazio do storage aberto devia sair")
	}
}

// No lugar de um arquivo do torrent há uma pasta: ela e o que tem dentro ficam.
func TestDeleteKeepsDirectoryInPlaceOfFile(t *testing.T) {
	save := t.TempDir()
	writeTestFile(t, filepath.Join(save, "um.bin", "pessoal.txt"), []byte("x"))
	res := deleteTorrentData(conferido(save, &metainfo.Info{Name: "um.bin", Length: 4}, "a"), nil, quiet)
	if res.removed != 0 || !exists(filepath.Join(save, "um.bin", "pessoal.txt")) {
		t.Fatalf("a pasta no lugar do arquivo saiu: %+v", res)
	}
}

// Um .DS_Store que é arquivo da própria lista do torrent segue a regra dos
// arquivos e não a da limpeza da pasta.
func TestDeleteDSStoreInTorrentListFollowsFileRule(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("Album", map[string]int64{"a.bin": 4, ".DS_Store": 3})
	writeTestFile(t, filepath.Join(save, "Album", "a.bin"), []byte("aaaa"))
	writeTestFile(t, filepath.Join(save, "Album", ".DS_Store"), []byte("1"))
	deleteTorrentData(conferido(save, info, "a"), nil, quiet)
	if !exists(filepath.Join(save, "Album", ".DS_Store")) {
		t.Fatal("o .DS_Store com tamanho diferente do da lista saiu")
	}
}
