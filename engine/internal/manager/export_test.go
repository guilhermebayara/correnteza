package manager

import (
	"os"

	"correnteza/engine/internal/model"
)

// SetRemoveFileForTest troca a função que apaga cada arquivo e devolve a
// função que desfaz a troca.
func SetRemoveFileForTest(fn func(string) error) (restore func()) {
	prev := removeFile
	removeFile = fn
	return func() { removeFile = prev }
}

// AddPendingRemovalForTest põe um item na fila de remoção pendente, como fica
// quando a gravação do state.json falha no meio de uma remoção, e grava o
// .torrent dele no cache com os bytes dados (nil não grava nada).
func AddPendingRemovalForTest(m *Manager, pt model.PersistedTorrent, cache []byte) error {
	if cache != nil {
		if err := os.WriteFile(m.torrentCachePath(pt.InfoHash), cache, 0o600); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.pendingRemovals[pt.InfoHash] = pt
	m.mu.Unlock()
	return nil
}
