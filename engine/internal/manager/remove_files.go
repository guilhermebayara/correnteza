package manager

import (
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

	"correnteza/engine/internal/model"
)

// Trocados nos testes para simular falha de I/O no meio da exclusão.
var (
	removeFile = os.Remove
	removeDir  = os.Remove
)

// filesReachable diz se dá para apagar os arquivos agora. Pasta inexistente
// num disco presente passa, porque ali não há o que apagar. A pasta precisa
// ser lida de verdade: Stat aceita uma pasta sem permissão de leitura.
func filesReachable(volumesRoot, savePath string) *model.TorrentError {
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

// torrentFiles é o que basta para saber onde a biblioteca grava um torrent.
type torrentFiles struct {
	savePath string
	info     *metainfo.Info
	infoHash string
}

type dataFile struct {
	path   string
	length int64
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
	for _, fi := range infos {
		var parts []string
		if tf.info.BestName() != metainfo.NoName {
			parts = append(parts, tf.info.BestName())
		}
		p := filepath.Join(dir, filepath.Join(append(parts, fi.BestPath()...)...))
		if filepath.Clean(p) == dir && !tf.info.IsDir() {
			p = filepath.Join(dir, tf.infoHash)
		}
		if !isInside(dir, p) {
			return nil, fmt.Errorf("o caminho %q sai da pasta de destino", p)
		}
		out = append(out, dataFile{path: p, length: fi.Length})
	}
	if err := checkPathClaims(dir, out, infos); err != nil {
		return nil, err
	}
	return out, nil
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

// otherTorrentFilesLocked lista os arquivos dos outros itens da fila, para
// que apagar um torrent nunca leve o arquivo de outro com nome parecido.
func (m *Manager) otherTorrentFilesLocked(skip string) []torrentFiles {
	var out []torrentFiles
	for ih, e := range m.entries {
		if ih == skip {
			continue
		}
		if info := e.t.Info(); info != nil {
			out = append(out, torrentFiles{savePath: e.savePath, info: info, infoHash: ih})
		}
	}
	return out
}

type fileID struct{ dev, ino uint64 }

func identity(fi os.FileInfo) (fileID, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true
}

type deleteResult struct {
	removed  int
	kept     int
	firstErr error
}

func (r deleteResult) userMessage() string {
	if r.firstErr == nil {
		return ""
	}
	if r.removed > 0 {
		return fmt.Sprintf("Saiu da lista e parte dos arquivos foi apagada, mas %d ficaram no disco: %v", r.kept, r.firstErr)
	}
	return "Saiu da lista, mas os arquivos ficaram no disco: " + r.firstErr.Error()
}

// deleteTorrentData apaga apenas os arquivos da lista do torrent, na versão
// final ou parcial (.part), dentro do destino. Não segue link dentro da
// árvore do torrent, pula o que outro item da fila usa e o arquivo cujo
// tamanho não bate com o do torrent. Depois tira as pastas que ficaram vazias.
func deleteTorrentData(target torrentFiles, others []torrentFiles, logger *log.Logger) deleteResult {
	var res deleteResult
	base := filepath.Clean(target.savePath)

	claimed := map[fileID]bool{}
	for _, o := range others {
		files, _ := o.files()
		for _, f := range files {
			for _, p := range []string{f.path, f.path + ".part"} {
				// Guarda o próprio caminho e, se for link, o alvo que o
				// storage do outro item usa.
				for _, stat := range []func(string) (os.FileInfo, error){os.Lstat, os.Stat} {
					if fi, err := stat(p); err == nil {
						if id, ok := identity(fi); ok {
							claimed[id] = true
						}
					}
				}
			}
		}
	}

	fail := func(err error) {
		res.kept++
		if res.firstErr == nil {
			res.firstErr = err
		}
		logger.Printf("warning: %v", err)
	}

	files, err := target.files()
	if err != nil {
		res.firstErr = fmt.Errorf("nada foi apagado porque o motor nunca gravou este torrent: %v", err)
		res.kept = 1
		logger.Printf("warning: %v", res.firstErr)
		return res
	}
	dirs := map[string]bool{}
	for _, f := range files {
		if link := linkBetween(base, f.path); link != "" {
			fail(fmt.Errorf("%s passa por um link e não foi apagado", link))
			continue
		}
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
				continue
			}
			if !fi.Mode().IsRegular() {
				continue
			}
			if id, ok := identity(fi); ok && claimed[id] {
				continue
			}
			if candidate.partial && fi.Size() > f.length || !candidate.partial && fi.Size() != f.length {
				continue
			}
			if err := removeFile(candidate.path); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				fail(err)
				continue
			}
			res.removed++
		}
		for d := filepath.Dir(f.path); isInside(base, d); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}

	ordered := make([]string, 0, len(dirs))
	for d := range dirs {
		ordered = append(ordered, d)
	}
	// Mais fundo primeiro, para a pasta de cima ficar vazia a tempo.
	slices.SortFunc(ordered, func(a, b string) int {
		return strings.Count(b, string(filepath.Separator)) - strings.Count(a, string(filepath.Separator))
	})
	for _, d := range ordered {
		removeEmptyDir(d, claimed)
	}
	return res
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

// removeEmptyDir tira a pasta só se ela estiver vazia ou guardar apenas o
// .DS_Store que o Finder cria ao abrir a pasta, e só quando esse .DS_Store é
// um arquivo comum que nenhum outro item da fila usa.
func removeEmptyDir(dir string, claimed map[fileID]bool) {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return
	}
	names, err := readNames(dir)
	if err != nil {
		return
	}
	if len(names) == 1 && names[0] == ".DS_Store" {
		ds := filepath.Join(dir, ".DS_Store")
		fi, err := os.Lstat(ds)
		if err != nil || !fi.Mode().IsRegular() {
			return
		}
		if id, ok := identity(fi); ok && claimed[id] {
			return
		}
		if err := removeFile(ds); err != nil {
			return
		}
	} else if len(names) > 0 {
		return
	}
	_ = removeDir(dir)
}

func readNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}
