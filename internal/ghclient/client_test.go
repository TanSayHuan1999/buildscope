package ghclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/actions/runs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":1,"workflow_runs":[{
			"id": 101, "name": "CI", "path": ".github/workflows/ci.yml",
			"display_title": "Fix the thing", "head_branch": "main",
			"head_sha": "abc123", "event": "push", "status": "completed",
			"conclusion": "failure", "run_number": 7, "run_attempt": 2,
			"html_url": "https://github.com/o/r/actions/runs/101",
			"created_at": "2026-11-30T01:00:00Z", "updated_at": "2026-11-30T01:05:00Z",
			"run_started_at": "2026-11-30T01:00:30Z"}]}`))
	})
	mux.HandleFunc("/repos/o/r/actions/runs/101/attempts/2/jobs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":1,"jobs":[{
			"id": 555, "run_id": 101, "name": "test", "status": "completed",
			"conclusion": "failure", "html_url": "https://github.com/o/r/actions/runs/101/job/555",
			"started_at": "2026-11-30T01:00:35Z", "completed_at": "2026-11-30T01:04:00Z",
			"steps": [{"name": "Run tests", "status": "completed", "conclusion": "failure",
				"number": 3, "started_at": "2026-11-30T01:01:00Z", "completed_at": "2026-11-30T01:03:00Z"}]}]}`))
	})
	mux.HandleFunc("/repos/o/r/actions/jobs/555/logs", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("line one\n--- FAIL: TestThing (0.01s)\nline three\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestListRuns(t *testing.T) {
	c := New("")
	c.BaseURL = testServer(t).URL
	runs, err := c.ListRuns(context.Background(), "o", "r", 30)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("got %d runs, want 1", len(runs))
	}
	r := runs[0]
	if r.ID != 101 || r.Conclusion != "failure" || r.RunAttempt != 2 || r.HeadSHA != "abc123" {
		t.Fatalf("unexpected run: %+v", r)
	}
	if r.CreatedAt.IsZero() || r.RunStartedAt.IsZero() {
		t.Fatalf("timestamps not parsed: %+v", r)
	}
}

func TestListJobsForAttempt(t *testing.T) {
	c := New("")
	c.BaseURL = testServer(t).URL
	jobs, err := c.ListJobsForAttempt(context.Background(), "o", "r", 101, 2)
	if err != nil {
		t.Fatalf("ListJobsForAttempt: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ID != 555 || jobs[0].Conclusion != "failure" {
		t.Fatalf("unexpected jobs: %+v", jobs)
	}
	if len(jobs[0].Steps) != 1 || jobs[0].Steps[0].Name != "Run tests" || jobs[0].Steps[0].Number != 3 {
		t.Fatalf("unexpected steps: %+v", jobs[0].Steps)
	}
}

func TestDownloadJobLog(t *testing.T) {
	c := New("")
	c.BaseURL = testServer(t).URL
	log, err := c.DownloadJobLog(context.Background(), "o", "r", 555)
	if err != nil {
		t.Fatalf("DownloadJobLog: %v", err)
	}
	if !strings.Contains(log, "--- FAIL: TestThing") {
		t.Fatalf("log missing fixture content: %q", log)
	}
}

func TestErrorSurfaces(t *testing.T) {
	c := New("")
	c.BaseURL = testServer(t).URL
	if _, err := c.ListRuns(context.Background(), "o", "missing", 30); err == nil {
		t.Fatal("expected an error for a 404 repo")
	}
}
