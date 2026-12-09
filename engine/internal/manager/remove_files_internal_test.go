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

// Árvore que o storage recusa (o nome final de um arquivo é o .part de
// outro): o motor nunca gravou o torrent, então nada sai do disco.
func TestDeleteRefusesTreeRejectedByStorage(t *testing.T) {
	save := t.TempDir()
	info := multiInfo("T", map[string]int64{"a": 4, "a.part": 4})
	writeTestFile(t, filepath.Join(save, "T", "a"), []byte("1234"))
	writeTestFile(t, filepath.Join(save, "T", "a.part"), []byte("abcd"))

	res := deleteTorrentData(torrentFiles{savePath: save, info: info, infoHash: "x"}, nil, quiet)
	if res.removed != 0 || res.firstErr == nil {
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
	target := torrentFiles{savePath: save, info: &metainfo.Info{Name: "um.bin", Length: 10}, infoHash: "a"}
	other := torrentFiles{savePath: otherSave, info: &metainfo.Info{Name: "dois.bin", Length: 10}, infoHash: "b"}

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
		target := torrentFiles{savePath: save, info: multiInfo("Album", map[string]int64{"a.bin": 4}), infoHash: "a"}
		other := torrentFiles{savePath: filepath.Join(save, "Album"), info: &metainfo.Info{Name: ".DS_Store", Length: 1}, infoHash: "b"}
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
		target := torrentFiles{savePath: save, info: multiInfo("Album", map[string]int64{"a.bin": 4}), infoHash: "a"}
		deleteTorrentData(target, nil, quiet)
		if !exists(filepath.Join(save, "Album", ".DS_Store")) {
			t.Fatal("uma pasta chamada .DS_Store saiu")
		}
	})
	t.Run("do Finder", func(t *testing.T) {
		save := t.TempDir()
		writeTestFile(t, filepath.Join(save, "Album", "a.bin"), []byte("aaaa"))
		writeTestFile(t, filepath.Join(save, "Album", ".DS_Store"), []byte("d"))
		target := torrentFiles{savePath: save, info: multiInfo("Album", map[string]int64{"a.bin": 4}), infoHash: "a"}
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
	res := deleteTorrentData(torrentFiles{savePath: save, info: info, infoHash: "a"}, nil, quiet)
	if res.removed != 1 || exists(filepath.Join(save, "a.bin")) {
		t.Fatalf("esperava apagar a.bin direto no destino: %+v", res)
	}
}
