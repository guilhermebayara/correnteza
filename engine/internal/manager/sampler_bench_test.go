package manager

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func setupSamplerTick4096Files(tb testing.TB) func() {
	tb.Helper()
	const files = 4096
	const pieceSize = 16 << 10
	const fileSize = 1024
	info := metainfo.Info{
		Name: "benchmark", PieceLength: pieceSize,
		Pieces: make([]byte, files*fileSize/pieceSize*sha1.Size),
	}
	for i := range files {
		info.Files = append(info.Files, metainfo.FileInfo{
			Length: fileSize, Path: []string{fmt.Sprintf("%04d.bin", i)},
		})
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		tb.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	var raw bytes.Buffer
	if err := mi.Write(&raw); err != nil {
		tb.Fatal(err)
	}
	m, err := NewWithOptions(tb.TempDir(), Options{
		DefaultSavePath: tb.TempDir(), TickerInterval: time.Hour,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = m.Close() })
	if _, err := m.AddTorrentBytes(raw.Bytes(), "", false); err != nil {
		tb.Fatal(err)
	}
	m.mu.Lock()
	tb.Cleanup(m.mu.Unlock)
	now := time.Now()
	return func() {
		m.sampleTickLocked(now)
		now = now.Add(time.Second)
	}
}

func TestSamplerTickAvoidsFileProjection(t *testing.T) {
	tick := setupSamplerTick4096Files(t)
	if allocs := testing.AllocsPerRun(40, tick); allocs > 100 {
		t.Fatalf("alocações por tick sem assinantes full: %.0f", allocs)
	}
}

func BenchmarkSamplerTick4096Files(b *testing.B) {
	tick := setupSamplerTick4096Files(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tick()
	}
	b.StopTimer()
}
