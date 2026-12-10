package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"correnteza/engine/internal/model"
)

func buildTestEngine(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "mare-engine")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}
	return binPath
}

func TestRejectsInvalidStdinToken(t *testing.T) {
	binPath := buildTestEngine(t)
	const partialToken = "fixture-sem-lf"
	longToken := strings.Repeat("x", 257)
	for _, tt := range []struct {
		name  string
		input string
		want  string
	}{
		{"linha vazia", "\n", "está vazio"},
		{"linha longa", longToken + "\n", "excede 256 bytes"},
		{"stdin fechado", "", "faltou uma linha completa"},
		{"linha sem LF", partialToken, "faltou uma linha completa"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binPath, "--port", "0", "--data-dir", t.TempDir())
			cmd.Stdin = strings.NewReader(tt.input)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
				t.Fatalf("esperava saída com status 2, recebeu %v", err)
			}
			if len(stdout) != 0 || !strings.Contains(stderr.String(), tt.want) {
				t.Fatal("esperava diagnóstico em stderr e nenhum evento de prontidão")
			}
			if strings.Contains(stderr.String(), partialToken) || strings.Contains(stderr.String(), longToken) {
				t.Fatal("o diagnóstico expôs o token")
			}
		})
	}
}

func TestStdinEOFWithClosedStderrSavesState(t *testing.T) {
	binPath := buildTestEngine(t)
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	token := strings.Repeat("x", 256)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		binPath,
		"--port", "0",
		"--listen-port", "0",
		"--exit-on-stdin-eof",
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
	defer errRead.Close()
	defer errWrite.Close()
	cmd.Stderr = errWrite

	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start: %v", err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	_ = errWrite.Close()
	if _, err := io.WriteString(stdinPipe, token+"\nresto do stdin"); err != nil {
		t.Fatalf("escrita em stdin: %v", err)
	}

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
	client := &http.Client{Timeout: 2 * time.Second}
	healthReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", ready.Port), nil)
	healthReq.Header.Set("Authorization", "Bearer "+token)
	healthResp, err := client.Do(healthReq)
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("GET health: HTTP %d, esperado 200", healthResp.StatusCode)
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
	addResp, err := client.Do(addReq)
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
	pauseResp, err := client.Do(pauseReq)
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
