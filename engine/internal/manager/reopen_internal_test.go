package manager

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"correnteza/engine/internal/model"
)

func TestResumeReopensStorageAfterWrite(t *testing.T) {
	save := t.TempDir()
	m, err := NewWithOptions(t.TempDir(), Options{UseIncompletePath: new(false), DefaultSavePath: save, VolumesRoot: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	const pieceLen = 16384
	info := metainfo.Info{Name: "a.bin", Length: 2 * pieceLen, PieceLength: pieceLen, Pieces: make([]byte, 40)}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	if err := mi.Write(&raw); err != nil {
		t.Fatal(err)
	}
	added, err := m.AddTorrentBytes(raw.Bytes(), save, false)
	if err != nil || added.Status != model.StatusDownloading {
		t.Fatalf("inclusão: status=%s erro=%v", added.Status, err)
	}
	tor, ok := m.client.Torrent(mi.HashInfoBytes())
	if !ok {
		t.Fatal("torrent ausente no cliente")
	}

	first := bytes.Repeat([]byte("a"), pieceLen)
	if _, err := tor.Piece(0).Storage().WriteAt(first, 0); err != nil {
		t.Fatal(err)
	}
	paused, err := m.Pause(added.InfoHash)
	if err != nil || paused.Status != model.StatusPaused {
		t.Fatalf("pausa: status=%s erro=%v", paused.Status, err)
	}
	partial := filepath.Join(save, "a.bin.part")
	outside := filepath.Join(t.TempDir(), "movido.bin")
	if err := os.Rename(partial, outside); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(outside)
	if err != nil || !bytes.HasPrefix(before, first) {
		t.Fatalf("primeira peça ausente no arquivo movido: %v", err)
	}

	resumed, err := m.Resume(added.InfoHash)
	if err != nil || resumed.Status != model.StatusDownloading {
		t.Fatalf("retomada: status=%s erro=%v", resumed.Status, err)
	}
	second := bytes.Repeat([]byte("b"), pieceLen)
	if _, err := tor.Piece(1).Storage().WriteAt(second, 0); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(outside)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("o arquivo movido devia conservar seu conteúdo: %v", err)
	}
	current, err := os.ReadFile(partial)
	if err != nil || len(current) != 2*pieceLen || !bytes.Equal(current[pieceLen:], second) {
		t.Fatalf("a segunda peça devia estar no parcial do destino: %v", err)
	}
}
