package manager

import (
	"fmt"
	"os"
	"strings"

	"correnteza/engine/internal/model"
)

func directoryIdentity(path string) *model.DiskIdentity {
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return nil
	}
	id, ok := identity(fi)
	if !ok {
		return nil
	}
	return &model.DiskIdentity{Device: id.dev, Inode: id.ino}
}

func (m *Manager) prepareSelectionPathLocked(e *entry, requested string) (string, *model.DiskIdentity, *model.TorrentError, error) {
	custom := strings.TrimSpace(requested) != ""
	if !custom {
		requested = m.defaultSavePath
	}
	path, pathErr, created, err := prepareTorrentSavePath(m.volumesRoot, m.protectedRoots, requested, custom, false)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%w: savePath inválido: %v", ErrBadRequest, err)
	}
	var id *model.DiskIdentity
	if created {
		id = directoryIdentity(path)
	}
	info, hash := e.t.Info(), e.t.InfoHash().HexString()
	if pathErr == nil {
		if err = checkStoragePaths(m.volumesRoot, m.protectedRoots, path, info, hash); err != nil {
			pathErr = retryableOpenError(m.volumesRoot, path, err)
			if pathErr == nil {
				m.releaseSelectionPathLocked(path, id)
				return "", nil, nil, fmt.Errorf("%w: os arquivos deste torrent não podem ser gravados no destino: %v", ErrBadRequest, err)
			}
		}
	}
	pathErr = errorAt(pathErr, path)
	if pathErr == nil && e.downloadPath != "" {
		pathErr = m.storageError(e.downloadPath, checkStoragePaths(m.volumesRoot, m.protectedRoots, e.downloadPath, info, hash))
	}
	return path, id, pathErr, nil
}

// A pasta pode ter virado destino de outro item ou dos Ajustes desde a reserva.
func (m *Manager) releaseSelectionPathLocked(path string, id *model.DiskIdentity) {
	if id == nil {
		return
	}
	old, err := os.Lstat(path)
	if err != nil {
		return
	}
	inUse := func(other string) bool {
		if other == "" {
			return false
		}
		fi, err := os.Stat(other)
		return err == nil && os.SameFile(old, fi)
	}
	if inUse(m.defaultSavePath) || inUse(m.incompletePath) {
		return
	}
	for _, item := range m.entries {
		if inUse(item.savePath) || inUse(item.downloadPath) {
			return
		}
	}
	for _, item := range m.pendingRemovals {
		if inUse(item.SavePath) || inUse(item.DownloadPath) {
			return
		}
	}
	cleanPrivateDirectory(path, id, nil)
}
