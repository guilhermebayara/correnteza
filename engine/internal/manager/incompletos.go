package manager

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"correnteza/engine/internal/model"
)

// Uma identidade ainda zerada reserva o nome quando o volume está ausente.
// Depois de criada a pasta, sua ausência é erro e depende de resume ou location.
func (m *Manager) createPrivateDirectory(path string) (*model.DiskIdentity, error) {
	root := filepath.Dir(path)
	if _, te, err := prepareTorrentSavePath(m.volumesRoot, m.protectedRoots, root, true, false); err != nil {
		return nil, err
	} else if te != nil {
		return nil, &destinationError{te}
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	id, ok := identity(fi)
	if !fi.IsDir() || !ok {
		return nil, errChangedFile
	}
	return &model.DiskIdentity{Device: id.dev, Inode: id.ino}, nil
}

// Se o processo parou entre mkdir e a gravação da identidade, só reutiliza
// uma pasta existente pelas mesmas conferências de um local indicado no Finder.
// Sem a identidade original, ela fica fora da limpeza de pastas privadas.
func (m *Manager) recoverPrivateDirectory(path string) (*model.DiskIdentity, error) {
	id, err := m.createPrivateDirectory(path)
	if !errors.Is(err, os.ErrExist) {
		return id, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || insideProtected(path, m.protectedRoots) {
		return nil, errChangedFile
	}
	if te := checkSavePath(m.volumesRoot, path); te != nil {
		return nil, &destinationError{te}
	}
	return nil, nil
}
func (m *Manager) prepareReservedDirectory(e *entry) *model.TorrentError {
	if e.privateDirectory == nil || e.privateDirectory.Inode != 0 {
		return nil
	}
	id, err := m.recoverPrivateDirectory(e.downloadPath)
	if err != nil {
		return m.storageError(filepath.Dir(e.downloadPath), err)
	}
	e.privateDirectory = id
	m.scheduleSaveLocked()
	return nil
}

// Só tenta rmdir nas pastas vazias de uma raiz que esta inclusão criou.
// Uma pasta escolhida depois no Finder pertence à pessoa.
func cleanPrivateDirectory(base string, id *model.DiskIdentity, files []dataFile) {
	if id == nil || id.Inode == 0 {
		return
	}
	fi, err := os.Lstat(base)
	if err != nil || !fi.IsDir() {
		return
	}
	current, ok := identity(fi)
	if !ok || current.dev != id.Device || current.ino != id.Inode {
		return
	}
	for _, f := range files {
		if linkBetween(base, f.path) != "" {
			continue
		}
		for dir := filepath.Dir(f.path); isInside(base, dir); dir = filepath.Dir(dir) {
			if err := syscall.Rmdir(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
				break
			}
		}
	}
	_ = syscall.Rmdir(base)
}
