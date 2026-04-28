package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	_ "net/http/pprof"
	"strconv"
	"strings"
	"time"

	"local-feed-api/internal/feed"
	"local-feed-api/internal/metrics"
)

type Server struct {
	service feed.Service
	metrics *metrics.Recorder
	mux     *http.ServeMux
}

type feedResponse struct {
	Variant string `json:"variant"`
	UserID  int64  `json:"user_id"`
	Count   int    `json:"count"`
	Events  any    `json:"events"`
}

type eventRequest struct {
	UserID int64  `json:"user_id"`
	Body   string `json:"body"`
}

func New(service feed.Service, recorder *metrics.Recorder) *Server {
	server := &Server{
		service: service,
		metrics: recorder,
		mux:     http.NewServeMux(),
	}
	server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.withMetrics(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /feed/{user_id}", s.handleFeed)
	s.mux.HandleFunc("POST /events", s.handlePostEvent)
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)
	s.mux.Handle("/debug/pprof/", http.DefaultServeMux)
}

func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePositiveInt(r.PathValue("user_id"), "user_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = parsePositiveInt(raw, "limit")
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	if limit > 500 {
		writeError(w, http.StatusBadRequest, errors.New("limit must be <= 500"))
		return
	}

	events, err := s.service.GetFeed(r.Context(), int64(userID), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, feedResponse{
		Variant: s.service.Name(),
		UserID:  int64(userID),
		Count:   len(events),
		Events:  events,
	})
}

func (s *Server) handlePostEvent(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req eventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	event, err := s.service.AddEvent(r.Context(), req.UserID, req.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusCreated, event)
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"metrics": s.metrics.Snapshot(),
		"service": s.service.Stats(),
	})
}

func (s *Server) withMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.metrics.ObserveRequest(time.Since(start), recorder.status >= 500)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func parsePositiveInt(raw, name string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return 0, errors.New(name + " must be a positive integer")
	}
	return value, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
