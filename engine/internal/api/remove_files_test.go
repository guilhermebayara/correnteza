package api_test

import (
	"bytes"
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

	"correnteza/engine/internal/api"
	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

// Com o disco desconectado, DELETE com deleteFiles=true responde 409
// files_unreachable e o torrent continua no state.json.
func TestDeleteWithFilesOfflineReturns409AndKeepsState(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	dataDir := t.TempDir()
	volRoot := t.TempDir()
	volDir := filepath.Join(volRoot, "ExtDisk")
	volSave := filepath.Join(volDir, "Torrents")
	if err := os.MkdirAll(volSave, 0o755); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{DefaultSavePath: t.TempDir(), VolumesRoot: volRoot}, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.NewHandler(mgr, testToken, logger))
	defer ts.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "a.torrent")
	_, _ = fw.Write(buildSyntheticTorrent(t, "Offline", []string{"a.bin"}))
	_ = mw.WriteField("savePath", volSave)
	_ = mw.WriteField("paused", "true")
	_ = mw.Close()
	resp := authedRequest(t, http.MethodPost, ts.URL+"/api/v1/torrents/file", &body, mw.FormDataContentType())
	var added model.Torrent
	_ = json.NewDecoder(resp.Body).Decode(&added)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: status %d", resp.StatusCode)
	}

	if err := os.RemoveAll(volDir); err != nil {
		t.Fatal(err)
	}
	resp = authedRequest(t, http.MethodDelete, ts.URL+"/api/v1/torrents/"+added.InfoHash+"?deleteFiles=true", nil, "")
	var errBody model.ErrorResponse
	_ = json.NewDecoder(resp.Body).Decode(&errBody)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || errBody.Error != "files_unreachable" || errBody.Message == "" {
		t.Fatalf("esperava 409 files_unreachable com mensagem, veio %d %+v", resp.StatusCode, errBody)
	}

	if err := mgr.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), added.InfoHash) {
		t.Fatalf("o torrent devia continuar no state.json: %s", raw)
	}
}
