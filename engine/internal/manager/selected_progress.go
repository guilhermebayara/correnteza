package manager

import (
	"sort"
	"sync"

	"github.com/anacrolix/torrent"
)

// As chamadas do storage podem ocorrer com locks da biblioteca. Elas só
// registram índices e nunca adquirem o lock do gerenciador.
type pieceChanges struct {
	mu      sync.Mutex
	pending map[int]struct{}
}

func (c *pieceChanges) add(index int) {
	c.mu.Lock()
	c.pending[index] = struct{}{}
	c.mu.Unlock()
}

type pieceProgress struct {
	obtained int64
	complete bool
}

// Com seleção parcial, as contribuições das peças são mantidas por faixa de
// arquivo. O amostrador lê somente os índices alterados desde a última leitura.
type selectedProgress struct {
	changes       *pieceChanges
	refreshing    map[int]struct{}
	files         []*torrent.File
	pieceSize     int64
	pieces        []pieceProgress
	missingByFile []int64
	downloaded    int64
}

func (e *entry) syncSelectedProgress(files []*torrent.File) {
	if e.selectedBytes == 0 || e.selectedFileCount == len(files) && e.selectedBytes == e.t.Length() {
		e.storageRef.pieceChanges.Store(nil)
		e.selectedProgress = nil
		return
	}
	if e.selectedProgress != nil {
		return
	}

	p := &selectedProgress{
		changes:       &pieceChanges{pending: make(map[int]struct{})},
		refreshing:    make(map[int]struct{}),
		files:         files,
		pieceSize:     e.t.Info().PieceLength,
		pieces:        make([]pieceProgress, e.t.NumPieces()),
		missingByFile: make([]int64, len(files)),
	}
	// Comece a registrar mudanças antes de ler a base de progresso.
	e.storageRef.pieceChanges.Store(p.changes)
	e.selectedProgress = p
	for i, file := range files {
		if file.Length() == 0 {
			continue
		}
		p.missingByFile[i] = file.Length()
		if file.EndPieceIndex()-file.BeginPieceIndex() == 1 {
			p.missingByFile[i] = p.pieceSize - file.Offset()%p.pieceSize
		}
	}
	for i := range p.pieces {
		p.updatePiece(e, i)
	}
}

func (e *entry) setFileSelected(file *torrent.File, index int, selected bool) {
	e.selectedFiles[index] = selected
	var count int
	var bytes, downloaded int64
	if selected {
		count, bytes = 1, file.Length()
	} else {
		count, bytes = -1, -file.Length()
	}
	e.selectedFileCount += count
	e.selectedBytes += bytes
	if p := e.selectedProgress; p != nil {
		downloaded = p.completedFileBytes(index)
		p.downloaded += int64(count) * downloaded
	}
}

func (p *selectedProgress) refresh(e *entry) int64 {
	p.changes.mu.Lock()
	p.refreshing, p.changes.pending = p.changes.pending, p.refreshing
	p.changes.mu.Unlock()
	for i := range p.refreshing {
		p.updatePiece(e, i)
	}
	clear(p.refreshing)
	return p.downloaded
}

func (p *selectedProgress) updatePiece(e *entry, index int) {
	state := e.t.PieceState(index)
	if state.Marking {
		// O storage já pode ter terminado, antes de a biblioteca publicar
		// a conclusão ou descartar os blocos que falharam na verificação.
		p.changes.add(index)
	}
	current := pieceProgress{complete: state.Complete}
	if !current.complete {
		current.obtained = e.t.Piece(index).Info().Length() - e.t.PieceBytesMissing(index)
	}
	previous := p.pieces[index]
	if previous == current {
		return
	}
	p.pieces[index] = current
	first := sort.Search(len(p.files), func(i int) bool {
		return p.files[i].EndPieceIndex() > index
	})
	for i := first; i < len(p.files) && p.files[i].BeginPieceIndex() <= index; i++ {
		file := p.files[i]
		if file.Length() == 0 {
			continue
		}
		before := p.completedFileBytes(i)
		p.missingByFile[i] += p.missingInFile(file, index, current) - p.missingInFile(file, index, previous)
		if isFileSelected(e.selectedFiles, i) {
			p.downloaded += p.completedFileBytes(i) - before
		}
	}
}

func (p *selectedProgress) completedFileBytes(index int) int64 {
	return max(0, p.files[index].Length()-p.missingByFile[index])
}

// Assim como File.BytesCompleted na v1.64.0, um bloco sujo é contado a partir
// do início da peça. O primeiro trecho usa o deslocamento inicial do arquivo,
// inclusive quando o arquivo ocupa apenas parte de uma única peça.
func (p *selectedProgress) missingInFile(file *torrent.File, index int, piece pieceProgress) int64 {
	if piece.complete {
		return 0
	}
	if index == file.BeginPieceIndex() {
		return p.pieceSize - max(file.Offset()%p.pieceSize, piece.obtained)
	}
	if index == file.EndPieceIndex()-1 {
		end := (file.Offset()+file.Length()-1)%p.pieceSize + 1
		return max(0, end-piece.obtained)
	}
	return p.pieceSize - piece.obtained
}
