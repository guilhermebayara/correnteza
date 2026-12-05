package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"correnteza/engine/internal/model"
)

func TestStdinEOFWithClosedStderrSavesState(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "correnteza-engine")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	dataDir := t.TempDir()
	saveDir := t.TempDir()
	token := "eof-test-token"

	cmd := exec.Command(
		binPath,
		"--port", "0",
		"--listen-port", "0",
		"--exit-on-stdin-eof",
		"--token", token,
		"--data-dir", dataDir,
		"--default-save-path", saveDir,
	)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	cmd.Stderr = errWrite

	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start: %v", err)
	}
	_ = errWrite.Close()

	// Read ready event
	scanner := bufio.NewScanner(stdoutPipe)
	if !scanner.Scan() {
		t.Fatalf("failed reading ready line: %v", scanner.Err())
	}
	var ready struct {
		Event string `json:"event"`
		Port  int    `json:"port"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &ready); err != nil || ready.Event != "ready" || ready.Port <= 0 {
		t.Fatalf("unexpected ready payload %q: %v", scanner.Text(), err)
	}

	// Break stderr before triggering EOF shutdown (simulates parent app crash)
	_ = errRead.Close()

	// Add a magnet torrent (unpaused) and wait >350ms so initial state.json is written
	addBody, _ := json.Marshal(model.AddMagnetRequest{
		URI:    "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=eof-crash-test",
		Paused: false,
	})
	addReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/v1/torrents/magnet", ready.Port), bytes.NewReader(addBody))
	addReq.Header.Set("Authorization", "Bearer "+token)
	addReq.Header.Set("Content-Type", "application/json")
	addResp, err := http.DefaultClient.Do(addReq)
	if err != nil {
		t.Fatalf("POST magnet: %v", err)
	}
	var added model.Torrent
	_ = json.NewDecoder(addResp.Body).Decode(&added)
	addResp.Body.Close()

	time.Sleep(400 * time.Millisecond)

	// Pause and immediately close stdin (< 50ms, inside the 300ms debounce window)
	pauseReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/v1/torrents/%s/pause", ready.Port, added.InfoHash), nil)
	pauseReq.Header.Set("Authorization", "Bearer "+token)
	pauseResp, err := http.DefaultClient.Do(pauseReq)
	if err != nil {
		t.Fatalf("POST pause: %v", err)
	}
	pauseResp.Body.Close()

	_ = stdinPipe.Close()

	if err := cmd.Wait(); err != nil {
		t.Fatalf("engine exited with error after broken stderr + stdin EOF: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dataDir, "state.json.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected no leftover state.json.tmp, stat err=%v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dataDir, "state.json"))
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	var state model.PersistedState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("unmarshal state.json: %v", err)
	}
	if len(state.Torrents) != 1 || !state.Torrents[0].Paused {
		t.Fatalf("expected 1 paused torrent persisted on EOF, got %+v", state.Torrents)
	}
}
