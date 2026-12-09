package manager

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/anacrolix/torrent/metainfo"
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

// insideProtected diz se p é uma das pastas protegidas ou fica dentro de uma.
// Compara o caminho real, seguindo links, sem diferenciar maiúsculas, como o
// APFS padrão.
func insideProtected(p string, roots []string) bool {
	target := strings.ToLower(realPath(p))
	for _, root := range roots {
		r := strings.ToLower(realPath(root))
		if target == r || strings.HasPrefix(target, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// realPath resolve os links da parte do caminho que já existe e junta o resto.
func realPath(p string) string {
	p = filepath.Clean(p)
	var rest []string
	for cur := p; ; cur = filepath.Dir(cur) {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real
		}
		if cur == filepath.Dir(cur) {
			return p
		}
		rest = append(rest, filepath.Base(cur))
	}
}

// volumeNameUnder devolve o nome do volume quando p fica dentro de root,
// comparando sem diferenciar maiúsculas, ou vazio.
func volumeNameUnder(root, p string) string {
	lowRoot := strings.ToLower(filepath.Clean(root))
	lowPath := strings.ToLower(filepath.Clean(p))
	prefix := lowRoot + string(filepath.Separator)
	if lowRoot == string(filepath.Separator) || !strings.HasPrefix(lowPath, prefix) {
		return ""
	}
	rest := filepath.Clean(p)[len(prefix):]
	if idx := strings.IndexRune(rest, filepath.Separator); idx >= 0 {
		rest = rest[:idx]
	}
	return rest
}

// isMountPoint diz se a pasta do volume está em outro dispositivo que a raiz
// dos volumes, ou seja, se há um disco montado ali.
func isMountPoint(root string, vol os.FileInfo) bool {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return true
	}
	a, okA := vol.Sys().(*syscall.Stat_t)
	b, okB := rootInfo.Sys().(*syscall.Stat_t)
	if !okA || !okB {
		return true
	}
	return uint64(a.Dev) != uint64(b.Dev)
}

// storageFilePaths repete a regra de caminho do storage de arquivos da
// anacrolix (storage.NewFileOpts com o TorrentDirMaker padrão).
func storageFilePaths(savePath string, info *metainfo.Info, infoHash string) []string {
	if info == nil {
		return nil
	}
	dir := filepath.Clean(savePath)
	var out []string
	for _, fi := range info.UpvertedFiles() {
		var parts []string
		if info.BestName() != metainfo.NoName {
			parts = append(parts, info.BestName())
		}
		p := filepath.Join(dir, filepath.Join(append(parts, fi.BestPath()...)...))
		if filepath.Clean(p) == dir && !info.IsDir() {
			p = filepath.Join(dir, infoHash)
		}
		out = append(out, p)
	}
	return out
}
