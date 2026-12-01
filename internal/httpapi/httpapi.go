// Package httpapi serves buildscope's JSON API (and, from stage 3, its
// server-rendered UI) over net/http.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/TanSayHuan1999/buildscope/internal/classify"
	"github.com/TanSayHuan1999/buildscope/internal/store"
	"github.com/TanSayHuan1999/buildscope/internal/syncer"
)

// Server is the buildscope HTTP server.
type Server struct {
	Store  store.Store
	Syncer *syncer.Syncer // nil disables POST /api/sync
	Repos  []string       // configured "owner/name" list for sync-all
}

// Routes returns the HTTP handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/repos", s.handleListRepos)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/runs", s.handleListRuns)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/flaky", s.handleFlaky)
	mux.HandleFunc("GET /api/runs/{id}", s.handleGetRun)
	mux.HandleFunc("POST /api/sync", s.handleSync)
	s.registerUI(mux)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.Store.ListRepos(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if repos == nil {
		repos = []store.Repo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetRepo(r.Context(), r.PathValue("owner"), r.PathValue("name"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "repo not tracked")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := s.Store.ListRuns(r.Context(), repo.ID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []store.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "runs": runs})
}

// runResponse is the drill-down payload: the run, and for one attempt its
// jobs with steps and classifications.
type runResponse struct {
	Run  store.Run     `json:"run"`
	Jobs []jobResponse `json:"jobs"`
}

type jobResponse struct {
	store.Job
	Classification *store.Classification `json:"classification,omitempty"`
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "run id must be a number")
		return
	}
	run, err := s.Store.GetRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "run not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	attempt := run.RunAttempt
	if v := r.URL.Query().Get("attempt"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			attempt = n
		}
	}
	jcs, err := s.Store.ListJobClassifications(r.Context(), run.ID, attempt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := runResponse{Run: run, Jobs: []jobResponse{}}
	for _, jc := range jcs {
		steps, err := s.Store.ListSteps(r.Context(), jc.Job.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		jr := jobResponse{Job: jc.Job, Classification: jc.Classification}
		jr.Steps = steps
		resp.Jobs = append(resp.Jobs, jr)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleFlaky(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetRepo(r.Context(), r.PathValue("owner"), r.PathValue("name"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "repo not tracked")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := classify.FlakyForRepo(r.Context(), s.Store, repo.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if stats == nil {
		stats = []classify.FlakyStat{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "flaky": stats})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if s.Syncer == nil {
		writeErr(w, http.StatusNotImplemented, "sync is not configured on this server")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	results, err := s.Syncer.SyncAll(ctx, s.Repos)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"results": results, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
