package manager

import (
	"cmp"
	"slices"

	"github.com/anacrolix/torrent"
)

type downloadSequence struct {
	files []*torrent.File
	piece int
}

func (e *entry) startSequence(files []*torrent.File) {
	seq := &downloadSequence{piece: -1, files: e.sequenceInFileOrder(files)}
	if seq.files == nil {
		for i, f := range files {
			if isFileSelected(e.selectedFiles, i) && f.Length() > 0 {
				seq.files = append(seq.files, f)
			}
		}
		slices.SortStableFunc(seq.files, func(a, b *torrent.File) int {
			return cmp.Compare(a.DisplayPath(), b.DisplayPath())
		})
	}
	e.sequence = seq
	e.advanceSequence()
}

func (e *entry) sequenceInFileOrder(files []*torrent.File) []*torrent.File {
	if e.selectedFileCount == 0 || len(e.fileOrder) < e.selectedFileCount {
		return nil
	}
	ordered := make([]*torrent.File, 0, e.selectedFileCount)
	remaining := e.selectedFileCount
	for _, index := range e.fileOrder {
		if index < 0 || index >= len(files) {
			return nil
		}
		if !isFileSelected(e.selectedFiles, index) {
			continue
		}
		remaining--
		if f := files[index]; f.Length() > 0 {
			ordered = append(ordered, f)
		}
	}
	if remaining != 0 {
		return nil
	}
	return ordered
}

func (e *entry) clearSequence() {
	if e.sequence != nil {
		e.t.Piece(e.sequence.piece).SetPriority(torrent.PiecePriorityNone)
		e.sequence = nil
	}
}

func verifiedPiece(t *torrent.Torrent, index int) bool {
	state := t.PieceState(index)
	return state.Complete && !state.Checking && !state.Marking
}

// A primeira peça pendente recebe Now. O restante do arquivo fica em
// Readahead para manter os pedidos em paralelo, com preferência por índices
// menores entre peças de mesma disponibilidade. O cursor só visita peças
// novas quando a primeira termina.
func (e *entry) advanceSequence() {
	seq := e.sequence
	piece := seq.piece
	if piece >= 0 {
		if !verifiedPiece(e.t, piece) {
			return
		}
		e.t.Piece(piece).SetPriority(torrent.PiecePriorityNone)
		piece++
	}
	for len(seq.files) > 0 {
		file := seq.files[0]
		for i := max(piece, file.BeginPieceIndex()); i < file.EndPieceIndex(); i++ {
			if !verifiedPiece(e.t, i) {
				seq.piece = i
				e.t.Piece(i).SetPriority(torrent.PiecePriorityNow)
				file.SetPriority(torrent.PiecePriorityReadahead)
				return
			}
		}
		file.SetPriority(torrent.PiecePriorityNone)
		seq.files = seq.files[1:]
		piece = -1
	}
	e.sequence = nil
}
