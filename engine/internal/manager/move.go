package manager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"correnteza/engine/internal/model"
	"github.com/anacrolix/torrent/metainfo"
)

func (e *entry) selectedVerified() bool {
	if e.selectedFileCount == 0 || !e.metadataReady {
		return false
	}
	last := -1
	for i, f := range e.t.Files() {
		if !isFileSelected(e.selectedFiles, i) {
			continue
		}
		for j := max(last+1, f.BeginPieceIndex()); f.Length() > 0 && j < f.EndPieceIndex(); j++ {
			state := e.t.PieceState(j)
			if !state.Complete || state.Checking || state.Marking {
				return false
			}
			last = j
		}
	}
	return true
}

func (m *Manager) startMoveLocked(e *entry) {
	if m.ctx.Err() != nil || e.moving {
		return
	}
	e.moving = true
	e.downloadSpeed, e.uploadSpeed = 0, 0
	e.t.DisallowDataDownload()
	e.t.DisallowDataUpload()
	if e.cancelWatch != nil {
		e.cancelWatch()
		e.cancelWatch = nil
	}
	applyFilePriorities(e)
	m.wg.Add(1)
	go m.runMove(e)
}

type moveIO struct {
	device func(string) (uint64, error)
	copy   func(io.Writer, io.Reader) (int64, error)
}

func directoryDevice(path string) (uint64, error) {
	dir, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return uint64(dir.Sys().(*syscall.Stat_t).Dev), nil
}

type moveJob struct {
	source, target       string
	sourceDir, targetDir os.FileInfo
	files                []dataFile
	dest                 []dataFile
	plan                 model.MovePlan
	taken                claims
}

func regularID(fi os.FileInfo) (model.DiskIdentity, error) {
	if fi == nil || !fi.Mode().IsRegular() {
		return model.DiskIdentity{}, errChangedFile
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 {
		return model.DiskIdentity{}, errSharedInode
	}
	return model.DiskIdentity{Device: uint64(st.Dev), Inode: uint64(st.Ino)}, nil
}

func (j *moveJob) paths(f model.MoveFile) (string, string) {
	src, dst := j.files[f.Index].path, j.dest[f.Index].path
	if f.Part {
		return src + ".part", dst + ".part"
	}
	return src, dst
}

func (j *moveJob) prepareSource(m *Manager, e *entry) error {
	info := e.t.Info()
	if info == nil {
		return ErrNoMetadata
	}
	if err := checkStoragePaths(m.volumesRoot, m.protectedRoots, j.source, info, e.infoHash); err != nil {
		return err
	}
	var err error
	j.files, err = (torrentFiles{savePath: j.source, info: info, infoHash: e.infoHash}).files()
	if err != nil {
		return err
	}
	j.sourceDir, err = os.Stat(j.source)
	if err != nil {
		return err
	}
	if e.move != nil {
		j.plan.Files = append([]model.MoveFile(nil), e.move.Files...)
	} else {
		if !e.moveSourceOpened {
			return errors.New("a pasta de incompletos ainda não foi conferida")
		}
		for i, file := range j.files {
			for _, part := range []bool{false, true} {
				f := model.MoveFile{Index: i, Part: part}
				src := file.path
				if part {
					src += ".part"
				}
				fi, err := os.Lstat(src)
				if errors.Is(err, os.ErrNotExist) {
					if !part && isFileSelected(e.selectedFiles, i) {
						return fmt.Errorf("o arquivo concluído %q sumiu", src)
					}
					continue
				}
				if err != nil {
					return err
				}
				id, err := regularID(fi)
				if err != nil {
					return err
				}
				if fi.Size() > file.length || !part && fi.Size() != file.length {
					return errChangedFile
				}
				// Um parcial pode conter o fim de uma peça compartilhada com a seleção.
				done := 0
				for k := file.begin; k < file.end; k++ {
					c, err := m.pieceCompletion.Get(metainfo.PieceKey{InfoHash: e.t.InfoHash(), Index: k})
					if err != nil {
						return err
					}
					if c.Complete && c.Ok {
						done++
					}
				}
				if file.length > 0 && (part && done == 0 || !part && done != file.end-file.begin) {
					if !part && isFileSelected(e.selectedFiles, i) {
						return fmt.Errorf("faltam peças conferidas em %q", src)
					}
					continue
				}
				f.Source, f.Size = id, fi.Size()
				j.plan.Files = append(j.plan.Files, f)
			}
		}
	}
	return nil
}

func (j *moveJob) prepareTarget(m *Manager, e *entry) error {
	info := e.t.Info()
	if err := checkStoragePaths(m.volumesRoot, m.protectedRoots, j.target, info, e.infoHash); err != nil {
		return err
	}
	var err error
	j.dest, err = (torrentFiles{savePath: j.target, info: info, infoHash: e.infoHash}).files()
	if err != nil {
		return err
	}
	others, err := m.otherTorrentFilesLocked(e.infoHash)
	if err != nil {
		return err
	}
	j.taken = collectClaims(others)
	j.targetDir, err = os.Stat(j.target)
	if err != nil {
		return err
	}
	if os.SameFile(j.sourceDir, j.targetDir) {
		return errors.New("as pastas de origem e destino coincidem")
	}
	return j.validate()
}

// A origem e o destino vêm dos metadados, inclusive na recuperação. O diário
// guarda só índices e identidades. Um homônimo nunca vale como prova de cópia.
func (j *moveJob) checkRoots() error {
	for _, root := range []struct {
		path     string
		original os.FileInfo
	}{{j.source, j.sourceDir}, {j.target, j.targetDir}} {
		fi, err := os.Stat(root.path)
		if err != nil {
			return err
		}
		if !os.SameFile(fi, root.original) {
			return errChangedFile
		}
	}
	return nil
}

func (j *moveJob) validate() error {
	if err := j.checkRoots(); err != nil {
		return err
	}
	known := make(map[string]model.MoveFile, len(j.plan.Files))
	for _, f := range j.plan.Files {
		if f.Index < 0 || f.Index >= len(j.files) || f.Size < 0 || f.Size > j.files[f.Index].length {
			return errChangedFile
		}
		if f.Copy != nil && (!strings.HasPrefix(f.TempName, ".mare-mover-") || filepath.Base(f.TempName) != f.TempName) {
			return errChangedFile
		}
		_, dst := j.paths(f)
		known[dst] = f
	}
	for i := range j.files {
		for _, part := range []bool{false, true} {
			src, dst := j.paths(model.MoveFile{Index: i, Part: part})
			if linkBetween(j.source, src) != "" || linkBetween(j.target, dst) != "" {
				return errOutsideDestination
			}
			if j.taken.paths[pathKey(dst)] || j.taken.paths[pathKey(src)] {
				return fmt.Errorf("outro torrent usa o caminho de %q", dst)
			}
			f, inPlan := known[dst]
			fi, err := os.Lstat(dst)
			if err == nil {
				id, idErr := regularID(fi)
				if idErr != nil || !inPlan || fi.Size() != f.Size || (id != f.Source && (f.Copy == nil || id != *f.Copy)) {
					return moveConflict(dst)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if !inPlan {
				continue
			}
			source, err := os.Lstat(src)
			if errors.Is(err, os.ErrNotExist) && fi != nil {
				continue
			}
			if err != nil {
				return err
			}
			id, err := regularID(source)
			if err != nil || id != f.Source || source.Size() != f.Size || j.taken.has(src, source) {
				return errChangedFile
			}
		}
	}
	return nil
}

func (j *moveJob) save(m *Manager, e *entry) error {
	plan := model.MovePlan{Files: append([]model.MoveFile(nil), j.plan.Files...)}
	e.move = &plan
	return m.saveStateLocked()
}

// Roda sozinho: ao concluir as peças selecionadas ou recuperar uma mudança,
// trabalha uma vez, também com a janela fechada. A cópia observa o encerramento
// entre blocos e publica só o arquivo completo.
func (m *Manager) runMove(e *entry) {
	defer m.wg.Done()
	m.mu.Lock()
	job := moveJob{source: e.downloadPath, target: e.savePath}
	failedPath := job.source
	var err error
	if !e.deferredStorage {
		e.moveSourceOpened = e.storageRef.wasOpened()
		err = m.rebindLocked(e, job.source, false)
	}
	if err == nil {
		err = job.prepareSource(m, e)
	}
	if err == nil {
		failedPath = job.target
		err = job.prepareTarget(m, e)
		// O diário precisa dos arquivos já conferidos mesmo quando
		// o destino só puder ser escolhido depois.
		if e.move == nil && (err == nil || canLocate(m.storageError(job.target, err))) {
			if saveErr := job.save(m, e); saveErr != nil {
				err = saveErr
			}
		}
	}
	m.mu.Unlock()
	if err == nil {
		err = job.transfer(m.ctx, m.moveIO, func() error {
			m.mu.Lock()
			defer m.mu.Unlock()
			return job.save(m, e)
		})
		if err != nil {
			job.discardCopies()
		}

	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e.moving = false
	if err == nil && m.ctx.Err() == nil {
		// O diário só sai depois da publicação de todos os arquivos.
		plan, privateDir := e.move, e.privateDirectory
		e.privateDirectory = nil
		e.move = nil
		e.downloadPath = ""
		if err = m.saveStateLocked(); err != nil {
			e.move = plan
			e.privateDirectory = privateDir
			e.downloadPath = job.source
		} else {
			cleanPrivateDirectory(job.source, privateDir, job.files)
			e.moveSourceOpened = false
			e.selectedProgress = nil
			e.storageRef = m.storageFor(e.infoHash, e.savePath, e.savePath)
			m.bindWriteErrors(e.t, e.storageRef)
			e.err = m.openDeferredLocked(e)
			if e.err == nil {
				e.syncSelectedProgress(e.t.Files())
				if !e.paused {
					e.t.AllowDataDownload()
					e.t.AllowDataUpload()
				}
				applyFilePriorities(e)
				if e.selectedVerified() {
					m.markCompletedLocked(e)
				}
			}
		}
	}
	if err != nil && m.ctx.Err() == nil {
		e.err = m.storageError(failedPath, err)
		if te := checkSavePath(m.volumesRoot, job.source); te != nil {
			e.err = errorAt(te, job.source)
		}
	}
	if e.err != nil && m.ctx.Err() == nil {
		m.scheduleSaveLocked()
	}
	if m.ctx.Err() == nil {
		m.emitSnapshotIfSubscribedLocked()
	}
}

func (j *moveJob) transfer(ctx context.Context, ops moveIO, save func() error) error {
	destRoot, err := os.OpenRoot(j.target)
	if err != nil {
		return err
	}
	defer destRoot.Close()
	// Conserve todas as origens até todas as cópias entre volumes estarem prontas.
	for i := range j.plan.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := &j.plan.Files[i]
		src, dst := j.paths(*f)
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(dst)
		if err := j.checkRoots(); err != nil {
			return err
		}
		if linkBetween(j.target, dst) != "" {
			return errOutsideDestination
		}
		rel, err := filepath.Rel(j.target, parent)
		if err != nil {
			return err
		}
		if err := destRoot.MkdirAll(rel, 0755); err != nil {
			return err
		}
		device, err := ops.device(parent)
		if err != nil {
			return err
		}
		if device == f.Source.Device && f.Copy == nil {
			continue
		}
		if err := stageCopy(ctx, src, parent, f, ops.copy, save); err != nil {
			return err
		}
	}
	if err := j.validate(); err != nil {
		return err
	}
	for _, f := range j.plan.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		src, dst := j.paths(f)
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		expected := f.Source
		if f.Copy != nil {
			src = filepath.Join(filepath.Dir(dst), f.TempName)
			expected = *f.Copy
		}
		fi, err := os.Lstat(src)
		if err != nil {
			return err
		}
		id, err := regularID(fi)
		if err != nil || id != expected || fi.Size() != f.Size {
			return errChangedFile
		}
		if err := j.checkRoots(); err != nil {
			return err
		}
		if linkBetween(j.source, j.files[f.Index].path) != "" || linkBetween(j.target, dst) != "" {
			return errOutsideDestination
		}
		if err := renameExclusive(src, dst); err != nil {
			if errors.Is(err, os.ErrExist) {
				return moveConflict(dst)
			}
			return err
		}
	}
	if err := j.validate(); err != nil {
		return err
	}
	for _, f := range j.plan.Files {
		if f.Copy == nil {
			continue
		}
		src, dst := j.paths(f)
		published, err := os.Lstat(dst)
		if err != nil {
			return err
		}
		id, err := regularID(published)
		if err != nil || id != *f.Copy || published.Size() != f.Size {
			return errChangedFile
		}
		if err := j.checkRoots(); err != nil {
			return err
		}
		if linkBetween(j.source, src) != "" || linkBetween(j.target, dst) != "" {
			return errOutsideDestination
		}
		if err = removeOwned(src, f.Source); err != nil {
			return err
		}
	}
	return nil
}

func removeOwned(path string, expected model.DiskIdentity) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	id, err := regularID(fi)
	if err != nil || id != expected {
		return errChangedFile
	}
	return os.Remove(path)
}

func stageCopy(ctx context.Context, src, parent string, f *model.MoveFile, copyData func(io.Writer, io.Reader) (int64, error), save func() error) error {
	if f.Copy != nil {
		if err := removeOwned(filepath.Join(parent, f.TempName), *f.Copy); err != nil {
			return err
		}
	}
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	fi, err := input.Stat()
	if err != nil {
		return err
	}
	id, err := regularID(fi)
	if err != nil || id != f.Source || fi.Size() != f.Size {
		return errChangedFile
	}
	tmp, err := os.CreateTemp(parent, ".mare-mover-")
	if err != nil {
		return err
	}
	defer tmp.Close()
	st, err := tmp.Stat()
	if err != nil {
		return err
	}
	id, err = regularID(st)
	if err != nil {
		return err
	}
	f.Copy = &id
	f.TempName = filepath.Base(tmp.Name())
	if err = save(); err != nil {
		_ = removeOwned(tmp.Name(), id)
		return err
	}
	n, err := copyData(tmp, moveReader{ctx, input})
	if err == nil && n != f.Size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = tmp.Chmod(fi.Mode().Perm())
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err == nil {
		st, err = tmp.Stat()
		if err == nil && st.Size() != f.Size {
			err = io.ErrShortWrite
		}
	}
	if err == nil {
		err = tmp.Close()
	}
	if err != nil {
		_ = removeOwned(tmp.Name(), id)
	}
	return err
}

type moveReader struct {
	ctx context.Context
	r   io.Reader
}

func (c moveReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func moveConflict(path string) error { return fmt.Errorf("o arquivo %q já existe no destino", path) }

var errChangedFile = errors.New("um arquivo da mudança foi trocado no disco")

// Só descarta o temporário registrado enquanto a origem inteira ainda existe.
func (j *moveJob) discardCopies() {
	if j.checkRoots() != nil {
		return
	}
	for _, f := range j.plan.Files {
		if f.Copy == nil {
			continue
		}
		src, dst := j.paths(f)
		if linkBetween(j.source, src) != "" || linkBetween(j.target, dst) != "" {
			continue
		}
		fi, err := os.Lstat(src)
		if err != nil {
			continue
		}
		if id, err := regularID(fi); err == nil && id == f.Source && fi.Size() == f.Size {
			_ = removeOwned(filepath.Join(filepath.Dir(dst), f.TempName), *f.Copy)
		}
	}
}
