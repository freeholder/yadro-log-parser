package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"yadro-log-parser/internal/parser"
	"yadro-log-parser/internal/storage"
)

type Server struct {
	parser parser.Parser
	store  storage.Store
	logger *slog.Logger
	mux    *http.ServeMux
}

type parseRequest struct {
	Path string `json:"path"`
}

type parseResponse struct {
	LogID int64 `json:"log_id"`
}

type errorResponse struct {
	Error string `json:"error"`
	LogID int64  `json:"log_id,omitempty"`
}

func New(parser parser.Parser, store storage.Store, logger *slog.Logger) *Server {
	server := &Server{
		parser: parser,
		store:  store,
		logger: logger,
		mux:    http.NewServeMux(),
	}
	server.routes()
	return server
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.logRequest(s.mux).ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /api/v1/parse/", s.handleParse)
	s.mux.HandleFunc("POST /api/v1/parse", s.handleParse)
	s.mux.HandleFunc("GET /api/v1/topology/", s.handleTopology)
	s.mux.HandleFunc("GET /api/v1/node/", s.handleNode)
	s.mux.HandleFunc("GET /api/v1/port/", s.handlePorts)
	s.mux.HandleFunc("GET /api/v1/log/", s.handleLog)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	var req parseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	start := time.Now()
	parsed, fullPath, err := s.parser.ParsePath(r.Context(), req.Path)
	duration := time.Since(start)
	if err != nil {
		failedPath := fullPath
		if failedPath == "" {
			failedPath = req.Path
		}
		logID, saveErr := s.store.SaveFailedLog(r.Context(), failedPath, err.Error(), duration)
		if saveErr != nil {
			s.logger.Error("save failed log", "error", saveErr, "parse_error", err)
			writeError(w, http.StatusInternalServerError, saveErr.Error())
			return
		}
		s.logger.Warn("parse failed", "path", failedPath, "log_id", logID, "duration_ms", duration.Milliseconds(), "error", err)
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error(), LogID: logID})
		return
	}

	logID, err := s.store.SaveParsedLog(r.Context(), fullPath, parsed, duration)
	if err != nil {
		s.logger.Error("save parsed log", "path", fullPath, "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.logger.Info("parse completed", "path", fullPath, "log_id", logID, "duration_ms", duration.Milliseconds(), "nodes", len(parsed.Nodes), "ports", len(parsed.Ports))
	writeJSON(w, http.StatusCreated, parseResponse{LogID: logID})
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	id, ok := idFromPath(w, r.URL.Path, "/api/v1/topology/")
	if !ok {
		return
	}
	topology, err := s.store.GetTopology(r.Context(), id)
	if err != nil {
		s.writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, topology)
}

func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	id, ok := idFromPath(w, r.URL.Path, "/api/v1/node/")
	if !ok {
		return
	}
	node, err := s.store.GetNode(r.Context(), id)
	if err != nil {
		s.writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handlePorts(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := idFromPath(w, r.URL.Path, "/api/v1/port/")
	if !ok {
		return
	}
	ports, err := s.store.GetPortsByNode(r.Context(), nodeID)
	if err != nil {
		s.writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id": nodeID,
		"ports":   ports,
	})
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	id, ok := idFromPath(w, r.URL.Path, "/api/v1/log/")
	if !ok {
		return
	}
	meta, err := s.store.GetLog(r.Context(), id)
	if err != nil {
		s.writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) writeStorageError(w http.ResponseWriter, err error) {
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.logger.Error("storage error", "error", err)
	writeError(w, http.StatusInternalServerError, err.Error())
}

func idFromPath(w http.ResponseWriter, path, prefix string) (int64, bool) {
	value := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	if value == "" || strings.Contains(value, "/") {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (s *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote_addr", r.RemoteAddr,
		)
	})
}
