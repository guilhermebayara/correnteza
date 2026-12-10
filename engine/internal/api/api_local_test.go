package api_test

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"correnteza/engine/internal/api"
	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

type localFixture struct {
	mgr     *manager.Manager
	ts      *httptest.Server
	dataDir string
	volRoot string
}

func newLocalFixture(t *testing.T, dataDir string) *localFixture {
	t.Helper()
	logger := log.New(io.Discard, "", 0)
	volRoot := t.TempDir()
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir(), VolumesRoot: volRoot}, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.NewHandler(mgr, testToken, logger))
	t.Cleanup(func() {
		ts.Close()
		_ = mgr.Close()
	})
	return &localFixture{mgr: mgr, ts: ts, dataDir: dataDir, volRoot: volRoot}
}

func (f *localFixture) do(t *testing.T, method, path, body string) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	resp := authedRequest(t, method, f.ts.URL+path, r, "application/json")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (f *localFixture) upload(t *testing.T, raw []byte, savePath string) (int, model.Torrent) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "x.torrent")
	_, _ = fw.Write(raw)
	if savePath != "" {
		_ = mw.WriteField("savePath", savePath)
	}
	_ = mw.WriteField("paused", "true")
	_ = mw.Close()
	resp := authedRequest(t, http.MethodPost, f.ts.URL+"/api/v1/torrents/file", &body, mw.FormDataContentType())
	defer resp.Body.Close()
	var added model.Torrent
	_ = json.NewDecoder(resp.Body).Decode(&added)
	return resp.StatusCode, added
}

// multiFile monta um .torrent de várias partes com os tamanhos dados.
func multiFile(t *testing.T, name string, files map[string]int) []byte {
	t.Helper()
	const pieceLen = 16384
	info := metainfo.Info{Name: name, PieceLength: pieceLen}
	var total int64
	for p, n := range files {
		info.Files = append(info.Files, metainfo.FileInfo{Path: strings.Split(filepath.ToSlash(p), "/"), Length: int64(n)})
		total += int64(n)
	}
	pieces := max(1, int((total+pieceLen-1)/pieceLen))
	info.Pieces = make([]byte, pieces*sha1.Size)
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := (&metainfo.MetaInfo{InfoBytes: infoBytes}).Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func mode(t *testing.T, p string) fs.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// Item 9: estado, cache e pasta de dados ficam só para o dono, inclusive
// quando a pasta e o state.json já existiam com permissão ampla.
func TestDataDirAndStateArePrivate(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "Mare")
	if err := os.MkdirAll(filepath.Join(dataDir, "torrents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "state.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := newLocalFixture(t, dataDir)
	if got := mode(t, filepath.Join(dataDir, "state.json")); got != 0o600 {
		t.Fatalf("state.json antigo devia virar 0600, veio %v", got)
	}
	status, added := f.upload(t, multiFile(t, "Priv", map[string]int{"a.bin": 1024}), "")
	if status != http.StatusCreated {
		t.Fatalf("upload: %d", status)
	}
	if err := f.mgr.Close(); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]fs.FileMode{
		dataDir:                              0o700,
		filepath.Join(dataDir, "torrents"):   0o700,
		filepath.Join(dataDir, "state.json"): 0o600,
		filepath.Join(dataDir, "torrents", added.InfoHash+".torrent"): 0o600,
	} {
		if got := mode(t, p); got != want {
			t.Fatalf("%s: esperava %v, veio %v", p, want, got)
		}
	}
}

// Item 4: com o volume desconectado, o PATCH recusa e nada é criado sob
// o caminho do volume; o PATCH também não cria vários pais de uma vez.
func TestPatchSavePathNeverCreatesOfflineVolume(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	offline := filepath.Join(f.volRoot, "ExtDisk", "Torrents")
	status, _ := f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(offline)+`}`)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400 com volume desconectado, veio %d", status)
	}
	if _, err := os.Stat(filepath.Join(f.volRoot, "ExtDisk")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("o motor criou pasta sob o volume ausente: %v", err)
	}

	deep := filepath.Join(t.TempDir(), "a", "b", "c")
	status, _ = f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(deep)+`}`)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400 com vários pais ausentes, veio %d", status)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Dir(deep))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("o motor criou pais faltantes: %v", err)
	}

	last := filepath.Join(t.TempDir(), "Nova")
	status, _ = f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(last)+`}`)
	if status != http.StatusOK {
		t.Fatalf("criar só a última pasta devia passar, veio %d", status)
	}
}

// Item 4: incluir um torrent com destino num volume desconectado não cria
// pastas nem arquivos vazios no disco interno.
func TestAddOnOfflineVolumeWritesNothing(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	offline := filepath.Join(f.volRoot, "ExtDisk", "Torrents")
	raw := multiFile(t, "Vazio", map[string]int{"zero.txt": 0, "a.bin": 1024})
	status, added := f.upload(t, raw, offline)
	if status != http.StatusCreated || added.Error == nil || added.Error.Code != model.TorrentErrorVolumeOffline {
		t.Fatalf("esperava 201 com volume_offline, veio %d %+v", status, added.Error)
	}
	if _, err := os.Stat(filepath.Join(f.volRoot, "ExtDisk")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("o motor criou arquivos sob o volume ausente: %v", err)
	}
}

// Item 4: a pasta de dados do Maré não serve de destino.
func TestInternalFoldersRejectedAsDestination(t *testing.T) {
	dataDir := t.TempDir()
	f := newLocalFixture(t, dataDir)
	inside := filepath.Join(dataDir, "torrents")
	status, _ := f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(inside)+`}`)
	if status != http.StatusBadRequest {
		t.Fatalf("PATCH dentro da pasta de dados: esperava 400, veio %d", status)
	}
	status, _ = f.upload(t, multiFile(t, "Dentro", map[string]int{"a.bin": 1024}), otherSpelling(t, dataDir))
	if status != http.StatusBadRequest {
		t.Fatalf("upload na pasta de dados: esperava 400, veio %d", status)
	}
}

// Item 7: atualização sem índice não mexe no arquivo zero.
func TestUpdateFilesRequiresIndex(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	status, added := f.upload(t, multiFile(t, "Idx", map[string]int{"a.bin": 1024, "b.bin": 1024}), "")
	if status != http.StatusCreated {
		t.Fatalf("upload: %d", status)
	}
	for _, body := range []string{`{"files":[{"selected":false}]}`, `{"files":[{"index":null,"priority":"high"}]}`} {
		status, _ := f.do(t, http.MethodPut, "/api/v1/torrents/"+added.InfoHash+"/files", body)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: esperava 400, veio %d", body, status)
		}
	}
	got, err := f.mgr.GetTorrent(added.InfoHash)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range got.Files {
		if !file.Selected || file.Priority != model.FilePriorityNormal {
			t.Fatalf("arquivo %d mudou: %+v", file.Index, file)
		}
	}
}

// Itens 6 e 8: magnet sem infohash utilizável devolve 400 em vez de derrubar
// a conexão.
func TestInvalidMagnetsReturn400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	client := &http.Client{Timeout: 5 * time.Second}
	for _, uri := range []string{
		"magnet:?",
		"magnet:?dn=x",
		"magnet:?tr=http://x",
		"magnet:?xt=urn:btih:0000000000000000000000000000000000000000",
		"magnet:?xt=urn:btmh:12200000000000000000000000000000000000000000000000000000000000000000",
	} {
		req, _ := http.NewRequest(http.MethodPost, f.ts.URL+"/api/v1/torrents/magnet", strings.NewReader(`{"uri":`+jsonString(uri)+`}`))
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s: conexão caiu: %v", uri, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: esperava 400, veio %d", uri, resp.StatusCode)
		}
	}
}

// Item 5: com o destino presente, um .torrent que a biblioteca recusa gravar
// (link para fora do destino) não entra na fila.
func TestUploadRefusedByStorageReturns400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	save := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(save, "Fora")); err != nil {
		t.Fatal(err)
	}
	status, _ := f.upload(t, multiFile(t, "Fora", map[string]int{"a.bin": 1024}), save)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if list := f.mgr.ListTorrents(); len(list) != 0 {
		t.Fatalf("a fila devia continuar vazia: %+v", list)
	}
	// Logo depois do 400, sem outra inclusão no meio: nada no cache nem no
	// state.json. O cliente da biblioteca é conferido no teste do manager.
	if entries, _ := os.ReadDir(filepath.Join(f.dataDir, "torrents")); len(entries) != 0 {
		t.Fatalf("sobrou cache do torrent recusado: %v", entries)
	}
	if err := f.mgr.Close(); err != nil {
		t.Fatal(err)
	}
	ih := infoHashOf(t, multiFile(t, "Fora", map[string]int{"a.bin": 1024}))
	if raw, _ := os.ReadFile(filepath.Join(f.dataDir, "state.json")); strings.Contains(string(raw), ih) {
		t.Fatalf("o torrent recusado ficou no state.json: %s", raw)
	}
}

// Item 2: pedido com Origin ou com Host fora do local é recusado mesmo com o
// token certo.
func TestRejectsBrowserOriginAndForeignHost(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	cases := []func(*http.Request){
		func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		func(r *http.Request) { r.Header["Origin"] = []string{""} },
		func(r *http.Request) { r.Host = "evil.example" },
		func(r *http.Request) { r.Host = "evil.example:1234" },
	}
	for i, mutate := range cases {
		req, _ := http.NewRequest(http.MethodGet, f.ts.URL+"/api/v1/health", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		mutate(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("caso %d: esperava 403, veio %d", i, resp.StatusCode)
		}
	}
	for _, host := range []string{"localhost", "127.0.0.1"} {
		req, _ := http.NewRequest(http.MethodGet, f.ts.URL+"/api/v1/health", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Host = host + ":" + strings.Split(f.ts.Listener.Addr().String(), ":")[1]
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: esperava 200, veio %d", host, resp.StatusCode)
		}
	}
}

// otherSpelling devolve outra grafia da mesma pasta: em maiúsculas quando o
// sistema de arquivos não diferencia (APFS padrão), ou por um link.
func otherSpelling(t *testing.T, p string) string {
	t.Helper()
	upper := strings.ToUpper(p)
	if a, err := os.Stat(p); err == nil {
		if b, err := os.Stat(upper); err == nil && os.SameFile(a, b) {
			return upper
		}
	}
	link := filepath.Join(t.TempDir(), "outra-grafia")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	return link
}

func infoHashOf(t *testing.T, raw []byte) string {
	t.Helper()
	mi, err := metainfo.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return mi.HashInfoBytes().HexString()
}

func jsonString(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// Item 9: alias da pasta de volumes e outra grafia de maiúsculas também
// contam como o volume, e o PATCH não cria nada no disco interno.
func TestOfflineVolumeByAliasOrCase(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	alias := filepath.Join(t.TempDir(), "atalho")
	if err := os.Symlink(f.volRoot, alias); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(alias, "ExtDisk", "Torrents"),
		filepath.Join(otherSpelling(t, f.volRoot), "ExtDisk", "Torrents"),
	} {
		status, _ := f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(p)+`}`)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: esperava 400, veio %d", p, status)
		}
		status, added := f.upload(t, multiFile(t, "Alias", map[string]int{"zero.txt": 0, "a.bin": 1024}), p)
		if status != http.StatusCreated || added.Error == nil || added.Error.Code != model.TorrentErrorVolumeOffline {
			t.Fatalf("%s: esperava 201 com volume_offline, veio %d %+v", p, status, added.Error)
		}
		if _, err := f.mgr.Remove(added.InfoHash, false); err != nil {
			t.Fatal(err)
		}
	}
	if entries, _ := os.ReadDir(f.volRoot); len(entries) != 0 {
		t.Fatalf("o motor criou pastas sob o volume ausente: %v", entries)
	}
}

// Item 10: destino acima da pasta de dados com o torrent no nome dela faria
// os arquivos caírem lá dentro.
func TestDestinationAboveProtectedRootRejected(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "Mare")
	f := newLocalFixture(t, dataDir)
	status, _ := f.upload(t, multiFile(t, "Mare", map[string]int{"state.json": 1024}), parent)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if list := f.mgr.ListTorrents(); len(list) != 0 {
		t.Fatalf("a fila devia continuar vazia: %+v", list)
	}
}

// Item 12: hashes que a biblioteca trata como iguais devolvem 400 e o
// cliente segue respondendo.
func TestCollidingMagnetHashesReturn400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	v2 := "caf1e1c30e81cb361b9ee167c4aa64228a7fa4fa9f6105232b28ad099f3a302e"
	client := &http.Client{Timeout: 5 * time.Second}
	for _, uri := range []string{
		"magnet:?xt=urn:btih:" + v2[:40] + "&xt=urn:btmh:1220" + v2,
		"magnet:?xt=urn:btmh:1220" + strings.Repeat("0", 40) + v2[40:],
	} {
		req, _ := http.NewRequest(http.MethodPost, f.ts.URL+"/api/v1/torrents/magnet", strings.NewReader(`{"uri":`+jsonString(uri)+`}`))
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s: conexão caiu: %v", uri, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: esperava 400, veio %d", uri, resp.StatusCode)
		}
	}
	status, _ := f.do(t, http.MethodPost, "/api/v1/torrents/magnet", `{"uri":"magnet:?xt=urn:btmh:1220`+v2+`","paused":true}`)
	if status != http.StatusCreated {
		t.Fatalf("o cliente devia seguir aceitando magnet válido, veio %d", status)
	}
}

type dropVolumeStorage struct {
	storage.ClientImplCloser
	volDir string
}

func (s *dropVolumeStorage) OpenTorrent(ctx context.Context, info *metainfo.Info, ih metainfo.Hash) (storage.TorrentImpl, error) {
	_ = os.RemoveAll(s.volDir)
	return storage.TorrentImpl{}, &os.PathError{Op: "open", Path: s.volDir, Err: syscall.ENOENT}
}

// Item 13: o disco sai entre a conferência e a abertura. A inclusão fica na
// fila com o erro, para retomar quando o disco voltar.
func TestDestinationLostDuringOpenKeepsEntry(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	volRoot := t.TempDir()
	volDir := filepath.Join(volRoot, "ExtDisk")
	save := filepath.Join(volDir, "Torrents")
	if err := os.MkdirAll(save, 0o755); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewWithOptions(t.TempDir(), manager.Options{
		UseIncompletePath: new(false),
		DefaultSavePath:   t.TempDir(),
		VolumesRoot:       volRoot,
		WrapStorage: func(inner storage.ClientImplCloser) storage.ClientImplCloser {
			return &dropVolumeStorage{ClientImplCloser: inner, volDir: volDir}
		},
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	added, err := mgr.AddTorrentBytes(multiFile(t, "Cai", map[string]int{"a.bin": 1024}), save, true)
	if err != nil {
		t.Fatalf("esperava a inclusão na fila com erro, veio %v", err)
	}
	if added.Error == nil || added.Error.Code != model.TorrentErrorVolumeOffline {
		t.Fatalf("esperava volume_offline, veio %+v", added.Error)
	}
}

// Terceira leitura, item 9: destino acima da raiz dos volumes, com o torrent
// caindo dentro de um volume ausente. A conferência é por arquivo.
func TestFileUnderOfflineVolumeFromDestinationAbove(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	parent := filepath.Dir(f.volRoot)
	raw := multiFile(t, filepath.Base(f.volRoot), map[string]int{filepath.Join("ExtDisk", "zero.txt"): 0, filepath.Join("ExtDisk", "a.bin"): 1024})
	status, added := f.upload(t, raw, parent)
	if status != http.StatusCreated || added.Error == nil || added.Error.Code != model.TorrentErrorVolumeOffline {
		t.Fatalf("esperava 201 com volume_offline, veio %d %+v", status, added.Error)
	}
	if entries, _ := os.ReadDir(f.volRoot); len(entries) != 0 {
		t.Fatalf("o motor criou arquivos sob o volume ausente: %v", entries)
	}
}

// Terceira leitura, item 10: o parcial que o storage abriria para escrita é
// um link para um arquivo da pasta de dados, dentro do mesmo destino amplo.
func TestPartLinkIntoProtectedRootRejected(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "Mare")
	f := newLocalFixture(t, dataDir)
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dataDir, "alvo.bin")
	if err := os.WriteFile(target, []byte("dado do Maré"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}
	status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), parent)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "dado do Maré" {
		t.Fatalf("o arquivo protegido mudou: %q", raw)
	}
}

// Quarta leitura, item 10: nome longo demais para o sistema de arquivos é
// recusa permanente (400), e não uma inclusão presa na fila.
func TestNameTooLongReturns400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	status, _ := f.upload(t, multiFile(t, strings.Repeat("n", 300), map[string]int{"a.bin": 1024}), t.TempDir())
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if list := f.mgr.ListTorrents(); len(list) != 0 {
		t.Fatalf("a fila devia continuar vazia: %+v", list)
	}
}

// Quarta leitura, item 13: durante a pausa o parcial vira link para um
// arquivo da pasta de dados; retomar confere de novo e não grava lá.
func TestResumeRechecksOpenedStorage(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "Mare")
	f := newLocalFixture(t, dataDir)
	status, added := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), parent)
	if status != http.StatusCreated || added.Error != nil {
		t.Fatalf("upload: %d %+v", status, added.Error)
	}
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dataDir, "alvo.bin")
	if err := os.WriteFile(target, []byte("do Maré"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}
	status, raw := f.do(t, http.MethodPost, "/api/v1/torrents/"+added.InfoHash+"/resume", "")
	if status != http.StatusOK {
		t.Fatalf("resume: %d %s", status, raw)
	}
	var resumed model.Torrent
	if err := json.Unmarshal(raw, &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.Error == nil || !strings.Contains(resumed.Error.Message, "do próprio Maré") {
		t.Fatalf("esperava o erro da pasta protegida, veio %+v", resumed.Error)
	}
}

// Quarta leitura, item 13: um parcial que é link físico para um arquivo da
// pasta de dados é recusado na inclusão.
func TestPartHardLinkToProtectedFileRejected(t *testing.T) {
	parent := t.TempDir()
	dataDir := filepath.Join(parent, "Mare")
	f := newLocalFixture(t, dataDir)
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dataDir, "alvo.bin")
	if err := os.WriteFile(target, []byte("do Maré"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}
	status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), parent)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "do Maré" {
		t.Fatalf("o arquivo protegido mudou: %q", raw)
	}
}

// Quinta leitura: durante a pausa o parcial vira link para uma pasta fora do
// destino (sem ser a pasta de dados); retomar recusa e não grava lá.
func TestResumeRefusesLinkOutsideDestination(t *testing.T) {
	parent := t.TempDir()
	f := newLocalFixture(t, t.TempDir())
	status, added := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), parent)
	if status != http.StatusCreated || added.Error != nil {
		t.Fatalf("upload: %d %+v", status, added.Error)
	}
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "pessoal.txt")
	if err := os.WriteFile(outside, []byte("pessoal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}
	status, raw := f.do(t, http.MethodPost, "/api/v1/torrents/"+added.InfoHash+"/resume", "")
	if status != http.StatusOK {
		t.Fatalf("resume: %d %s", status, raw)
	}
	var resumed model.Torrent
	if err := json.Unmarshal(raw, &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.Error == nil {
		t.Fatalf("esperava erro ao retomar com link para fora do destino")
	}
	time.Sleep(300 * time.Millisecond)
	if got, _ := os.ReadFile(outside); string(got) != "pessoal" {
		t.Fatalf("o arquivo de fora mudou: %q", got)
	}
}

// Quinta leitura: um parcial que é link físico para um arquivo pessoal fora
// da pasta de dados é recusado, porque o motor não acha todos os nomes de um
// inode.
func TestPartHardLinkToPersonalFileRejected(t *testing.T) {
	parent := t.TempDir()
	f := newLocalFixture(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join(parent, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	personal := filepath.Join(t.TempDir(), "pessoal.txt")
	if err := os.WriteFile(personal, []byte("pessoal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(personal, filepath.Join(parent, "Album", "a.bin.part")); err != nil {
		t.Fatal(err)
	}
	status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), parent)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if raw, _ := os.ReadFile(personal); string(raw) != "pessoal" {
		t.Fatalf("o arquivo pessoal mudou: %q", raw)
	}
}

// Quinta leitura: um destino com uma parte de nome longo demais é recusado
// com 400, sem ficar na fila esperando um disco.
func TestSavePathNameTooLongReturns400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	savePath := filepath.Join(t.TempDir(), strings.Repeat("d", 300))
	status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), savePath)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d", status)
	}
	if list := f.mgr.ListTorrents(); len(list) != 0 {
		t.Fatalf("a fila devia continuar vazia: %+v", list)
	}
}

// Sexta leitura: o destino padrão que virou laço de links e o destino
// explícito com um arquivo no lugar de uma pasta do caminho dão 400, sem
// ficar na fila esperando um disco.
func TestPermanentDestinationErrorsReturn400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	loop := filepath.Join(t.TempDir(), "padrao")
	if err := os.Mkdir(loop, 0o755); err != nil {
		t.Fatal(err)
	}
	if status, raw := f.do(t, http.MethodPatch, "/api/v1/settings", `{"defaultSavePath":`+jsonString(loop)+`}`); status != http.StatusOK {
		t.Fatalf("settings: %d %s", status, raw)
	}
	if err := os.Remove(loop); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), ""); status != http.StatusBadRequest {
		t.Fatalf("destino padrão em laço: esperava 400, veio %d", status)
	}

	file := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), filepath.Join(file, "sub")); status != http.StatusBadRequest {
		t.Fatalf("arquivo no lugar de pasta: esperava 400, veio %d", status)
	}
	if list := f.mgr.ListTorrents(); len(list) != 0 {
		t.Fatalf("a fila devia continuar vazia: %+v", list)
	}
}

func TestInvalidVolumeEntryReturns400(t *testing.T) {
	f := newLocalFixture(t, t.TempDir())
	link := filepath.Join(f.volRoot, "Laco")
	if err := os.Symlink(link, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(f.volRoot, "Arquivo")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{link, file} {
		t.Run(filepath.Base(entry), func(t *testing.T) {
			status, _ := f.upload(t, multiFile(t, "Album", map[string]int{"a.bin": 1024}), filepath.Join(entry, "destino"))
			if status != http.StatusBadRequest {
				t.Fatalf("esperava 400, veio %d", status)
			}
			if list := f.mgr.ListTorrents(); len(list) != 0 {
				t.Fatalf("a fila devia continuar vazia: %+v", list)
			}
		})
	}
}
