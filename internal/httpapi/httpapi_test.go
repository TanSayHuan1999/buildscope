package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/TanSayHuan1999/buildscope/internal/store"
)

func seededServer(t *testing.T) (*Server, store.Run) {
	t.Helper()
	st := store.NewMemoryStore()
	ctx := context.Background()
	repo, err := st.UpsertRepo(ctx, "o", "r", false)
	if err != nil {
		t.Fatal(err)
	}
	run, err := st.UpsertRun(ctx, repo.ID, store.Run{
		GHRunID: 101, WorkflowName: "CI", HeadBranch: "main", HeadSHA: "abc",
		Status: "completed", Conclusion: "failure", RunNumber: 7, RunAttempt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := st.UpsertJob(ctx, run.ID, store.Job{
		GHJobID: 555, RunAttempt: 1, Name: "test", Status: "completed", Conclusion: "failure",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSteps(ctx, job.ID, []store.Step{{Number: 1, Name: "Run tests", Status: "completed", Conclusion: "failure"}}); err != nil {
		t.Fatal(err)
	}
	return &Server{Store: st}, run
}

func get(t *testing.T, srv *Server, path string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: body is not JSON: %v (%s)", path, err, rec.Body.String())
	}
	return rec.Code, body
}

func TestHealthAndRepos(t *testing.T) {
	srv, _ := seededServer(t)
	if code, body := get(t, srv, "/healthz"); code != 200 || body["ok"] != true {
		t.Fatalf("healthz = %d %v", code, body)
	}
	code, body := get(t, srv, "/api/repos")
	if code != 200 {
		t.Fatalf("repos = %d", code)
	}
	repos, _ := body["repos"].([]any)
	if len(repos) != 1 {
		t.Fatalf("repos = %v", body)
	}
}

func TestListRunsAndDrillDown(t *testing.T) {
	srv, run := seededServer(t)
	code, body := get(t, srv, "/api/repos/o/r/runs")
	if code != 200 {
		t.Fatalf("runs = %d (%v)", code, body)
	}
	runs, _ := body["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("runs = %v", body)
	}
	code, body = get(t, srv, "/api/runs/"+strconv.FormatInt(run.ID, 10))
	if code != 200 {
		t.Fatalf("run detail = %d (%v)", code, body)
	}
	jobs, _ := body["jobs"].([]any)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %v", body)
	}
	job, _ := jobs[0].(map[string]any)
	steps, _ := job["steps"].([]any)
	if len(steps) != 1 {
		t.Fatalf("steps = %v", job)
	}
}

func TestNotFound(t *testing.T) {
	srv, _ := seededServer(t)
	if code, _ := get(t, srv, "/api/repos/o/missing/runs"); code != 404 {
		t.Fatalf("missing repo = %d, want 404", code)
	}
	if code, _ := get(t, srv, "/api/runs/9999"); code != 404 {
		t.Fatalf("missing run = %d, want 404", code)
	}
}
