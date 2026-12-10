package manager

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/anacrolix/torrent/metainfo"
	"golang.org/x/text/unicode/norm"

	"correnteza/engine/internal/model"
)

// filesReachable diz se dá para apagar os arquivos agora, conferindo também
// o volume de cada arquivo. Pasta inexistente
// num disco presente passa, porque ali não há o que apagar. A pasta precisa
// ser lida de verdade: Stat aceita uma pasta sem permissão de leitura.
func filesReachable(volumesRoot, savePath string, filePaths ...string) *model.TorrentError {
	// Confere o final e o .part de cada arquivo, e o alvo de cada um que for
	// link: basta o parcial estar num disco que saiu para a fila ficar.
	// Uma consulta sem resposta (sem permissão numa subpasta, por exemplo)
	// não prova que o disco está ali: a fila fica, para repetir depois.
	unreadable := &model.TorrentError{
		Code:    model.TorrentErrorOther,
		Message: "Não foi possível ler a pasta dos arquivos. Confira o acesso à pasta para apagar com os arquivos, ou tire só da lista.",
	}
	var candidates []string
	for _, p := range filePaths {
		for _, c := range []string{p, p + ".part"} {
			candidates = append(candidates, c)
			fi, err := os.Lstat(c)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
					continue
				}
				return unreadable
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				continue
			}
			// Stat segue a cadeia inteira, inclusive links relativos. Só a
			// ausência do alvo permite prosseguir para a consulta do volume.
			if _, err := os.Stat(c); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
				return unreadable
			}
			target, err := os.Readlink(c)
			if err != nil {
				return unreadable
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(c), target)
			}
			candidates = append(candidates, target)
		}
	}
	for _, c := range candidates {
		if volErr := checkVolumePath(volumesRoot, c); volErr != nil {
			if volErr.Code != model.TorrentErrorVolumeOffline {
				return unreadable
			}
			return &model.TorrentError{
				Code:    volErr.Code,
				Message: "Os arquivos estão num disco desconectado. Conecte o disco para apagar com os arquivos, ou tire só da lista.",
			}
		}
	}
	pathErr := checkSavePath(volumesRoot, savePath)
	if pathErr != nil && pathErr.Code == model.TorrentErrorMissingFolder {
		// O disco pode ter caído entre as duas consultas; confere de novo. Um
		// link quebrado no caminho costuma ser um link para um disco que saiu,
		// e não uma pasta apagada.
		if volErr := checkVolumePath(volumesRoot, savePath); volErr != nil {
			pathErr = volErr
		} else if danglingLinkIn(savePath) {
			pathErr = &model.TorrentError{Code: model.TorrentErrorVolumeOffline}
		} else {
			return nil
		}
	}
	if pathErr == nil {
		pathErr = probeReadable(savePath)
	}
	if pathErr == nil {
		return nil
	}
	if pathErr.Code == model.TorrentErrorVolumeOffline {
		return &model.TorrentError{
			Code:    pathErr.Code,
			Message: "Os arquivos estão num disco desconectado. Conecte o disco para apagar com os arquivos, ou tire só da lista.",
		}
	}
	return &model.TorrentError{
		Code:    pathErr.Code,
		Message: "Não foi possível ler a pasta dos arquivos. Confira o acesso à pasta para apagar com os arquivos, ou tire só da lista.",
	}
}

// danglingLinkIn diz se algum componente existente do caminho é um link cujo
// alvo não existe.
func danglingLinkIn(p string) bool {
	p = filepath.Clean(p)
	cur := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(p, cur), string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return false
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if _, err := os.Stat(cur); errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
	}
	return false
}

func probeReadable(savePath string) *model.TorrentError {
	dir, err := os.Open(filepath.Clean(savePath))
	if err == nil {
		_, err = dir.Readdirnames(1)
		_ = dir.Close()
		if errors.Is(err, io.EOF) {
			err = nil
		}
	}
	if err == nil {
		return nil
	}
	return &model.TorrentError{
		Code:    model.TorrentErrorOther,
		Message: fmt.Sprintf("Não foi possível ler a pasta de destino: %v", err),
	}
}

// torrentFiles é o que basta para saber onde a biblioteca grava um torrent e
// o que o motor conferiu nele.
type torrentFiles struct {
	protected *pathGuard
	savePath  string
	info      *metainfo.Info
	infoHash  string
	// pieceDone diz se a peça está concluída no banco de peças do motor. A
	// biblioteca só marca concluída a peça conferida pelo hash, ou a do
	// arquivo final que já estava no disco com o tamanho exato ao abrir.
	pieceDone func(int) bool
	// pieceErr devolve o erro de leitura do banco para a peça, se houve.
	pieceErr func(int) error
	// opened diz se o storage do torrent chegou a abrir nesta execução.
	opened bool
}

type dataFile struct {
	path   string
	length int64
	begin  int
	end    int
}

// files repete a regra de caminho do storage de arquivos da anacrolix
// (storage.NewFileOpts com o TorrentDirMaker padrão): a pasta base é o
// destino, o nome entra como primeira parte quando existe, e o arquivo único
// sem nome usável recebe o infohash.
func (tf torrentFiles) files() ([]dataFile, error) {
	if tf.info == nil {
		return nil, nil
	}
	dir := filepath.Clean(tf.savePath)
	var out []dataFile
	infos := tf.info.UpvertedFiles()
	for i, p := range storageFilePaths(tf.savePath, tf.info, tf.infoHash) {
		if !isInside(dir, p) {
			return nil, fmt.Errorf("o caminho %q sai da pasta de destino", p)
		}
		out = append(out, dataFile{
			path:   p,
			length: infos[i].Length,
			begin:  infos[i].BeginPieceIndex(tf.info.PieceLength),
			end:    infos[i].EndPieceIndex(tf.info.PieceLength),
		})
	}
	if err := checkPathClaims(dir, out, infos); err != nil {
		return nil, err
	}
	return out, nil
}

// donePieces conta as peças concluídas do arquivo e o total delas, e devolve
// o primeiro erro de leitura do banco numa peça do arquivo.
func (tf torrentFiles) donePieces(f dataFile) (done, total int, readErr error) {
	for i := f.begin; i < f.end; i++ {
		total++
		if tf.pieceDone != nil && tf.pieceDone(i) {
			done++
		}
		if readErr == nil && tf.pieceErr != nil {
			readErr = tf.pieceErr(i)
		}
	}
	return done, total, readErr
}

// checkPathClaims repete checkTorrentFilePaths do storage (file-paths.go):
// dois arquivos no mesmo caminho, um arquivo no .part de outro ou no lugar de
// uma pasta que outro precisa fazem o storage recusar a árvore inteira. Uma
// árvore recusada nunca foi gravada pelo Maré, então nada dela é apagado.
func checkPathClaims(dir string, files []dataFile, infos []metainfo.FileInfo) error {
	type claim struct {
		index int
		isDir bool
	}
	claims := map[string]claim{}
	padding := func(i int) bool { return strings.ContainsRune(infos[i].Attr, 'p') }
	add := func(rel string, i int, isDir bool) error {
		prev, ok := claims[rel]
		if !ok {
			claims[rel] = claim{i, isDir}
			return nil
		}
		if isDir && prev.isDir {
			return nil
		}
		if !isDir && !prev.isDir && padding(i) && padding(prev.index) && infos[i].Length == infos[prev.index].Length {
			return nil
		}
		return fmt.Errorf("o caminho %q de um arquivo do torrent coincide com o de outro", rel)
	}
	for i, f := range files {
		rel, err := filepath.Rel(dir, f.path)
		if err != nil || rel == "." {
			return fmt.Errorf("caminho inválido no torrent: %q", f.path)
		}
		if err := add(rel, i, false); err != nil {
			return err
		}
		if err := add(rel+".part", i, false); err != nil {
			return err
		}
		for d := filepath.Dir(rel); d != "."; d = filepath.Dir(d) {
			if err := add(d, i, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func isInside(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// otherTorrentFilesLocked lista os arquivos dos outros itens da fila,
// inclusive os de remoção pendente, que podem voltar ao reiniciar, para que
// apagar um torrent nunca leve o arquivo de outro. Um pendente cujos
// metadados não dá para ler devolve erro: sem eles, não há como proteger.
func (m *Manager) otherTorrentFilesLocked(skip string) ([]torrentFiles, error) {
	var out []torrentFiles
	for ih, e := range m.entries {
		if ih == skip {
			continue
		}
		if info := e.t.Info(); info != nil {
			out = append(out, torrentFiles{savePath: e.activePath(), info: info, infoHash: ih})
			if e.move != nil || e.moving {
				out = append(out, torrentFiles{savePath: e.savePath, info: info, infoHash: ih})
			}
		}
	}
	for ih, pt := range m.pendingRemovals {
		if ih == skip {
			continue
		}
		info, err := m.cachedInfo(ih)
		if err == nil && info == nil && pt.HasTorrentFile {
			err = fmt.Errorf("o .torrent guardado de %s sumiu", pt.Name)
		}
		if err != nil {
			return nil, err
		}
		if info != nil {
			out = append(out, torrentFiles{savePath: activePath(pt.DownloadPath, pt.SavePath), info: info, infoHash: ih})
		}
	}
	return out, nil
}

// cachedInfo lê os metadados do .torrent guardado no cache. Sem cache,
// devolve nil sem erro. Um cache de outro torrent (infohash diferente) é erro.
func (m *Manager) cachedInfo(infoHash string) (*metainfo.Info, error) {
	mi, err := metainfo.LoadFromFile(m.torrentCachePath(infoHash))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// A fila usa o hash v1, ou o v2 truncado em 20 bytes num torrent só v2.
	v2 := sha256.Sum256(mi.InfoBytes)
	got := mi.HashInfoBytes().HexString()
	if !strings.EqualFold(got, infoHash) && !strings.EqualFold(hex.EncodeToString(v2[:20]), infoHash) {
		return nil, fmt.Errorf("o .torrent guardado não é deste item (%s)", got)
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return nil, err
	}
	return &info, nil
}

type fileID struct{ dev, ino uint64 }

func identity(fi os.FileInfo) (fileID, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true
}

// pathKey compara caminhos como o APFS padrão: sem diferenciar maiúsculas e
// com a mesma forma Unicode.
func pathKey(p string) string {
	return strings.ToLower(norm.NFC.String(filepath.Clean(p)))
}

// claims guarda os caminhos e os objetos que outros itens da fila usam.
type claims struct {
	paths map[string]bool
	ids   map[fileID]bool
}

func (c claims) has(path string, fi os.FileInfo) bool {
	if c.paths[pathKey(path)] {
		return true
	}
	if id, ok := identity(fi); ok && c.ids[id] {
		return true
	}
	return false
}

func collectClaims(others []torrentFiles) claims {
	c := claims{paths: map[string]bool{}, ids: map[fileID]bool{}}
	for _, o := range others {
		files, _ := o.files()
		if files == nil {
			// Árvore recusada: protege ao menos os caminhos montados.
			files = o.rawPaths()
		}
		for _, f := range files {
			for _, p := range []string{f.path, f.path + ".part"} {
				// O caminho vale mesmo antes de existir, para um .part que o
				// outro download crie durante a exclusão. O objeto vale
				// também pelo alvo de um link.
				c.paths[pathKey(p)] = true
				for _, stat := range []func(string) (os.FileInfo, error){os.Lstat, os.Stat} {
					if fi, err := stat(p); err == nil {
						if id, ok := identity(fi); ok {
							c.ids[id] = true
						}
					}
				}
			}
		}
	}
	return c
}

// rawPaths monta os caminhos sem conferir a árvore, só para proteção.
func (tf torrentFiles) rawPaths() []dataFile {
	if tf.info == nil {
		return nil
	}
	var out []dataFile
	for _, p := range storageFilePaths(tf.savePath, tf.info, tf.infoHash) {
		out = append(out, dataFile{path: p})
	}
	return out
}

// trashPlan é o que o app manda para a Lixeira do macOS ao apagar com os
// arquivos. O motor só lista; quem move é o app, pelo FileManager.trashItem.
type trashPlan struct {
	// files são os arquivos do torrent que o motor abriu e conferiu.
	files []string
	// dirs são as pastas da árvore do torrent, da mais funda para a mais
	// rasa, que o app tira se ficarem vazias (ou só com o .DS_Store).
	dirs     []string
	firstErr error
	// notOpened: o storage não abriu nesta execução, então nada foi conferido.
	notOpened bool
	// refused: o storage recusa a árvore, então o motor nunca a gravou.
	refused bool
}

func (r trashPlan) userMessage() string {
	switch {
	case r.notOpened:
		return "Saiu da lista sem mexer em arquivos: o Maré não abriu este torrent desde que foi aberto, então não tem como saber quais arquivos são dele."
	case r.refused:
		return "Saiu da lista sem mexer em arquivos: os caminhos deste torrent não são os que o Maré grava."
	case r.firstErr != nil && len(r.files) > 0:
		return "Saiu da lista, mas não deu para conferir alguns arquivos, que não vão para a Lixeira: " + r.firstErr.Error()
	case r.firstErr != nil:
		return "Saiu da lista, mas não deu para conferir os arquivos, que não vão para a Lixeira: " + r.firstErr.Error()
	}
	return ""
}

// planTrash lista só o que o motor gravou e conferiu deste torrent: o arquivo
// final com o tamanho exato e todas as peças concluídas, o .part com alguma
// peça conferida e tamanho até o do arquivo, e o arquivo vazio. Sem o storage
// aberto nesta execução, ou com uma árvore que o storage recusa, nada entra.
// Pula o que outro item da fila usa e não segue link dentro da árvore do
// torrent, nem para arquivo nem para pasta.
func planTrash(target torrentFiles, others []torrentFiles, logger *log.Logger) trashPlan {
	var res trashPlan
	base := filepath.Clean(target.savePath)
	fail := func(err error) {
		if res.firstErr == nil {
			res.firstErr = err
		}
		logger.Printf("warning: %v", err)
	}

	// Só o storage aberto nesta execução passou pelas regras de abertura da
	// árvore inteira (caminhos, links e, com a API local, pastas protegidas e
	// volume). Sem ele, o banco de peças pode falar de arquivos que o motor
	// agora se recusa a gravar.
	if !target.opened {
		logger.Printf("warning: nada listado, o storage de %s não abriu nesta execução", target.infoHash)
		res.notOpened = true
		return res
	}
	files, err := target.files()
	if err != nil {
		logger.Printf("warning: nada listado, o motor nunca gravou este torrent: %v", err)
		res.refused = true
		return res
	}
	taken := collectClaims(others)

	dirs := map[string]bool{}
	keep := map[string]bool{}
	for _, f := range files {
		for d := filepath.Dir(f.path); isInside(base, d); d = filepath.Dir(d) {
			dirs[d] = true
		}
		if link := linkBetween(base, f.path); link != "" {
			logger.Printf("warning: %s passa por um link e fica fora da Lixeira", link)
			continue
		}
		done, total, readErr := target.donePieces(f)
		for _, candidate := range []struct {
			path    string
			partial bool
		}{{f.path, false}, {f.path + ".part", true}} {
			fi, err := os.Lstat(candidate.path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				fail(err)
				keep[filepath.Dir(candidate.path)] = true
				continue
			}
			if target.protected != nil && target.protected.insideProtected(candidate.path) {
				keep[filepath.Dir(candidate.path)] = true
				continue
			}
			var ours, sizeOK bool
			if fi.Mode().IsRegular() && !hasSharedInode(fi) && !taken.has(candidate.path, fi) {
				switch {
				case f.length == 0:
					ours = !candidate.partial && fi.Size() == 0
				case candidate.partial:
					sizeOK = fi.Size() <= f.length
					ours = sizeOK && done > 0
				default:
					sizeOK = fi.Size() == f.length
					ours = sizeOK && done == total
				}
			}
			if !ours && sizeOK && readErr != nil {
				// Só avisa quando a falha de leitura segurou este arquivo: com o
				// tamanho errado ele ficaria de qualquer jeito.
				fail(fmt.Errorf("leitura do registro de peças de %s: %w", candidate.path, readErr))
			}
			if !ours {
				// O que fica segura a pasta dele, para a limpeza não levar
				// junto (um .DS_Store da própria lista, por exemplo).
				keep[filepath.Dir(candidate.path)] = true
				continue
			}
			res.files = append(res.files, candidate.path)
		}
	}

	for d := range dirs {
		if keepsAbove(base, d, keep) || target.protected != nil && target.protected.insideProtected(d) {
			continue
		}
		// Pasta que é link, ou que fica abaixo de um link, aponta para fora
		// da árvore conferida.
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() || linkBetween(base, filepath.Join(d, "x")) != "" {
			continue
		}
		res.dirs = append(res.dirs, d)
	}
	// Mais fundo primeiro, para a pasta de cima ficar vazia a tempo.
	slices.SortFunc(res.dirs, func(a, b string) int {
		if c := strings.Count(b, string(filepath.Separator)) - strings.Count(a, string(filepath.Separator)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return res
}

// keepsAbove diz se d, ou uma pasta abaixo dele, guarda algo que fica.
func keepsAbove(base, d string, keep map[string]bool) bool {
	for k := range keep {
		for x := k; isInside(base, x) || x == base; x = filepath.Dir(x) {
			if x == d {
				return true
			}
			if x == base {
				break
			}
		}
	}
	return false
}

// linkBetween devolve a primeira parte do caminho, abaixo do destino, que é
// um link simbólico, ou vazio se nenhuma é.
func linkBetween(base, path string) string {
	rel, err := filepath.Rel(base, filepath.Dir(path))
	if err != nil || rel == "." {
		return ""
	}
	cur := base
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return ""
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return cur
		}
	}
	return ""
}

// wasOpened diz se algum torrent deste storage abriu nesta execução.
func (s *managedStorage) wasOpened() bool {
	s.mu.Lock()
	list := append([]*managedTorrent(nil), s.torrents...)
	s.mu.Unlock()
	for _, mt := range list {
		mt.mu.Lock()
		opened := mt.opened
		mt.mu.Unlock()
		if opened {
			return true
		}
	}
	return false
}
