package manager_test

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"correnteza/engine/internal/manager"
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
		DefaultSavePath: t.TempDir(),
		VolumesRoot:     volRoot,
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
	if err != nil || !res.Deleted || res.DeletedFiles {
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
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{DefaultSavePath: t.TempDir()}, logger)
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
	if err != nil || !res.Deleted || res.DeletedFiles || res.FilesError != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}
