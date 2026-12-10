package manager

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"correnteza/engine/internal/model"
)

func TestEtapa3TrocaDeDestino(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		name := "direto"
		if incomplete {
			name = "incompletos"
		}
		t.Run(name, func(t *testing.T) {
			data, base := t.TempDir(), t.TempDir()
			old, target := filepath.Join(base, "anterior"), filepath.Join(base, "novo")
			opts := Options{DefaultSavePath: base, UseIncompletePath: &incomplete}
			m := testManager(t, data, opts, nil)
			raw, _ := stageTorrent(t)
			item, err := m.AddTorrentBytes(raw, old, true, AddOptions{AwaitSelection: true})
			if err != nil || !item.AwaitingSelection {
				t.Fatalf("inclusão em espera: %+v, %v", item, err)
			}
			downloadPath := item.DownloadPath
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			m = testManager(t, data, opts, nil)
			req := model.UpdateFilesRequest{SavePath: &target}
			item, err = m.ConfigureFiles(item.InfoHash, req)
			if err != nil || !item.AwaitingSelection || item.Error != nil || item.SavePath != target || item.DownloadPath != downloadPath {
				t.Fatalf("troca em espera: %+v, %v", item, err)
			}
			if _, err := os.Stat(old); incomplete && err != nil || !incomplete && !os.IsNotExist(err) {
				t.Fatalf("pasta anterior: %v", err)
			}
			active := activePath(downloadPath, target)
			contents, err := os.ReadDir(active)
			if err != nil || len(contents) != 0 {
				t.Fatalf("armazenamento abriu durante a espera: %v, %v", contents, err)
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			m = testManager(t, data, opts, nil)
			item, err = m.GetTorrent(item.InfoHash)
			if err != nil || !item.AwaitingSelection || item.SavePath != target || item.DownloadPath != downloadPath {
				t.Fatalf("destino restaurado: %+v, %v", item, err)
			}
			item, err = m.UpdateFiles(item.InfoHash, []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}})
			if err != nil || item.AwaitingSelection || item.Error != nil || item.Status != model.StatusPaused {
				t.Fatalf("confirmação: %+v, %v", item, err)
			}
			if _, err := os.Stat(filepath.Join(active, "Album", "vazio")); err != nil {
				t.Fatalf("armazenamento não abriu na pasta esperada: %v", err)
			}
			if _, err := m.ConfigureFiles(item.InfoHash, req); !errors.Is(err, ErrConflict) {
				t.Fatalf("troca depois da escolha: %v", err)
			}
		})
	}
}

func TestEtapa3TrocaDeDestinoRecusada(t *testing.T) {
	data, base := t.TempDir(), t.TempDir()
	m := testManager(t, data, Options{DefaultSavePath: base, UseIncompletePath: new(false)}, nil)
	old := filepath.Join(base, "anterior")
	raw, _ := stageTorrent(t)
	item, err := m.AddTorrentBytes(raw, old, false, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	req := model.UpdateFilesRequest{
		SavePath:   &data,
		Sequential: new(true),
		Files:      []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}},
	}
	if _, err := m.ConfigureFiles(item.InfoHash, req); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("pasta protegida: %v", err)
	}
	badTarget := t.TempDir()
	if err := os.Symlink(data, filepath.Join(badTarget, "Album")); err != nil {
		t.Fatal(err)
	}
	req.SavePath = &badTarget
	if _, err := m.ConfigureFiles(item.InfoHash, req); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("arquivos do torrent passariam pela pasta protegida: %v", err)
	}
	target := filepath.Join(base, "novo")
	req.SavePath = &target
	m.mu.Lock()
	statePath := m.statePath
	m.statePath = filepath.Join(data, "inexistente", "state.json")
	m.mu.Unlock()
	_, err = m.ConfigureFiles(item.InfoHash, req)
	m.mu.Lock()
	m.statePath = statePath
	m.mu.Unlock()
	if err == nil {
		t.Fatal("esperava falha ao gravar a troca")
	}
	got, err := m.GetTorrent(item.InfoHash)
	if err != nil || !got.AwaitingSelection || got.SavePath != old || got.Sequential || got.Files[1].Selected {
		t.Fatalf("troca parcial: %+v, %v", got, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("perdeu a reserva anterior: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("deixou a reserva nova: %v", err)
	}
}

func TestEtapa3TrocaAceitaDestinoIndisponivel(t *testing.T) {
	data, save := t.TempDir(), t.TempDir()
	opts := Options{DefaultSavePath: save, UseIncompletePath: new(false)}
	m := testManager(t, data, opts, nil)
	raw, _ := stageTorrent(t)
	item, err := m.AddTorrentBytes(raw, "", false, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(save, "ausente", "destino")
	item, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{
		SavePath: &target,
		Files:    []model.FileSelectionUpdate{{Index: new(1), Selected: new(true)}},
	})
	if err != nil || item.AwaitingSelection || item.SavePath != target || item.Error == nil ||
		item.Error.Code != model.TorrentErrorMissingFolder || item.Error.Path != target {
		t.Fatalf("destino indisponível: %+v, erro=%+v, %v", item, item.Error, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("destino indisponível foi criado: %v", err)
	}
}

func TestEtapa3TrocaPreservaPastaAlheia(t *testing.T) {
	for _, preexisting := range []bool{false, true} {
		name := "com conteúdo"
		if preexisting {
			name = "preexistente"
		}
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			old := filepath.Join(base, "anterior")
			m := testManager(t, t.TempDir(), Options{DefaultSavePath: base, UseIncompletePath: new(false)}, nil)
			if preexisting {
				if err := os.Mkdir(old, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			raw, _ := stageTorrent(t)
			item, err := m.AddTorrentBytes(raw, old, false, AddOptions{AwaitSelection: true})
			if err != nil {
				t.Fatal(err)
			}
			if !preexisting {
				if err := os.WriteFile(filepath.Join(old, "pessoal.txt"), []byte("pessoal"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			target := t.TempDir()
			if _, err := m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{SavePath: &target}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(old); err != nil {
				t.Fatalf("pasta anterior sumiu: %v", err)
			}
		})
	}
}
