package manager

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"correnteza/engine/internal/model"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func TestSequentialAvancaSemSSEEReinicia(t *testing.T) {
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

type orderedWebSeed struct {
	payloads map[string][]byte
	requests chan string
}

func (seed orderedWebSeed) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	if payload, ok := seed.payloads[req.URL.Path]; ok {
		http.ServeContent(w, req, req.URL.Path, time.Time{}, bytes.NewReader(payload))
		// A biblioteca pode pedir um arquivo vazio na fronteira de uma peça.
		if len(payload) == 0 {
			return w.Result(), nil
		}
	} else {
		http.NotFound(w, req)
	}
	select {
	case seed.requests <- req.URL.Path:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	return w.Result(), nil
}

func TestSequentialOrdemDaFolha(t *testing.T) {
	const pieceSize = 16 << 10
	info := metainfo.Info{
		Name: "Album", PieceLength: pieceSize,
		Files: []metainfo.FileInfo{
			{Path: []string{"extra"}, Length: pieceSize},
			{Path: []string{"Disco 1", "10.flac"}, Length: pieceSize},
			{Path: []string{"Disco 1", "2.flac"}, Length: pieceSize},
			{Path: []string{"capa.jpg"}, Length: pieceSize},
			{Path: []string{"vazio"}},
		},
	}
	seed := orderedWebSeed{payloads: make(map[string][]byte), requests: make(chan string, 8)}
	for index, file := range info.Files {
		path := "/Album/" + filepath.ToSlash(filepath.Join(file.Path...))
		if file.Length == 0 {
			seed.payloads[path] = nil
			continue
		}
		payload := bytes.Repeat([]byte{byte(index + 1)}, pieceSize)
		seed.payloads[path] = payload
		hash := sha1.Sum(payload)
		info.Pieces = append(info.Pieces, hash[:]...)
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
	item, err := m.AddTorrentBytes(raw.Bytes(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	tor, _ := m.client.Torrent(mi.HashInfoBytes())
	configure := func(req model.UpdateFilesRequest) {
		t.Helper()
		if _, err := m.ConfigureFiles(item.InfoHash, req); err != nil {
			t.Fatal(err)
		}
	}
	checkFirst := func(piece int) {
		t.Helper()
		waitTorrent(t, m, item.InfoHash, func(model.Torrent) bool {
			return tor.PieceState(piece).Priority == torrent.PiecePriorityNow
		})
	}
	configure(model.UpdateFilesRequest{
		Sequential: new(true),
		Order:      model.FileOrder{0, 3, 4, 2},
		Files:      []model.FileSelectionUpdate{{Index: new(0), Selected: new(false)}},
	})
	if _, err := m.Resume(item.InfoHash); err != nil {
		t.Fatal(err)
	}
	checkFirst(1)

	order := model.FileOrder{0, 3, 4, 2, 1}
	configure(model.UpdateFilesRequest{Order: order})
	checkFirst(3)
	configure(model.UpdateFilesRequest{Order: model.FileOrder{}})
	checkFirst(1)
	configure(model.UpdateFilesRequest{Order: order})
	configure(model.UpdateFilesRequest{Sequential: new(false)})
	configure(model.UpdateFilesRequest{Sequential: new(true)})
	checkFirst(3)
	m.mu.Lock()
	sequenceLength := len(m.entries[item.InfoHash].sequence.files)
	m.mu.Unlock()
	if sequenceLength != 3 {
		t.Fatalf("sequência com %d arquivos, esperados 3 arquivos selecionados com dados", sequenceLength)
	}

	waitTorrent(t, m, item.InfoHash, func(model.Torrent) bool {
		body, err := os.ReadFile(filepath.Join(data, "state.json"))
		if err != nil {
			return false
		}
		var state model.PersistedState
		return json.Unmarshal(body, &state) == nil && len(state.Torrents) == 1 &&
			state.Torrents[0].Sequential && slices.Equal(state.Torrents[0].Order, order)
	})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = testManager(t, data, opts, seed)
	tor, _ = m.client.Torrent(mi.HashInfoBytes())
	tor.AddWebSeeds([]string{"http://fonte.invalid/"})
	waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.IsCompleted })
	var requests []string
	for len(seed.requests) > 0 {
		requests = append(requests, <-seed.requests)
	}
	want := []string{"/Album/capa.jpg", "/Album/Disco 1/2.flac", "/Album/Disco 1/10.flac"}
	if !slices.Equal(requests, want) {
		t.Fatalf("pedidos da fonte: %q, esperados %q", requests, want)
	}
}
