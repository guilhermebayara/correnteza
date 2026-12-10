package manager

import (
	"bytes"
	"crypto/sha1"
	"slices"
	"testing"

	"correnteza/engine/internal/model"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func TestEtapa3SequencialAvancaSemSSEEReinicia(t *testing.T) {
	const pieceSize = 16 << 10
	content := bytes.Repeat([]byte("maré"), pieceSize)[:4*pieceSize]
	info := metainfo.Info{
		Name: "Album", PieceLength: pieceSize,
		Files: []metainfo.FileInfo{
			{Path: []string{"z.bin"}, Length: pieceSize},
			{Path: []string{"s", "a.bin"}, Length: 2 * pieceSize},
			{Path: []string{"b.bin"}, Length: pieceSize},
		},
	}
	for part := range slices.Chunk(content, pieceSize) {
		h := sha1.Sum(part)
		info.Pieces = append(info.Pieces, h[:]...)
	}
	encoded, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: encoded}
	var raw bytes.Buffer
	if err := mi.Write(&raw); err != nil {
		t.Fatal(err)
	}
	data, save := t.TempDir(), t.TempDir()
	opts := Options{DefaultSavePath: save, UseIncompletePath: new(false)}
	m := testManager(t, data, opts, nil)
	item, err := m.AddTorrentBytes(raw.Bytes(), "", false, AddOptions{AwaitSelection: true, Sequential: true})
	if err != nil || !item.Sequential || !item.AwaitingSelection {
		t.Fatalf("inclusão: %+v, %v", item, err)
	}
	high := model.FilePriorityHigh
	req := model.UpdateFilesRequest{Files: []model.FileSelectionUpdate{
		{Index: new(0), Selected: new(true), Priority: &high},
		{Index: new(1), Selected: new(true)},
	}}
	if _, err := m.ConfigureFiles(item.InfoHash, req); err != nil {
		t.Fatal(err)
	}
	tor, _ := m.client.Torrent(mi.HashInfoBytes())
	waitPriority := func(index int, prio torrent.PiecePriority) {
		t.Helper()
		waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool {
			return tor.PieceState(index).Priority == prio
		})
	}
	writeAndVerify := func(index int) {
		t.Helper()
		piece := tor.Piece(index)
		if n, err := piece.Storage().WriteAt(content[index*pieceSize:(index+1)*pieceSize], 0); err != nil || n != pieceSize {
			t.Fatalf("gravar peça %d: %d bytes, %v", index, n, err)
		}
		if err := piece.VerifyDataContext(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	waitPriority(1, torrent.PiecePriorityNow)
	waitPriority(2, torrent.PiecePriorityReadahead)
	if tor.Files()[0].Priority() != torrent.PiecePriorityNone || tor.Files()[2].Priority() != torrent.PiecePriorityNone {
		t.Fatal("prioridade fora do primeiro arquivo em ordem")
	}
	writeAndVerify(1)
	waitPriority(2, torrent.PiecePriorityNow)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = testManager(t, data, opts, nil)
	tor, _ = m.client.Torrent(mi.HashInfoBytes())
	got := waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool {
		return tor.PieceState(2).Priority == torrent.PiecePriorityNow
	})
	if !got.Sequential || got.Files[0].Priority != high || !verifiedPiece(tor, 1) {
		t.Fatalf("retomada: %+v", got)
	}
	if _, err := m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{Sequential: new(false)}); err != nil {
		t.Fatal(err)
	}
	if tor.Files()[0].Priority() != torrent.PiecePriorityHigh || tor.PieceState(2).Priority != torrent.PiecePriorityNormal {
		t.Fatal("prioridades normais não voltaram ao desligar")
	}
	if _, err := m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{Sequential: new(true)}); err != nil {
		t.Fatal(err)
	}
	writeAndVerify(2)
	waitPriority(0, torrent.PiecePriorityNow)
	if tor.Files()[1].Priority() != torrent.PiecePriorityNone || tor.Files()[2].Priority() != torrent.PiecePriorityNone {
		t.Fatal("prioridade fora do segundo arquivo em ordem")
	}
	writeAndVerify(0)
	waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool {
		return g.IsCompleted && m.ActiveCompletionWatchers() == 0
	})
}
