package manager

import (
	"errors"
	"testing"

	"correnteza/engine/internal/model"
)

// Baixar tudo (especificação Horizonte, 12/12): o magnet abre a janela de escolha
// ainda buscando informações, e o pedido vale quando os metadados chegarem, também
// depois de reabrir o motor.
func TestBaixarTudoAntesDosMetadados(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(map[bool]string{false: "direto", true: "reaberto"}[reopen], func(t *testing.T) {
			data, save := t.TempDir(), t.TempDir()
			m := NewOfflineForTest(t, data, save)
			_, mi := stageTorrent(t)
			item, err := m.AddMagnet("magnet:?xt=urn:btih:"+mi.HashInfoBytes().HexString(), "", false, AddOptions{AwaitSelection: true})
			if err != nil || item.Status != model.StatusMetadata || !item.AwaitingSelection {
				t.Fatalf("magnet: %+v %v", item, err)
			}
			item, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{SelectAll: true})
			if err != nil || item.AwaitingSelection || item.Status != model.StatusMetadata {
				t.Fatalf("baixar tudo sem metadados: %+v %v", item, err)
			}
			if _, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{SelectAll: true}); !errors.Is(err, ErrConflict) {
				t.Fatalf("segundo pedido depois da escolha: %v", err)
			}
			if reopen {
				if err = m.Close(); err != nil {
					t.Fatal(err)
				}
				m = NewOfflineForTest(t, data, save)
			}
			tor, _ := m.client.Torrent(mi.HashInfoBytes())
			if err = tor.SetInfoBytes(mi.InfoBytes); err != nil {
				t.Fatal(err)
			}
			item = waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.HasMetadata })
			if item.AwaitingSelection || !item.Files[0].Selected || !item.Files[1].Selected || item.Status == model.StatusAwaitingSelection {
				t.Fatalf("depois dos metadados: %+v", item)
			}
		})
	}
}

func TestBaixarTudoComListaConhecida(t *testing.T) {
	data, save := t.TempDir(), t.TempDir()
	m := NewOfflineForTest(t, data, save)
	raw, _ := stageTorrent(t)
	item, err := m.AddTorrentBytes(raw, "", false, AddOptions{AwaitSelection: true})
	if err != nil {
		t.Fatal(err)
	}
	item = waitTorrent(t, m, item.InfoHash, func(g model.Torrent) bool { return g.Status == model.StatusAwaitingSelection })
	item, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{SelectAll: true})
	if err != nil || item.AwaitingSelection || !item.Files[0].Selected || !item.Files[1].Selected {
		t.Fatalf("baixar tudo com a lista: %+v %v", item, err)
	}
}

func TestBaixarTudoForaDaEsperaRecusa(t *testing.T) {
	data, save := t.TempDir(), t.TempDir()
	m := NewOfflineForTest(t, data, save)
	raw, _ := stageTorrent(t)
	item, err := m.AddTorrentBytes(raw, "", false, AddOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.ConfigureFiles(item.InfoHash, model.UpdateFilesRequest{SelectAll: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("fora da espera: %v", err)
	}
}
