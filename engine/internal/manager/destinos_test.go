package manager

import (
	"os"
	"path/filepath"
	"testing"
)

// Uma pasta comum dentro da raiz dos volumes, no mesmo dispositivo, é o que
// sobra num ponto de montagem sem disco: não conta como volume montado.
func TestLeftoverMountFolderIsNotAMount(t *testing.T) {
	root := t.TempDir()
	leftover := filepath.Join(root, "ExtDisk")
	if err := os.Mkdir(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(leftover)
	if err != nil {
		t.Fatal(err)
	}
	if isMountPoint(root, fi) {
		t.Fatal("pasta comum no mesmo dispositivo foi tratada como volume montado")
	}
}
