package manager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"correnteza/engine/internal/model"
)

const protectedPathMessage = "Essa pasta é do próprio Maré. Escolha outra pasta para os downloads."

// protectedRoots são as pastas onde o motor nunca grava dados de torrent: a
// pasta de dados (state.json, cache, banco de peças) e o pacote .app que
// contém o binário, quando o motor roda de dentro dele.
func protectedRoots(dataDir string) []string {
	roots := []string{dataDir}
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		for dir := filepath.Dir(exe); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if strings.HasSuffix(strings.ToLower(dir), ".app") {
				roots = append(roots, dir)
				break
			}
		}
	}
	return roots
}

// errProtectedPath é a recusa de gravar dentro de uma pasta do próprio Maré.
var errProtectedPath = errors.New(protectedPathMessage)

// errOutsideDestination: um arquivo do torrent passa por um link que sai da
// pasta de destino.
var errOutsideDestination = errors.New("um arquivo deste torrent passa por um link que sai da pasta de destino")

// errSharedInode: um arquivo do torrent já existe com outro nome no disco.
var errSharedInode = errors.New("um arquivo deste torrent já existe com outro nome no disco (link físico), e o Maré não grava em arquivo compartilhado")

// destinationError é a falha de abertura causada pelo destino (disco fora do
// ar, pasta ausente, erro de leitura ou escrita no disco). A inclusão fica na
// fila com o erro, para retomar quando o destino voltar.
type destinationError struct {
	te *model.TorrentError
}

func (e *destinationError) Error() string { return e.te.Message }

// retryableOpenError diz, pela causa da falha de abertura, se a inclusão fica
// na fila com erro (devolve o erro a mostrar) ou se é recusada (nil). A
// decisão não depende de uma nova consulta ao disco, que pode encontrar outra
// situação que a da falha; a consulta só escolhe o texto do erro de disco.
func retryableOpenError(volumesRoot, savePath string, err error) *model.TorrentError {
	var dest *destinationError
	if errors.As(err, &dest) {
		return dest.te
	}
	if errors.Is(err, errProtectedPath) || errors.Is(err, errOutsideDestination) || errors.Is(err, errSharedInode) {
		return nil
	}
	if isPermanentPathError(err) {
		return nil
	}
	var pathErr *os.PathError
	var linkErr *os.LinkError
	var errno syscall.Errno
	if errors.As(err, &pathErr) || errors.As(err, &linkErr) || errors.As(err, &errno) {
		return classifyStorageError(volumesRoot, savePath, err)
	}
	return nil
}

// isPermanentPathError diz se o erro é um que reconectar o disco não resolve
// (nome longo demais, nome inválido, laço de links, arquivo no lugar de uma
// pasta do caminho).
func isPermanentPathError(err error) bool {
	for _, permanent := range []syscall.Errno{syscall.ENAMETOOLONG, syscall.EILSEQ, syscall.EINVAL, syscall.ELOOP, syscall.ENOTDIR} {
		if errors.Is(err, permanent) {
			return true
		}
	}
	return false
}

// resolvePath segue os links de cada parte do caminho que existe, inclusive
// um link quebrado (pelo alvo escrito nele), e junta o resto como está. O alvo
// de um link é resolvido parte a parte, como o sistema faz: um ".." depois de
// um link sobe a partir do alvo real, e não do texto.
func resolvePath(p string) string {
	if !filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	sep := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(p, sep), sep)
	resolved := sep
	hops := 0
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, parts[i])
		fi, err := os.Lstat(next)
		if err != nil {
			return filepath.Clean(filepath.Join(append([]string{next}, parts[i+1:]...)...))
		}
		if fi.Mode()&os.ModeSymlink == 0 || hops >= 40 {
			resolved = next
			continue
		}
		target, err := os.Readlink(next)
		if err != nil {
			resolved = next
			continue
		}
		hops++
		rest := append([]string{}, parts[i+1:]...)
		if filepath.IsAbs(target) {
			resolved = sep
		}
		parts = append(strings.Split(strings.TrimPrefix(target, sep), sep), rest...)
		i = -1
	}
	return resolved
}

// pathGuard reconhece as pastas pela identidade (dispositivo e inode), e não
// pelo texto: grafias diferentes da mesma pasta (maiúsculas, firmlink do APFS,
// link) contam como a mesma. Guarda as consultas ao disco de uma conferência.
type pathGuard struct {
	volumesRoot   string
	rootInfo      os.FileInfo
	systemVolumes bool
	protected     []os.FileInfo
	stats         map[string]os.FileInfo
}

func newPathGuard(volumesRoot string, protected []string) *pathGuard {
	g := &pathGuard{volumesRoot: filepath.Clean(volumesRoot), stats: map[string]os.FileInfo{}}
	g.rootInfo = g.stat(g.volumesRoot)
	if sys := g.stat("/Volumes"); sys != nil && g.rootInfo != nil && os.SameFile(sys, g.rootInfo) {
		g.systemVolumes = true
	}
	for _, r := range protected {
		if fi := g.stat(r); fi != nil {
			g.protected = append(g.protected, fi)
		}
	}
	return g
}

func (g *pathGuard) stat(p string) os.FileInfo {
	if fi, ok := g.stats[p]; ok {
		return fi
	}
	fi, err := os.Stat(p)
	if err != nil {
		fi = nil
	}
	g.stats[p] = fi
	return fi
}

// candidates são o caminho escrito e o caminho com os links resolvidos.
func candidates(p string) []string {
	clean := filepath.Clean(p)
	if r := resolvePath(clean); r != clean {
		return []string{clean, r}
	}
	return []string{clean}
}

// insideProtected diz se p é uma pasta protegida ou fica dentro de uma.
func (g *pathGuard) insideProtected(p string) bool {
	for _, c := range candidates(p) {
		for a := c; ; a = filepath.Dir(a) {
			if fi := g.stat(a); fi != nil {
				for _, r := range g.protected {
					if os.SameFile(fi, r) {
						return true
					}
				}
			}
			if a == filepath.Dir(a) {
				break
			}
		}
	}
	return false
}

// volumeNames devolve os nomes dos volumes em que p cai, pela grafia escrita
// e pela resolvida: a parte do caminho cuja pasta de cima é a raiz dos
// volumes. Um link pode levar de um volume a outro, então valem os dois.
func (g *pathGuard) volumeNames(p string) []string {
	if g.rootInfo == nil {
		return nil
	}
	var out []string
	for _, c := range candidates(p) {
		for a := c; a != filepath.Dir(a); a = filepath.Dir(a) {
			if fi := g.stat(filepath.Dir(a)); fi != nil && os.SameFile(fi, g.rootInfo) {
				if name := filepath.Base(a); !slices.Contains(out, name) {
					out = append(out, name)
				}
				break
			}
		}
	}
	return out
}

// checkVolume confere se os volumes em que p cai estão montados.
func (g *pathGuard) checkVolume(p string) *model.TorrentError {
	for _, volName := range g.volumeNames(p) {
		if te := g.checkVolumeNamed(volName); te != nil {
			return te
		}
	}
	return nil
}

func (g *pathGuard) checkVolumeNamed(volName string) *model.TorrentError {
	volPath := filepath.Join(g.volumesRoot, volName)
	info, statErr := os.Stat(volPath)
	if statErr == nil && g.systemVolumes && info.IsDir() && !isMountPoint(g.rootInfo, info) {
		statErr = os.ErrNotExist
	}
	if errors.Is(statErr, os.ErrNotExist) {
		return &model.TorrentError{
			Code:    model.TorrentErrorVolumeOffline,
			Message: "O disco externo configurado para este torrent está desconectado.",
		}
	}
	if statErr != nil {
		return &model.TorrentError{
			Code:    model.TorrentErrorOther,
			Message: fmt.Sprintf("Não foi possível acessar o disco de destino: %v", statErr),
		}
	}
	if !info.IsDir() {
		return &model.TorrentError{
			Code:    model.TorrentErrorOther,
			Message: "O caminho do disco de destino não é um diretório.",
		}
	}
	return nil
}

// sharedInode diz se o arquivo em p existe com mais de um nome (link
// físico). Gravar nele mudaria os bytes do outro nome, que pode ser um
// arquivo pessoal ou do Maré em qualquer lugar do disco, sem volta pela
// Lixeira. Sem como saber onde fica o outro nome, o motor não grava.
func sharedInode(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// within diz se p é base ou fica dentro dela.
func within(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// insideProtected é a conferência avulsa de um caminho.
func insideProtected(p string, roots []string) bool {
	return newPathGuard("", roots).insideProtected(p)
}

// isMountPoint diz se a pasta do volume está em outro dispositivo que a raiz
// dos volumes, ou seja, se há um disco montado ali.
func isMountPoint(rootInfo, vol os.FileInfo) bool {
	a, okA := vol.Sys().(*syscall.Stat_t)
	b, okB := rootInfo.Sys().(*syscall.Stat_t)
	if !okA || !okB {
		return true
	}
	return uint64(a.Dev) != uint64(b.Dev)
}
