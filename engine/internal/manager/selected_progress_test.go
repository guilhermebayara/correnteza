package manager

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"correnteza/engine/internal/model"
)

func TestSelectedProgressMatchesFileSum(t *testing.T) {
	const pieceSize = 16 << 10
	rng := rand.New(rand.NewPCG(11, 329))
	info := metainfo.Info{Name: "sel", PieceLength: pieceSize}
	var payload []byte
	for i := range 96 {
		length := rng.IntN(pieceSize * 3)
		switch i % 5 {
		case 0:
			length = 0
		case 1, 2:
			length = 270 + i
		}
		info.Files = append(info.Files, metainfo.FileInfo{
			Length: int64(length), Path: []string{fmt.Sprintf("%03d.bin", i)},
		})
		payload = append(payload, bytes.Repeat([]byte{byte(i)}, length)...)
	}
	for start := 0; start < len(payload); start += pieceSize {
		hash := sha1.Sum(payload[start:min(start+pieceSize, len(payload))])
		info.Pieces = append(info.Pieces, hash[:]...)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	if err := mi.Write(&raw); err != nil {
		t.Fatal(err)
	}
	m, err := NewWithOptions(t.TempDir(), Options{DefaultSavePath: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	added, err := m.AddTorrentBytes(raw.Bytes(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	e := m.entries[added.InfoHash]
	m.mu.Unlock()

	compare := func(location string) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		view := buildTorrentModel(e)
		var expected int64
		for i, f := range e.t.Files() {
			completed := min(max(f.BytesCompleted(), 0), f.Length())
			if view.Files[i].CompletedBytes != completed {
				t.Fatalf("%s. Progresso do arquivo %d = %d, esperado %d", location, i, view.Files[i].CompletedBytes, completed)
			}
			if isFileSelected(e.selectedFiles, i) {
				expected += completed
			}
		}
		if got := selectedBytesCompleted(e); got != expected || view.DownloadedBytes != expected {
			t.Fatalf("%s. Progresso incremental %d, snapshot %d, soma completa %d", location, got, view.DownloadedBytes, expected)
		}
	}
	selectFiles := func(all bool) {
		t.Helper()
		var updates []model.FileSelectionUpdate
		for i := range info.Files {
			selected := all || rng.IntN(2) == 0
			updates = append(updates, model.FileSelectionUpdate{Index: model.FileIndex(i), Selected: &selected})
		}
		if _, err := m.UpdateFiles(added.InfoHash, updates); err != nil {
			t.Fatal(err)
		}
		compare("seleção alterada")
	}

	selectFiles(false)
	order := rng.Perm(e.t.NumPieces())
	for step, index := range order {
		start := index * pieceSize
		piece := e.t.Piece(index)
		block := payload[start:min(start+pieceSize, len(payload))]
		if _, err := piece.Storage().WriteAt(block, 0); err != nil {
			t.Fatal(err)
		}
		if err := piece.VerifyData(); err != nil || !piece.State().Complete {
			t.Fatalf("peça %d não concluiu. Erro %v", index, err)
		}
		compare(fmt.Sprintf("peça %d concluída", index))
		if step == len(order)/3 || step == len(order)*2/3 {
			selectFiles(true)
			selectFiles(false)
		}
		if step%7 == 0 {
			selected, priority := rng.IntN(2) == 0, model.FilePriorityHigh
			if _, err := m.UpdateFiles(added.InfoHash, []model.FileSelectionUpdate{
				{Index: model.FileIndex(rng.IntN(len(info.Files))), Selected: &selected, Priority: &priority},
			}); err != nil {
				t.Fatal(err)
			}
			compare("arquivo alternado durante o download")
		}
	}

	// A perda de uma peça compartilhada também precisa diminuir a soma.
	lost := e.t.Piece(order[0])
	if err := lost.Storage().MarkNotComplete(); err != nil {
		t.Fatal(err)
	}
	lost.UpdateCompletion()
	compare("peça invalidada pelo storage")

	if _, err := m.Verify(added.InfoHash); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	done := e.verifyDone
	m.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("verificação não terminou")
	}
	compare("verificação concluída")
}
