package manager

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
)

// Sexta leitura: o parcial já gravado antes da pausa é movido para fora do
// destino. Retomar abre o storage de novo, e a gravação seguinte não alcança
// o arquivo movido pelo mapeamento antigo.
func TestResumeReopensStorageAfterWrite(t *testing.T) {
	m, err := NewWithOptions(t.TempDir(), Options{DefaultSavePath: t.TempDir(), VolumesRoot: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	save := t.TempDir()
	info := &metainfo.Info{Name: "a.bin", Length: 32768, PieceLength: 16384, Pieces: make([]byte, 40)}
	hash := metainfo.NewHashFromHex("0123456789abcdef0123456789abcdef01234567")
	s := m.storageFor(hash.HexString(), save)
	ti, err := s.OpenTorrent(context.Background(), info, hash)
	if err != nil {
		t.Fatal(err)
	}
	defer ti.Close()
	if _, err := ti.Piece(info.Piece(0)).WriteAt(bytes.Repeat([]byte("a"), 16384), 0); err != nil {
		t.Fatal(err)
	}
	written := ""
	for _, n := range []string{"a.bin.part", "a.bin"} {
		if _, err := os.Stat(filepath.Join(save, n)); err == nil {
			written = filepath.Join(save, n)
			break
		}
	}
	if written == "" {
		t.Fatal("a primeira gravação não criou arquivo")
	}
	outside := filepath.Join(t.TempDir(), "movido.bin")
	if err := os.Rename(written, outside); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(outside)

	if err := s.ensureOpen(); err != nil {
		t.Fatalf("retomar: %v", err)
	}
	if _, err := ti.Piece(info.Piece(1)).WriteAt(bytes.Repeat([]byte("b"), 16384), 0); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(outside)
	if !bytes.Equal(before, after) {
		t.Fatalf("a gravação depois de retomar alcançou o arquivo movido para fora do destino")
	}
}
