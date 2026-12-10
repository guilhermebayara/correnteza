package manager

import (
	"context"
	"fmt"
	"strings"
	"time"

	"correnteza/engine/internal/model"
	"github.com/anacrolix/torrent"
)

func activePath(downloadPath, savePath string) string {
	if downloadPath != "" {
		return downloadPath
	}
	return savePath
}
func (e *entry) activePath() string { return activePath(e.downloadPath, e.savePath) }

func (e *entry) errorPath() string {
	if e.err == nil {
		return ""
	}
	if e.err.Path != "" {
		return e.err.Path
	}
	return e.activePath()
}

func errorAt(te *model.TorrentError, path string) *model.TorrentError {
	if te == nil || te.Path != "" {
		return te
	}
	at := *te
	at.Path = path
	return &at
}

func canLocate(te *model.TorrentError) bool {
	return te != nil && (te.Code == model.TorrentErrorMissingFolder || te.Code == model.TorrentErrorVolumeOffline)
}

func (m *Manager) storageError(path string, err error) *model.TorrentError {
	if err == nil {
		return nil
	}
	if te := retryableOpenError(m.volumesRoot, path, err); te != nil {
		return errorAt(te, path)
	}
	return &model.TorrentError{Code: model.TorrentErrorOther, Message: "Não foi possível usar os arquivos deste torrent: " + err.Error(), Path: path}
}

func (m *Manager) checkWaitingPath(e *entry) *model.TorrentError {
	return m.storageError(e.activePath(), e.storageRef.precheck(e.t.Info(), e.t.InfoHash()))
}

// A biblioteca só aceita OpenStorage uma vez. Uma recusa do armazenamento
// interno mantém o invólucro aberto para a próxima tentativa de resume.
func (m *Manager) openDeferredLocked(e *entry) *model.TorrentError {
	if err := e.t.OpenStorage(m.ctx, e.storageRef); err != nil {
		return m.storageError(e.activePath(), err)
	}
	e.deferredStorage = false
	return m.storageError(e.activePath(), e.storageRef.openErr())
}

// Drop aguarda a saída de quem ainda lê ou grava peças antes de fechar o storage.
// O novo torrent mantém os metadados e só abre o disco quando o chamador autoriza.
func (m *Manager) rebindLocked(e *entry, path string, verifyExisting bool) error {
	var spec *torrent.TorrentSpec
	var err error
	if e.t.Info() == nil {
		spec, err = torrent.TorrentSpecFromMagnetUri(e.magnetURI)
	} else {
		mi := e.t.Metainfo()
		// As camadas BEP 52 só acompanham metadados v2 na reabertura.
		if !e.t.Info().HasV2() {
			mi.PieceLayers = nil
		}
		spec, err = torrent.TorrentSpecFromMetaInfoErr(&mi)
	}
	if err != nil {
		return err
	}
	if e.cancelWatch != nil {
		e.cancelWatch()
		e.cancelWatch = nil
	}
	if e.cancelWait != nil {
		e.cancelWait()
	}
	peers := e.t.KnownSwarm()
	e.t.Drop()
	closeErr := e.storageRef.closeError.Load()
	received, sent := entryTransferTotals(e, e.t.Stats())
	stor := m.storageFor(e.infoHash, path, e.savePath)
	spec.Storage = stor
	spec.DeferStorageOpen = true
	spec.IgnoreUnverifiedPieceCompletion = verifyExisting
	spec.DisallowDataDownload = true
	spec.DisallowDataUpload = true
	t, _, err := m.client.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	t.AddPeers(peers)
	e.t, e.storageRef = t, stor
	e.baseReceivedBytes, e.baseSentBytes = received, sent
	e.lastWrittenBytes, e.lastReadBytes = 0, 0
	e.lastSampleAt = time.Now()
	e.deferredStorage = true
	e.selectedProgress = nil
	e.sequence = nil
	m.bindWriteErrors(t, stor)
	if t.Info() == nil {
		ctx, cancel := context.WithCancel(m.ctx)
		e.cancelWait = cancel
		e.metadataReady = false
		m.wg.Add(1)
		go m.waitForMetadata(ctx, e.infoHash, t)
	}
	if closeErr != nil {
		return *closeErr
	}
	return nil
}

func (m *Manager) Location(infoHash, path string) (model.Torrent, error) {
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.entries[strings.ToLower(strings.TrimSpace(infoHash))]
	if e == nil {
		return model.Torrent{}, ErrNotFound
	}
	if e.moving || e.verifying || !canLocate(e.err) {
		return model.Torrent{}, ErrConflict
	}
	cleaned, err := validateAndEnsureDir(path, m.volumesRoot, m.protectedRoots)
	if err == nil {
		err = checkStoragePaths(m.volumesRoot, m.protectedRoots, cleaned, e.t.Info(), e.infoHash)
	}
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	replaceFinal := e.errorPath() == e.savePath
	retryFinalMove := e.move != nil && replaceFinal
	if retryFinalMove {
		// Se parte da mudança já foi publicada, a nova pasta tem de
		// conservar esses arquivos ou a origem precisa continuar inteira.
		job := moveJob{source: e.downloadPath, target: cleaned}
		if err := job.prepareSource(m, e); err != nil {
			return model.Torrent{}, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		if err := job.prepareTarget(m, e); err != nil {
			return model.Torrent{}, fmt.Errorf("%w: %v", ErrConflict, err)
		}
	}
	oldFinal, oldDownload := e.savePath, e.downloadPath
	oldPrivate, oldWaiting := e.privateDirectory, e.waitingDirectory
	oldErr := e.err
	oldPaused, oldVerify := e.paused, e.verifyLocation
	if !retryFinalMove {
		e.paused = false
		e.verifyLocation = e.move == nil
	}
	if replaceFinal {
		e.savePath = cleaned
		if cleaned != oldFinal {
			e.waitingDirectory = nil
		}
	} else {
		e.downloadPath = cleaned
		e.privateDirectory = nil
	}
	e.err = nil
	if err = m.saveStateLocked(); err != nil {
		e.savePath, e.downloadPath = oldFinal, oldDownload
		e.paused, e.verifyLocation = oldPaused, oldVerify
		e.privateDirectory = oldPrivate
		e.waitingDirectory = oldWaiting
		e.err = oldErr
		return model.Torrent{}, err
	}
	if e.move != nil {
		m.startMoveLocked(e)
	} else if err = m.rebindLocked(e, e.activePath(), false); err != nil {
		e.err = m.storageError(e.activePath(), err)
	} else if e.metadataReady && !e.awaitingSelection {
		e.err = m.openDeferredLocked(e)
		if e.err == nil {
			e.syncSelectedProgress(e.t.Files())
			return m.beginVerifyLocked(e)
		}
	}
	m.scheduleSaveLocked()
	m.emitSnapshotIfSubscribedLocked()
	return buildTorrentModel(e), nil
}
