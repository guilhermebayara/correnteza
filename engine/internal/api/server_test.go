package api_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"correnteza/engine/internal/api"
	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

const testToken = "super-secret-test-token"

func newTestServer(t *testing.T, dataDir string) (*manager.Manager, *httptest.Server) {
	t.Helper()
	logger := log.New(io.Discard, "", 0)
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{DefaultSavePath: t.TempDir()}, logger)
	if err != nil {
		t.Fatalf("manager.New failed: %v", err)
	}
	ts := httptest.NewServer(api.NewHandler(mgr, testToken, logger))
	return mgr, ts
}

func authedRequest(t *testing.T, method, url string, body io.Reader, contentType string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, url, err)
	}
	return resp
}

func TestMinimumRateLimits(t *testing.T) {
	const (
		belowMinimum = `{"downloadLimit":1,"uploadLimit":63999,"lightDownloadLimit":123,"lightUploadLimit":63000}`
		unlimited    = `{"downloadLimit":0,"uploadLimit":0,"lightDownloadLimit":0,"lightUploadLimit":0}`
		minimum      = 64_000
	)
	matches := func(got model.Settings, want int64) bool {
		return got.DownloadLimit == want && got.UploadLimit == want &&
			got.LightDownloadLimit == want && got.LightUploadLimit == want
	}
	request := func(t *testing.T, ts *httptest.Server, method, body string, want int64) {
		t.Helper()
		resp := authedRequest(t, method, ts.URL+"/api/v1/settings", strings.NewReader(body), "application/json")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s settings: status %d", method, resp.StatusCode)
		}
		var got model.Settings
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if !matches(got, want) {
			t.Fatalf("%s settings: esperava os quatro limites em %d, obtive %+v", method, want, got)
		}
	}

	t.Run("PATCH", func(t *testing.T) {
		mgr, ts := newTestServer(t, t.TempDir())
		defer mgr.Close()
		defer ts.Close()
		request(t, ts, http.MethodPatch, belowMinimum, minimum)
		request(t, ts, http.MethodPatch, unlimited, 0)
	})

	t.Run("abertura", func(t *testing.T) {
		for _, tc := range []struct {
			name, state string
			want        int64
		}{
			{name: "abaixo do mínimo", state: belowMinimum, want: minimum},
			{name: "sem limite", state: unlimited, want: 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				statePath := filepath.Join(dir, "state.json")
				if err := os.WriteFile(statePath, []byte(tc.state), 0o600); err != nil {
					t.Fatal(err)
				}
				mgr, ts := newTestServer(t, dir)
				defer mgr.Close()
				defer ts.Close()
				request(t, ts, http.MethodGet, "", tc.want)

				deadline := time.Now().Add(3 * time.Second)
				for {
					raw, err := os.ReadFile(statePath)
					if err != nil {
						t.Fatal(err)
					}
					var persisted model.Settings
					if err := json.Unmarshal(raw, &persisted); err != nil {
						t.Fatal(err)
					}
					if matches(persisted, tc.want) {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("state.json ficou com limites incorretos: %s", raw)
					}
					time.Sleep(15 * time.Millisecond)
				}
			})
		}
	})
}

func buildSyntheticTorrent(t *testing.T, name string, files []string) []byte {
	t.Helper()
	const pieceLen = 16384
	var fileInfos []metainfo.FileInfo
	var totalBytes int64
	for _, f := range files {
		fileInfos = append(fileInfos, metainfo.FileInfo{
			Length: 1024,
			Path:   []string{f},
		})
		totalBytes += 1024
	}
	numPieces := int((totalBytes + pieceLen - 1) / pieceLen)
	if numPieces == 0 {
		numPieces = 1
	}
	pieces := make([]byte, numPieces*sha1.Size)
	info := metainfo.Info{
		Name:        name,
		PieceLength: pieceLen,
		Pieces:      pieces,
		Files:       fileInfos,
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatalf("marshal info: %v", err)
	}
	mi := metainfo.MetaInfo{
		InfoBytes: infoBytes,
	}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatalf("write metainfo: %v", err)
	}
	return buf.Bytes()
}

func TestAuthRejectionAndHealth(t *testing.T) {
	dataDir := t.TempDir()
	mgr, ts := newTestServer(t, dataDir)
	defer ts.Close()
	defer mgr.Close()

	// No token -> 401
	resp, err := http.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// Wrong token -> 401
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/torrents", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET torrents: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", resp.StatusCode)
	}

	// Valid token -> 200
	resp = authedRequest(t, http.MethodGet, ts.URL+"/api/v1/health", nil, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var h model.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if h.Status != "ok" {
		t.Fatalf("expected status ok, got %q", h.Status)
	}

	respStats := authedRequest(t, http.MethodGet, ts.URL+"/api/v1/stats", nil, "")
	defer respStats.Body.Close()
	if respStats.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/stats status = %d", respStats.StatusCode)
	}
	var st model.StatsResponse
	if err := json.NewDecoder(respStats.Body).Decode(&st); err != nil {
		t.Fatalf("decode stats: %v", err)
	}

	respHist := authedRequest(t, http.MethodGet, ts.URL+"/api/v1/speed-history", nil, "")
	defer respHist.Body.Close()
	if respHist.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/speed-history status = %d", respHist.StatusCode)
	}
	var hist model.SpeedHistoryResponse
	if err := json.NewDecoder(respHist.Body).Decode(&hist); err != nil {
		t.Fatalf("decode speed history: %v", err)
	}
	if hist.Samples == nil {
		t.Fatalf("expected non-nil samples array")
	}
}

func TestSettingsAndValidation(t *testing.T) {
	dataDir := t.TempDir()
	mgr, ts := newTestServer(t, dataDir)
	defer ts.Close()
	defer mgr.Close()

	customDir := filepath.Join(t.TempDir(), "custom-downloads")
	body, _ := json.Marshal(model.PatchSettingsRequest{DefaultSavePath: &customDir})
	resp := authedRequest(t, http.MethodPatch, ts.URL+"/api/v1/settings", bytes.NewReader(body), "application/json")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH settings status = %d", resp.StatusCode)
	}
	var settings model.Settings
	if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settings.DefaultSavePath != customDir {
		t.Fatalf("expected %q, got %q", customDir, settings.DefaultSavePath)
	}

	dl := int64(512_000)
	ul := int64(128_000)
	lm := true
	patchBody, _ := json.Marshal(model.PatchSettingsRequest{
		DownloadLimit: &dl,
		UploadLimit:   &ul,
		LightMode:     &lm,
	})
	respLimits := authedRequest(t, http.MethodPatch, ts.URL+"/api/v1/settings", bytes.NewReader(patchBody), "application/json")
	defer respLimits.Body.Close()
	if respLimits.StatusCode != http.StatusOK {
		t.Fatalf("PATCH limits status = %d", respLimits.StatusCode)
	}
	var updatedSettings model.Settings
	if err := json.NewDecoder(respLimits.Body).Decode(&updatedSettings); err != nil {
		t.Fatalf("decode updated settings: %v", err)
	}
	if updatedSettings.DefaultSavePath != customDir || updatedSettings.DownloadLimit != dl || updatedSettings.UploadLimit != ul || !updatedSettings.LightMode {
		t.Fatalf("unexpected partial patch result: %+v", updatedSettings)
	}

	// Invalid magnet -> 400
	badMagnet, _ := json.Marshal(model.AddMagnetRequest{URI: "http://not-a-magnet"})
	respBad := authedRequest(t, http.MethodPost, ts.URL+"/api/v1/torrents/magnet", bytes.NewReader(badMagnet), "application/json")
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid magnet, got %d", respBad.StatusCode)
	}

	// Invalid .torrent upload -> 400
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "bad.torrent")
	_, _ = fw.Write([]byte("not-bencode"))
	mw.Close()
	respBadFile := authedRequest(t, http.MethodPost, ts.URL+"/api/v1/torrents/file", &mp, mw.FormDataContentType())
	respBadFile.Body.Close()
	if respBadFile.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid torrent file, got %d", respBadFile.StatusCode)
	}
}

func TestTorrentLifecyclePersistenceAndSSE(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()

	mgr, ts := newTestServer(t, dataDir)

	torrentBytes := buildSyntheticTorrent(t, "test-bundle", []string{"alpha.bin", "beta.bin"})

	// Upload .torrent via multipart
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "test-bundle.torrent")
	_, _ = fw.Write(torrentBytes)
	_ = mw.WriteField("savePath", saveDir)
	mw.Close()

	resp := authedRequest(t, http.MethodPost, ts.URL+"/api/v1/torrents/file", &mp, mw.FormDataContentType())
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("POST /torrents/file status=%d body=%s", resp.StatusCode, string(b))
	}
	var added model.Torrent
	if err := json.NewDecoder(resp.Body).Decode(&added); err != nil {
		resp.Body.Close()
		t.Fatalf("decode added torrent: %v", err)
	}
	resp.Body.Close()

	if !added.HasMetadata || len(added.Files) != 2 {
		t.Fatalf("expected metadata with 2 files, got hasMetadata=%v files=%d", added.HasMetadata, len(added.Files))
	}

	// Deselect file index 1 and set priority high on index 0
	selFalse := false
	prioHigh := model.FilePriorityHigh
	filesPayload, _ := json.Marshal(model.UpdateFilesRequest{
		Files: []model.FileSelectionUpdate{
			{Index: model.FileIndex(0), Priority: &prioHigh},
			{Index: model.FileIndex(1), Selected: &selFalse},
		},
	})
	respFiles := authedRequest(t, http.MethodPut, ts.URL+"/api/v1/torrents/"+added.InfoHash+"/files", bytes.NewReader(filesPayload), "application/json")
	if respFiles.StatusCode != http.StatusOK {
		respFiles.Body.Close()
		t.Fatalf("PUT files status=%d", respFiles.StatusCode)
	}
	var updated model.Torrent
	_ = json.NewDecoder(respFiles.Body).Decode(&updated)
	respFiles.Body.Close()
	if updated.Files[1].Selected {
		t.Fatalf("expected file 1 deselected")
	}
	if updated.Files[0].Priority != model.FilePriorityHigh || updated.Files[1].Priority != model.FilePriorityNormal {
		t.Fatalf("unexpected file priorities: %+v", updated.Files)
	}
	if updated.TotalBytes != 1024 {
		t.Fatalf("expected totalBytes 1024 after deselecting file 1, got %d", updated.TotalBytes)
	}

	// Invalid file priority -> 400
	badPrio := model.FilePriority("urgent")
	badFilesPayload, _ := json.Marshal(model.UpdateFilesRequest{
		Files: []model.FileSelectionUpdate{{Index: model.FileIndex(0), Priority: &badPrio}},
	})
	respBadFiles := authedRequest(t, http.MethodPut, ts.URL+"/api/v1/torrents/"+added.InfoHash+"/files", bytes.NewReader(badFilesPayload), "application/json")
	respBadFiles.Body.Close()
	if respBadFiles.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid file priority, got %d", respBadFiles.StatusCode)
	}

	// Pause torrent
	respPause := authedRequest(t, http.MethodPost, ts.URL+"/api/v1/torrents/"+added.InfoHash+"/pause", nil, "")
	if respPause.StatusCode != http.StatusOK {
		respPause.Body.Close()
		t.Fatalf("pause status=%d", respPause.StatusCode)
	}
	var paused model.Torrent
	_ = json.NewDecoder(respPause.Body).Decode(&paused)
	respPause.Body.Close()
	if paused.Status != model.StatusPaused {
		t.Fatalf("expected paused status, got %q", paused.Status)
	}

	// Verify SSE emits snapshot immediately
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+testToken)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /events: %v", err)
	}
	reader := bufio.NewReader(sseResp.Body)
	var dataLine string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			dataLine = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	sseResp.Body.Close()
	var snap model.SnapshotEvent
	if err := json.Unmarshal([]byte(dataLine), &snap); err != nil {
		t.Fatalf("unmarshal SSE snapshot: %v", err)
	}
	if len(snap.Torrents) != 1 || snap.Torrents[0].InfoHash != added.InfoHash {
		t.Fatalf("unexpected SSE snapshot torrents: %+v", snap.Torrents)
	}

	// Close engine and verify persistence round-trip
	ts.Close()
	if err := mgr.Close(); err != nil {
		t.Fatalf("mgr.Close: %v", err)
	}

	mgr2, ts2 := newTestServer(t, dataDir)
	defer ts2.Close()
	defer mgr2.Close()

	respList := authedRequest(t, http.MethodGet, ts2.URL+"/api/v1/torrents", nil, "")
	if respList.StatusCode != http.StatusOK {
		respList.Body.Close()
		t.Fatalf("GET /torrents after restart status=%d", respList.StatusCode)
	}
	var list model.TorrentsListResponse
	_ = json.NewDecoder(respList.Body).Decode(&list)
	respList.Body.Close()
	if len(list.Torrents) != 1 {
		t.Fatalf("expected 1 restored torrent, got %d", len(list.Torrents))
	}
	restored := list.Torrents[0]
	if restored.Status != model.StatusPaused {
		t.Fatalf("expected restored paused status, got %q", restored.Status)
	}
	if restored.Files[1].Selected {
		t.Fatalf("expected restored file 1 selection to remain false")
	}

	// Resume
	respResume := authedRequest(t, http.MethodPost, ts2.URL+"/api/v1/torrents/"+added.InfoHash+"/resume", nil, "")
	respResume.Body.Close()
	if respResume.StatusCode != http.StatusOK {
		t.Fatalf("resume status=%d", respResume.StatusCode)
	}

	// Verify endpoint
	respVerify := authedRequest(t, http.MethodPost, ts2.URL+"/api/v1/torrents/"+added.InfoHash+"/verify", nil, "")
	if respVerify.StatusCode != http.StatusOK {
		respVerify.Body.Close()
		t.Fatalf("verify status=%d", respVerify.StatusCode)
	}
	var verifying model.Torrent
	_ = json.NewDecoder(respVerify.Body).Decode(&verifying)
	respVerify.Body.Close()
	if verifying.Status != model.StatusVerifying {
		t.Fatalf("expected status verifying from POST /verify, got %q", verifying.Status)
	}
	respVerifyMissing := authedRequest(t, http.MethodPost, ts2.URL+"/api/v1/torrents/deadbeefdeadbeefdeadbeefdeadbeefdeadbeef/verify", nil, "")
	respVerifyMissing.Body.Close()
	if respVerifyMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown verify, got %d", respVerifyMissing.StatusCode)
	}

	// Um arquivo que aparece no destino depois da abertura, sem peça conferida
	// pelo motor, não é do torrent: apagar com arquivos o deixa no disco. A
	// exclusão do que o motor conferiu está em internal/manager/remove_files_test.go.
	dummyDir := filepath.Join(saveDir, "test-bundle")
	if err := os.MkdirAll(dummyDir, 0o755); err != nil {
		t.Fatalf("mkdir dummyDir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dummyDir, "alpha.bin"), bytes.Repeat([]byte("h"), 1024), 0o644)

	respDel := authedRequest(t, http.MethodDelete, ts2.URL+"/api/v1/torrents/"+added.InfoHash+"?deleteFiles=true", nil, "")
	if respDel.StatusCode != http.StatusOK {
		respDel.Body.Close()
		t.Fatalf("delete status=%d", respDel.StatusCode)
	}
	var delRes model.DeleteTorrentResponse
	_ = json.NewDecoder(respDel.Body).Decode(&delRes)
	respDel.Body.Close()
	if !delRes.Deleted || len(delRes.TrashFiles) != 0 {
		t.Fatalf("expected deleted=true and no trashFiles, got %+v", delRes)
	}
	// O motor pode ter passado o arquivo para alpha.bin.part ao conferir a peça;
	// os dois nomes contam como o mesmo arquivo que devia ficar.
	_, errFinal := os.Stat(filepath.Join(dummyDir, "alpha.bin"))
	_, errPart := os.Stat(filepath.Join(dummyDir, "alpha.bin.part"))
	if errFinal != nil && errPart != nil {
		t.Fatalf("o arquivo sem peça conferida devia ficar: %v / %v", errFinal, errPart)
	}
}

func TestMaximumRateLimits(t *testing.T) {
	const maximum int64 = 1_000_000_000
	fields := []string{"downloadLimit", "uploadLimit", "lightDownloadLimit", "lightUploadLimit"}

	request := func(t *testing.T, ts *httptest.Server, method string, fields map[string]any, status int, dest any) {
		t.Helper()
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		resp := authedRequest(t, method, ts.URL+"/api/v1/settings", bytes.NewReader(body), "application/json")
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s settings: status %d, esperava %d", method, resp.StatusCode, status)
		}
		if err := json.NewDecoder(resp.Body).Decode(dest); err != nil {
			t.Fatal(err)
		}
	}
	matchesMaximum := func(s model.Settings) bool {
		return s.DownloadLimit == maximum && s.UploadLimit == maximum &&
			s.LightDownloadLimit == maximum && s.LightUploadLimit == maximum
	}

	t.Run("PATCH", func(t *testing.T) {
		mgr, ts := newTestServer(t, t.TempDir())
		defer mgr.Close()
		defer ts.Close()
		limits := make(map[string]any)
		for _, field := range fields {
			limits[field] = maximum
		}
		var before model.Settings
		request(t, ts, http.MethodPatch, limits, http.StatusOK, &before)
		if !matchesMaximum(before) {
			t.Fatalf("limites aceitos inesperados: %+v", before)
		}
		for _, field := range fields {
			t.Run(field, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "novo")
				patch := map[string]any{"defaultSavePath": path, "lightMode": !before.LightMode}
				for _, key := range fields {
					patch[key] = int64(64_000)
				}
				patch[field] = maximum + 1
				var failure struct{ Error string }
				request(t, ts, http.MethodPatch, patch, http.StatusBadRequest, &failure)
				if failure.Error != "bad_request" {
					t.Fatalf("código de erro inesperado: %s", failure.Error)
				}
				var after model.Settings
				request(t, ts, http.MethodGet, nil, http.StatusOK, &after)
				if after != before {
					t.Fatalf("o PATCH inválido mudou as configurações de %+v para %+v", before, after)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("PATCH inválido tentou aplicar a pasta de download: %v", err)
				}
			})
		}
	})

	t.Run("abertura", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "state.json")
		saved := make(map[string]int64)
		for _, field := range fields {
			saved[field] = maximum + 1
		}
		raw, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statePath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		mgr, ts := newTestServer(t, dir)
		defer mgr.Close()
		defer ts.Close()
		var restored model.Settings
		request(t, ts, http.MethodGet, nil, http.StatusOK, &restored)
		if !matchesMaximum(restored) {
			t.Fatalf("limites restaurados inesperados: %+v", restored)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			raw, err := os.ReadFile(statePath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted model.Settings
			if err := json.Unmarshal(raw, &persisted); err != nil {
				t.Fatal(err)
			}
			if matchesMaximum(persisted) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("correção não foi gravada: %+v", persisted)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
}

func TestEventsTotalsModeSendsOnlyTheSummedSpeeds(t *testing.T) {
	mgr, ts := newTestServer(t, t.TempDir())
	defer mgr.Close()
	defer ts.Close()

	bad := authedRequest(t, http.MethodGet, ts.URL+"/api/v1/events?mode=qualquer", nil, "")
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("modo desconhecido devia dar 400, veio %d", bad.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?mode=totals", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /events?mode=totals: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mode=totals devia dar 200, veio %d", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	var name, data string
	for data == "" {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE: %v", err)
		}
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
	if name != "totals" {
		t.Fatalf("primeiro evento devia ser totals, veio %q", name)
	}
	var totals model.TotalsEvent
	if err := json.Unmarshal([]byte(data), &totals); err != nil {
		t.Fatalf("unmarshal totals: %v", err)
	}
	if totals != (model.TotalsEvent{}) {
		t.Fatalf("sem transferência o par começa zerado, veio %+v", totals)
	}
}
