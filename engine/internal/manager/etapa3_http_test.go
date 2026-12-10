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
	call("POST", "torrents/magnet", "application/json", strings.NewReader(`{"uri":"magnet:?xt=urn:btih:1111111111111111111111111111111111111111","awaitSelection":true,"sequential":true}`), 201, &magnet)
	if magnet.Status != model.StatusMetadata || !magnet.AwaitingSelection || !magnet.Sequential || magnet.DownloadPath == "" {
		t.Fatalf("magnet: %+v", magnet)
	}
	magnetTarget := t.TempDir()
	magnetPath := "torrents/" + magnet.InfoHash + "/files"
	downloadPath := magnet.DownloadPath
	magnetBody, err := json.Marshal(map[string]string{"savePath": magnetTarget})
	if err != nil {
		t.Fatal(err)
	}
	call("PUT", magnetPath, "application/json", bytes.NewReader(magnetBody), 200, &magnet)
	if magnet.SavePath != magnetTarget || magnet.DownloadPath != downloadPath || !magnet.AwaitingSelection || !magnet.Sequential {
		t.Fatalf("troca antes dos metadados: %+v", magnet)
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
	if err = writer.WriteField("sequential", "true"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	var file model.Torrent
	call("POST", "torrents/file", writer.FormDataContentType(), &form, 201, &file)
	if !file.AwaitingSelection || !file.Sequential || file.DownloadPath != "" || file.Files[0].Selected || file.Status != model.StatusAwaitingSelection {
		t.Fatalf("arquivo: %+v", file)
	}
	path := "torrents/" + file.InfoHash
	call("PUT", path+"/files", "application/json", strings.NewReader(`{"files":[]}`), 200, &file)
	if !file.AwaitingSelection {
		t.Fatal("seleção vazia encerrou a espera")
	}
	chosen := t.TempDir()
	selection, err := json.Marshal(model.UpdateFilesRequest{
		SavePath: &chosen, Sequential: new(false),
		Files: []model.FileSelectionUpdate{{Index: new(0), Selected: new(true)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	call("PUT", path+"/files", "application/json", bytes.NewReader(selection), 200, &file)
	if file.AwaitingSelection || file.Sequential || file.SavePath != chosen || !file.Files[0].Selected {
		t.Fatal("seleção recusada")
	}
	call("PUT", path+"/files", "application/json", bytes.NewReader(selection), 409, nil)
	call("PUT", path+"/location", "application/json", strings.NewReader(`{"savePath":""}`), 409, nil)
	moved := filepath.Join(t.TempDir(), "localizado")
	if err = os.Rename(chosen, moved); err != nil {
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

func TestSequentialOrderHTTP(t *testing.T) {
	m := manager.NewOfflineForTest(t, t.TempDir(), t.TempDir())
	item, err := m.AddTorrentBytes(buildTestTorrent(t, "item", "", []byte("mare")), "", true,
		manager.AddOptions{AwaitSelection: true, Sequential: true})
	if err != nil {
		t.Fatal(err)
	}
	handler := api.NewHandler(m, "teste", nil)
	put := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("PUT", "http://localhost/api/v1/torrents/"+item.InfoHash+"/files", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer teste")
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	for _, order := range []string{`[0]`, `[]`} {
		if res := put(`{"order":` + order + `}`); res.Code != 200 {
			t.Fatalf("order %s: %d %s", order, res.Code, res.Body)
		}
	}
	for _, order := range []string{`[-1]`, `[1]`, `[0,0]`, `null`, `[null]`} {
		t.Run(order, func(t *testing.T) {
			res := put(`{"order":` + order + `,"sequential":false,"files":[{"index":0,"selected":true}]}`)
			var apiErr model.ErrorResponse
			if err := json.Unmarshal(res.Body.Bytes(), &apiErr); err != nil || res.Code != 400 || apiErr.Error != "bad_request" {
				t.Fatalf("order %s: %d %s", order, res.Code, res.Body)
			}
			got, err := m.GetTorrent(item.InfoHash)
			if err != nil || !got.AwaitingSelection || !got.Sequential || got.Files[0].Selected {
				t.Fatalf("PUT recusado alterou o torrent: %+v, %v", got, err)
			}
		})
	}
}
