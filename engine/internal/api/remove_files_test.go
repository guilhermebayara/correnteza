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
	mgr, err := manager.NewWithOptions(dataDir, manager.Options{UseIncompletePath: new(false), DefaultSavePath: t.TempDir(), VolumesRoot: volRoot}, logger)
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

func TestDeleteWithFilesInaccessibleLinkTargetKeepsTorrent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root a permissão não bloqueia a consulta")
	}
	for _, tc := range []struct {
		name, file    string
		useIncomplete bool
	}{
		{"direto/a.bin", "a.bin", false},
		{"direto/a.bin.part", "a.bin.part", false},
		{"incompletos/a.bin", "a.bin", true},
		{"incompletos/a.bin.part", "a.bin.part", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mgr, ts := newTestServer(t, t.TempDir())
			defer mgr.Close()
			defer ts.Close()
			if _, err := mgr.UpdateSettings(model.PatchSettingsRequest{UseIncompletePath: &tc.useIncomplete}); err != nil {
				t.Fatal(err)
			}
			save := t.TempDir()
			added, err := mgr.AddTorrentBytes(buildSyntheticTorrent(t, "Album", []string{"a.bin"}), save, true)
			if err != nil {
				t.Fatal(err)
			}
			wantPath := save
			if tc.useIncomplete {
				if added.DownloadPath == "" || added.DownloadPath == save {
					t.Fatalf("esperava uma pasta de incompletos própria, veio %q", added.DownloadPath)
				}
				wantPath = added.DownloadPath
			} else if added.DownloadPath != "" {
				t.Fatalf("download direto com downloadPath %q", added.DownloadPath)
			}
			if added.LastKnownPath != wantPath {
				t.Fatalf("lastKnownPath = %q, esperado %q", added.LastKnownPath, wantPath)
			}
			folder := filepath.Join(added.LastKnownPath, "Album")
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatal(err)
			}
			targetDir := t.TempDir()
			target := filepath.Join(targetDir, "alvo")
			if err := os.WriteFile(target, []byte("dados"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(folder, tc.file)); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(targetDir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(targetDir, 0o700) })

			resp := authedRequest(t, http.MethodDelete, ts.URL+"/api/v1/torrents/"+added.InfoHash+"?deleteFiles=true", nil, "")
			defer resp.Body.Close()
			var body model.ErrorResponse
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusConflict || body.Error != "files_unreachable" {
				t.Fatalf("esperava 409 files_unreachable, veio %d %+v", resp.StatusCode, body)
			}
			if _, err := mgr.GetTorrent(added.InfoHash); err != nil {
				t.Fatalf("o torrent devia continuar na fila: %v", err)
			}
		})
	}
}
