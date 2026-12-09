package manager

import (
	"os"
	"path/filepath"
	"strings"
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
