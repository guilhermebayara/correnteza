package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"correnteza/engine/internal/api"
	"correnteza/engine/internal/manager"
)

func main() {
	signal.Ignore(syscall.SIGPIPE)

	port := flag.Int("port", 8080, "TCP port to listen on 127.0.0.1 (0 for ephemeral)")
	dataDir := flag.String("data-dir", "./data", "Directory for persistent state and cache")
	defaultSavePath := flag.String("default-save-path", "", "Initial default download folder when no persisted setting exists")
	listenPort := flag.Int("listen-port", 0, "BitTorrent peer listen port (0 for ephemeral)")
	persistListenPort := flag.Bool("persist-listen-port", false, "Persist and reuse a fixed BitTorrent listen port in state.json when --listen-port is 0")
	exitOnStdinEOF := flag.Bool("exit-on-stdin-eof", false, "Exit cleanly when stdin closes (prevents orphan process)")
	flag.Parse()

	// Send all diagnostic logs to stderr so stdout stays strictly reserved
	// for the single-line JSON readiness event.
	logger := log.New(os.Stderr, "[mare-engine] ", log.LstdFlags)

	if *port < 0 || *port > 65535 {
		logger.Printf("error: invalid --port %d", *port)
		os.Exit(2)
	}
	if *listenPort < 0 || *listenPort > 65535 {
		logger.Printf("error: invalid --listen-port %d", *listenPort)
		os.Exit(2)
	}

	const maxTokenBytes = 256
	stdin := bufio.NewReaderSize(os.Stdin, maxTokenBytes+1) // Inclui espaço para o LF.
	tokenLine, err := stdin.ReadSlice('\n')
	switch {
	case errors.Is(err, bufio.ErrBufferFull):
		logger.Println("erro: o token em stdin excede 256 bytes")
		os.Exit(2)
	case err != nil:
		logger.Println("erro: faltou uma linha completa de token em stdin")
		os.Exit(2)
	case len(tokenLine) == 1:
		logger.Println("erro: o token em stdin está vazio")
		os.Exit(2)
	}
	token := string(tokenLine[:len(tokenLine)-1])

	mgr, err := manager.NewWithOptions(*dataDir, manager.Options{
		DefaultSavePath:   *defaultSavePath,
		ListenPort:        *listenPort,
		PersistListenPort: *persistListenPort,
	}, logger)
	if err != nil {
		logger.Printf("error initializing torrent manager: %v", err)
		os.Exit(1)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Printf("error listening on %s: %v", addr, err)
		_ = mgr.Close()
		os.Exit(1)
	}

	boundPort := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           api.NewHandler(mgr, token, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Emit the readiness event on stdout immediately after binding.
	readyEvent := struct {
		Event string `json:"event"`
		Port  int    `json:"port"`
	}{
		Event: "ready",
		Port:  boundPort,
	}
	enc, _ := json.Marshal(readyEvent)
	fmt.Fprintln(os.Stdout, string(enc))
	_ = os.Stdout.Sync()

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	stdinEOFCh := make(chan struct{})
	if *exitOnStdinEOF {
		// Roda sozinho: bloqueia até o EOF mesmo com a janela fechada. Usa o mesmo
		// leitor para consumir os bytes que chegaram junto com a linha do token.
		go func() {
			_, _ = io.Copy(io.Discard, stdin)
			close(stdinEOFCh)
		}()
	}

	var shutdownReason string
	select {
	case sig := <-sigCh:
		shutdownReason = fmt.Sprintf("received signal %s, shutting down...", sig)
	case <-stdinEOFCh:
		shutdownReason = "stdin closed (EOF), shutting down..."
	case serveErr := <-errCh:
		if serveErr != nil {
			shutdownReason = fmt.Sprintf("http server error: %v", serveErr)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mgr.StopSSE()
	shutdownErr := srv.Shutdown(ctx)
	closeErr := mgr.Close()

	if shutdownReason != "" {
		logger.Println(shutdownReason)
	}
	if shutdownErr != nil {
		logger.Printf("http shutdown error: %v", shutdownErr)
	}
	if closeErr != nil {
		logger.Printf("manager close error: %v", closeErr)
	}
}
