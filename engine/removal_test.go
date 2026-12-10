package main

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"correnteza/engine/internal/model"
)

func TestSuccessfulDeleteSurvivesAbruptExit(t *testing.T) {
	const payloadSize = 128 << 10
	const pieceSize = 16 << 10
	payload := bytes.Repeat([]byte("cor8"), payloadSize/4)
	webSeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "payload.bin", time.Time{}, bytes.NewReader(payload))
	}))
	defer webSeed.Close()

	info := metainfo.Info{Name: "payload.bin", PieceLength: pieceSize, Length: payloadSize}
	for start := 0; start < len(payload); start += pieceSize {
		hash := sha1.Sum(payload[start : start+pieceSize])
		info.Pieces = append(info.Pieces, hash[:]...)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	meta := metainfo.MetaInfo{InfoBytes: infoBytes, UrlList: []string{webSeed.URL + "/payload.bin"}}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "payload.torrent")
	if err != nil {
		t.Fatal(err)
	}
	if err := meta.Write(part); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	bin := buildTestEngine(t)
	dataDir, saveDir := t.TempDir(), t.TempDir()
	const token = "cor8-ephemeral-fixture"
	start := func() (*exec.Cmd, string) {
		cmd := exec.Command(bin, "--port", "0", "--listen-port", "0",
			"--data-dir", dataDir, "--default-save-path", saveDir)
		cmd.Stdin = strings.NewReader(token + "\n")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		var ready struct {
			Port int
		}
		if err := json.NewDecoder(bufio.NewReader(stdout)).Decode(&ready); err != nil || ready.Port <= 0 {
			t.Fatalf("protocolo de inicialização: %v", err)
		}
		return cmd, fmt.Sprintf("http://127.0.0.1:%d/api/v1", ready.Port)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	request := func(method, url string, body io.Reader, want int, dst any) {
		t.Helper()
		req, err := http.NewRequest(method, url, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if method == http.MethodPatch {
			req.Header.Set("Content-Type", "application/json")
		} else if body != nil {
			req.Header.Set("Content-Type", writer.FormDataContentType())
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s %s: HTTP %d, esperado %d", method, url, res.StatusCode, want)
		}
		if dst != nil {
			if err := json.NewDecoder(res.Body).Decode(dst); err != nil {
				t.Fatal(err)
			}
		}
	}

	cmd, api := start()
	request(http.MethodPatch, api+"/settings", strings.NewReader(`{"useIncompletePath":false}`), http.StatusOK, nil)
	var added model.Torrent
	request(http.MethodPost, api+"/torrents/file", &body, http.StatusCreated, &added)
	torrentURL := api + "/torrents/" + added.InfoHash
	for until := time.Now().Add(5 * time.Second); ; {
		request(http.MethodGet, torrentURL, nil, http.StatusOK, &added)
		if added.ReceivedBytes == payloadSize {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("o motor recebeu %d de %d bytes", added.ReceivedBytes, payloadSize)
		}
		time.Sleep(15 * time.Millisecond)
	}
	// Aguarde a inclusão persistida para testar a janela entre DELETE e o debounce.
	for until := time.Now().Add(2 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dataDir, "state.json")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("a fila inicial não foi persistida")
		}
		time.Sleep(10 * time.Millisecond)
	}
	request(http.MethodDelete, torrentURL+"?deleteFiles=false", nil, http.StatusOK, nil)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	_, restarted := start()
	var stats model.StatsResponse
	request(http.MethodGet, restarted+"/stats", nil, http.StatusOK, &stats)
	if stats.LifetimeReceivedBytes != payloadSize {
		t.Fatalf("total recebido após SIGKILL: %d, esperado %d", stats.LifetimeReceivedBytes, payloadSize)
	}
	request(http.MethodGet, restarted+"/torrents/"+added.InfoHash, nil, http.StatusNotFound, nil)
}
