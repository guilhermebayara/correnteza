package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"

	"correnteza/engine/internal/manager"
	"correnteza/engine/internal/model"
)

const maxTorrentFileBytes = 16 << 20 // 16 MiB

// Server exposes the REST and SSE HTTP API for the torrent Manager.
type Server struct {
	mgr    *manager.Manager
	token  string
	logger *log.Logger
}

// NewHandler constructs the authenticated HTTP handler for /api/v1/*.
func NewHandler(mgr *manager.Manager, token string, logger *log.Logger) http.Handler {
	s := &Server{
		mgr:    mgr,
		token:  token,
		logger: logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/stats", s.handleGetStats)
	mux.HandleFunc("GET /api/v1/speed-history", s.handleGetSpeedHistory)
	mux.HandleFunc("GET /api/v1/settings", s.handleGetSettings)
	mux.HandleFunc("PATCH /api/v1/settings", s.handlePatchSettings)
	mux.HandleFunc("GET /api/v1/torrents", s.handleListTorrents)
	mux.HandleFunc("GET /api/v1/torrents/{infoHash}", s.handleGetTorrent)
	mux.HandleFunc("POST /api/v1/torrents/magnet", s.handleAddMagnet)
	mux.HandleFunc("POST /api/v1/torrents/file", s.handleAddFile)
	mux.HandleFunc("POST /api/v1/torrents/{infoHash}/pause", s.handlePause)
	mux.HandleFunc("POST /api/v1/torrents/{infoHash}/resume", s.handleResume)
	mux.HandleFunc("POST /api/v1/torrents/{infoHash}/verify", s.handleVerify)
	mux.HandleFunc("PUT /api/v1/torrents/{infoHash}/files", s.handleUpdateFiles)
	mux.HandleFunc("PUT /api/v1/torrents/{infoHash}/location", s.handleLocation)
	mux.HandleFunc("DELETE /api/v1/torrents/{infoHash}", s.handleDeleteTorrent)
	mux.HandleFunc("GET /api/v1/events", s.handleEvents)

	return s.authMiddleware(mux)
}

// localHostnames são os nomes aceitos no cabeçalho Host. O motor só escuta em
// 127.0.0.1; outro nome indica uma página web chegando por DNS rebinding.
var localHostnames = map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// O app nunca manda Origin; navegador manda. Recusa antes do token
		// para que nenhuma página web use a API, mesmo se o token vazar.
		if _, ok := r.Header["Origin"]; ok {
			writeError(w, http.StatusForbidden, "forbidden", "requests from web pages are not allowed")
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !localHostnames[strings.ToLower(strings.Trim(host, "[]"))] {
			writeError(w, http.StatusForbidden, "forbidden", "unexpected Host header")
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or missing auth token")
			return
		}
		provided := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or missing auth token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, model.HealthResponse{
		Status:  "ok",
		Version: model.EngineVersion,
	})
}

func (s *Server) handleGetStats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.GetStats())
}

func (s *Server) handleGetSpeedHistory(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.GetSpeedHistory())
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.GetSettings())
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var req model.PatchSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	settings, err := s.mgr.UpdateSettings(req)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleListTorrents(w http.ResponseWriter, _ *http.Request) {
	torrents := s.mgr.ListTorrents()
	writeJSON(w, http.StatusOK, model.TorrentsListResponse{
		Torrents: torrents,
	})
}

func (s *Server) handleGetTorrent(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	t, err := s.mgr.GetTorrent(ih)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleAddMagnet(w http.ResponseWriter, r *http.Request) {
	var req model.AddMagnetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	t, err := s.mgr.AddMagnet(req.URI, req.SavePath, req.Paused, manager.AddOptions{
		AwaitSelection: req.AwaitSelection, Sequential: req.Sequential,
	})
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleAddFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTorrentFileBytes+1<<20)
	if err := r.ParseMultipartForm(maxTorrentFileBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid multipart form: %v", err))
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "missing 'file' form field")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxTorrentFileBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "failed reading uploaded file")
		return
	}
	if len(data) > maxTorrentFileBytes {
		writeError(w, http.StatusBadRequest, "bad_request", ".torrent file exceeds 16 MiB limit")
		return
	}

	savePath := r.FormValue("savePath")
	paused := strings.EqualFold(strings.TrimSpace(r.FormValue("paused")), "true")

	await := r.FormValue("awaitSelection")
	if await != "" && await != "true" && await != "false" {
		writeError(w, http.StatusBadRequest, "bad_request", "awaitSelection precisa ser true ou false")
		return
	}
	sequential := r.FormValue("sequential")
	if sequential != "" && sequential != "true" && sequential != "false" {
		writeError(w, http.StatusBadRequest, "bad_request", "sequential precisa ser true ou false")
		return
	}
	t, err := s.mgr.AddTorrentBytes(data, savePath, paused, manager.AddOptions{
		AwaitSelection: await == "true", Sequential: sequential == "true",
	})
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	t, err := s.mgr.Pause(ih)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	t, err := s.mgr.Resume(ih)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	t, err := s.mgr.Verify(ih)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleUpdateFiles(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	var req model.UpdateFilesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	t, err := s.mgr.ConfigureFiles(ih, req)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleDeleteTorrent(w http.ResponseWriter, r *http.Request) {
	ih := r.PathValue("infoHash")
	deleteFiles := strings.EqualFold(r.URL.Query().Get("deleteFiles"), "true")
	res, err := s.mgr.Remove(ih, deleteFiles)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal_error", "streaming unsupported")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "full"
	}
	if mode != "full" && mode != "lifecycle" && mode != "totals" {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid events mode: expected 'full', 'lifecycle' or 'totals'")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	if mode == "totals" {
		ch, unsub := s.mgr.SubscribeTotals()
		defer unsub()
		streamSSE(w, flusher, r, ch)
		return
	}

	if mode == "lifecycle" {
		ch, unsub := s.mgr.SubscribeLifecycle()
		defer unsub()
		streamSSE(w, flusher, r, ch)
		return
	}

	ch, unsub := s.mgr.Subscribe()
	defer unsub()
	streamSSE(w, flusher, r, ch)
}

func streamSSE(w http.ResponseWriter, flusher http.Flusher, r *http.Request, ch <-chan model.SSEEvent) {
	for {
		select {
		case <-r.Context().Done():
			return
		case evt, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(evt.Data)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Name, payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeManagerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, manager.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, manager.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, manager.ErrFilesUnreachable):
		writeError(w, http.StatusConflict, "files_unreachable", err.Error())
	case errors.Is(err, manager.ErrBadRequest),
		errors.Is(err, manager.ErrNoMetadata),
		errors.Is(err, manager.ErrInvalidIndices):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, model.ErrorResponse{
		Error:   code,
		Message: msg,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleLocation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SavePath string `json:"savePath"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	t, err := s.mgr.Location(r.PathValue("infoHash"), req.SavePath)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}
