// Command previa prepara os dados descartáveis e semeia apenas em 127.0.0.1.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/anacrolix/generics"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"correnteza/engine/internal/model"
)

const mib = 1024 * 1024

type fixture struct {
	name      string
	bytes     int64
	multifile bool
	source    bool
	complete  bool
	returned  bool
	paused    bool
	offline   bool
}

func main() {
	mode := flag.String("mode", "preview", "preview, benchmark ou semeando")
	root := flag.String("dir", "", "diretório temporário vazio")
	flag.Parse()
	if *root == "" || (*mode != "preview" && *mode != "benchmark" && *mode != "semeando") {
		log.Fatal("informe -dir e um modo válido")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *root, *mode); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func run(ctx context.Context, root, mode string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("o diretório temporário precisa estar vazio")
	}
	dataDir := filepath.Join(root, "data")
	cache := filepath.Join(dataDir, "torrents")
	downloads := filepath.Join(root, "downloads")
	sourceDir := filepath.Join(root, "fonte")
	for _, dir := range []string{cache, downloads, sourceDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}

	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = sourceDir
	cfg.ListenHost = func(string) string { return "127.0.0.1" }
	cfg.ListenPort = 0
	cfg.NoDHT = true
	cfg.NoDefaultPortForwarding = true
	cfg.DisableIPv6 = true
	cfg.DisableUTP = true
	cfg.Seed = true
	cfg.MaxAllocPeerRequestDataPerConn = 256 * 1024
	cfg.UploadRateLimiter = rate.NewLimiter(256*1024, cfg.MaxAllocPeerRequestDataPerConn)
	cfg.DefaultStorage = storage.NewFile(sourceDir)
	seed, err := torrent.NewClient(cfg)
	if err != nil {
		return err
	}
	defer seed.Close()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	announce := "http://" + listener.Addr().String() + "/announce"

	pc, err := storage.NewDefaultPieceCompletionForDir(dataDir)
	if err != nil {
		return err
	}
	fixtures := []fixture{{name: "Medição local.bin", bytes: 128 * mib, source: true}}
	if mode == "semeando" {
		// Só semeadura: o arquivo já está completo no destino e ninguém pede blocos.
		fixtures = []fixture{{name: "Medição local.bin", bytes: 128 * mib, complete: true}}
	}
	if mode == "preview" {
		fixtures = []fixture{
			{name: "Sessões da Serra", bytes: 8 * mib, multifile: true, source: true},
			{name: "Mapa hipsométrico.tif", bytes: 128 * mib, source: true},
			{name: "Caderno de Campo.pdf", bytes: 2 * mib, complete: true},
			{name: "Marés de Outubro.flac", bytes: 8 * mib, complete: true, returned: true},
			{name: "Atlas Costeiro.zip", bytes: 8 * mib, paused: true},
			{name: "Aves da Restinga.zip", bytes: 4 * mib, offline: true},
		}
	}

	state := model.PersistedState{DefaultSavePath: downloads}
	sources, err := populate(ctx, fixtures, &state, pc, seed, cache, sourceDir, downloads, announce)
	if closeErr := pc.Close(); closeErr != nil && err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}

	contents, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dataDir, "state.json"), contents, 0o600); err != nil {
		return err
	}

	peer := []byte{127, 0, 0, 1, 0, 0}
	binary.BigEndian.PutUint16(peer[4:], uint16(seed.LocalPort()))
	tracker := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var found []byte
			if _, ok := sources[r.URL.Query().Get("info_hash")]; ok {
				found = peer
			}
			_ = bencode.NewEncoder(w).Encode(map[string]any{"interval": 30, "peers": string(found)})
		}),
	}
	// Roda sozinho: responde aos anúncios do enxame local sob demanda,
	// enquanto a prévia existir, inclusive com a janela do Debug fechada.
	trackerDone := make(chan error, 1)
	go func() { trackerDone <- tracker.Serve(listener) }()
	defer tracker.Close()

	fmt.Println("pronto")
	select {
	case err := <-trackerDone:
		return err
	case <-ctx.Done():
		for _, torrent := range sources {
			stats := torrent.Stats()
			log.Printf("%s: %d bytes enviados pelo enxame", torrent.Name(), stats.BytesWrittenData.Int64())
		}
		return nil
	}
}

func populate(
	ctx context.Context, fixtures []fixture, state *model.PersistedState,
	pc storage.PieceCompletion, seed *torrent.Client, cache, source, downloads, announce string,
) (map[string]*torrent.Torrent, error) {
	sources := make(map[string]*torrent.Torrent)
	now := time.Now().UTC()
	for index, f := range fixtures {
		base := source
		if f.complete {
			base = downloads
		}
		payload := filepath.Join(base, f.name)
		if err := writePayload(payload, f); err != nil {
			return nil, err
		}

		private := true
		info := metainfo.Info{PieceLength: 256 * 1024, Private: &private}
		if err := info.BuildFromFilePath(payload); err != nil {
			return nil, err
		}
		infoBytes, err := bencode.Marshal(info)
		if err != nil {
			return nil, err
		}
		meta := &metainfo.MetaInfo{InfoBytes: infoBytes}
		if f.source {
			meta.Announce = announce
		}
		hash := meta.HashInfoBytes()
		data, err := bencode.Marshal(meta)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(cache, hash.HexString()+".torrent"), data, 0o600); err != nil {
			return nil, err
		}

		item := model.PersistedTorrent{
			InfoHash: hash.HexString(), Name: f.name, SavePath: downloads, HasTorrentFile: true,
			Paused: f.paused, Returned: f.returned, AddedAt: now.Add(time.Duration(-index) * time.Minute),
		}
		if f.offline {
			item.SavePath = filepath.Join("/Volumes", "Disco de Prévia "+filepath.Base(filepath.Dir(downloads)), "Torrents")
		}
		if f.complete {
			for piece := range info.NumPieces() {
				if err := pc.Set(metainfo.PieceKey{InfoHash: hash, Index: piece}, generics.Some(true)); err != nil {
					return nil, err
				}
			}
			item.ReceivedBytes = f.bytes
			item.SentBytes = f.bytes * 42 / 100
			if f.returned {
				item.SentBytes = f.bytes * 24 / 10
				item.ReturnedAt = &now
			}
		}
		if f.source {
			// A fonte tem os dados locais já gerados. Verifica cada peça antes de abrir o Debug.
			t, err := seed.AddTorrent(meta)
			if err != nil {
				return nil, err
			}
			if err := t.VerifyDataContext(ctx); err != nil {
				return nil, err
			}
			sources[string(hash[:])] = t
		}
		state.Torrents = append(state.Torrents, item)
	}
	return sources, nil
}

func writePayload(path string, item fixture) error {
	if !item.multifile {
		return writeSparseFile(path, item.bytes, item.name)
	}
	for index := range 40 {
		folder := fmt.Sprintf("Disco %02d", index/10+1)
		name := fmt.Sprintf("Faixa %02d.flac", index+1)
		if err := writeSparseFile(filepath.Join(path, folder, name), item.bytes, name); err != nil {
			return err
		}
	}
	return nil
}

func writeSparseFile(path string, size int64, marker string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(marker); err != nil {
		return err
	}
	return file.Truncate(size)
}
