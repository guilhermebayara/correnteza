package manager

import (
	"path/filepath"

	"github.com/anacrolix/torrent/metainfo"
)

// storageFilePaths repete a regra de caminho do storage de arquivos da
// anacrolix (storage.NewFileOpts com o TorrentDirMaker padrão): a pasta base
// é o destino, o nome entra como primeira parte quando existe, e o arquivo
// único sem nome usável recebe o infohash. A ordem é a de UpvertedFiles.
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
