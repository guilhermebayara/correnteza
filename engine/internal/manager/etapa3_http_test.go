package manager_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"correnteza/engine/internal/api"
	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

func TestEtapa3ContratoHTTP(t *testing.T) {
	data, save := t.TempDir(), t.TempDir()
	m := manager.NewOfflineForTest(t, data, save)
	handler := api.NewHandler(m, "teste", nil)
	call := func(method, path, kind string, body io.Reader, want int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost/api/v1/"+path, body)
		req.Header.Set("Authorization", "Bearer teste")
		req.Header.Set("Content-Type", kind)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, res.Code, res.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var settings model.Settings
	call("GET", "settings", "", nil, 200, &settings)
	if !settings.UseIncompletePath || settings.IncompletePath != filepath.Join(save, "Maré incompletos") {
		t.Fatalf("padrões: %+v", settings)
	}
	patch, err := json.Marshal(map[string]any{"useIncompletePath": false, "incompletePath": data})
	if err != nil {
		t.Fatal(err)
	}
	call("PATCH", "settings", "application/json", bytes.NewReader(patch), 400, nil)
	if !m.GetSettings().UseIncompletePath {
		t.Fatal("PATCH recusado alterou a opção")
	}
	var magnet model.Torrent
	call("POST", "torrents/magnet", "application/json", strings.NewReader(`{"uri":"magnet:?xt=urn:btih:1111111111111111111111111111111111111111","awaitSelection":true}`), 201, &magnet)
	if magnet.Status != model.StatusMetadata || !magnet.AwaitingSelection || magnet.DownloadPath == "" {
		t.Fatalf("magnet: %+v", magnet)
	}
	call("PATCH", "settings", "application/json", strings.NewReader(`{"useIncompletePath":false}`), 200, nil)
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("file", "item.torrent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(buildTestTorrent(t, "item", "", []byte("mare"))); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("awaitSelection", "true"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	var file model.Torrent
	call("POST", "torrents/file", writer.FormDataContentType(), &form, 201, &file)
	if !file.AwaitingSelection || file.DownloadPath != "" || file.Files[0].Selected || file.Status != model.StatusAwaitingSelection {
		t.Fatalf("arquivo: %+v", file)
	}
	path := "torrents/" + file.InfoHash
	call("PUT", path+"/files", "application/json", strings.NewReader(`{"files":[]}`), 200, &file)
	if !file.AwaitingSelection {
		t.Fatal("seleção vazia encerrou a espera")
	}
	call("PUT", path+"/files", "application/json", strings.NewReader(`{"files":[{"index":0,"selected":true}]}`), 200, &file)
	if file.AwaitingSelection || !file.Files[0].Selected {
		t.Fatal("seleção recusada")
	}
	call("PUT", path+"/location", "application/json", strings.NewReader(`{"savePath":""}`), 409, nil)
	moved := filepath.Join(t.TempDir(), "localizado")
	if err = os.Rename(save, moved); err != nil {
		t.Fatal(err)
	}
	call("POST", path+"/resume", "", nil, 200, &file)
	if file.Error == nil || file.Error.Code != model.TorrentErrorMissingFolder {
		t.Fatalf("pasta ausente: %+v", file.Error)
	}
	call("PUT", path+"/location", "application/json", strings.NewReader(`{"savePath":""}`), 400, nil)
	body, err := json.Marshal(map[string]string{"savePath": moved})
	if err != nil {
		t.Fatal(err)
	}
	call("PUT", path+"/location", "application/json", bytes.NewReader(body), 200, &file)
	if file.Status != model.StatusVerifying || file.LastKnownPath != moved {
		t.Fatalf("pasta localizada: %+v", file)
	}
}
