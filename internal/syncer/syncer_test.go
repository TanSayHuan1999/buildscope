package syncer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TanSayHuan1999/buildscope/internal/ghclient"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

type fakeSource struct {
	runs []ghclient.Run
	jobs map[int][]ghclient.Job // keyed by attempt
	logs map[int64]string
}

func (f *fakeSource) ListRuns(_ context.Context, _, _ string, _ int) ([]ghclient.Run, error) {
	return f.runs, nil
}

func (f *fakeSource) ListJobsForAttempt(_ context.Context, _, _ string, _ int64, attempt int) ([]ghclient.Job, error) {
	return f.jobs[attempt], nil
}

func (f *fakeSource) DownloadJobLog(_ context.Context, _, _ string, jobID int64) (string, error) {
	return f.logs[jobID], nil
}

func fixture() *fakeSource {
	start := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	return &fakeSource{
		runs: []ghclient.Run{{
			ID: 101, Name: "CI", HeadBranch: "main", HeadSHA: "abc",
			Status: "completed", Conclusion: "failure", RunNumber: 7,
			RunAttempt: 2, CreatedAt: start, UpdatedAt: start, RunStartedAt: start,
		}},
		jobs: map[int][]ghclient.Job{
			1: {{ID: 555, RunID: 101, Name: "test", Status: "completed", Conclusion: "failure",
				StartedAt: start, CompletedAt: start,
				Steps: []ghclient.Step{{Number: 1, Name: "Run tests", Status: "completed", Conclusion: "failure"}}}},
			2: {{ID: 556, RunID: 101, Name: "test", Status: "completed", Conclusion: "success",
				StartedAt: start, CompletedAt: start,
				Steps: []ghclient.Step{{Number: 1, Name: "Run tests", Status: "completed", Conclusion: "success"}}}},
		},
		logs: map[int64]string{555: strings.Repeat("log line\n", 300) + "--- FAIL: TestX\n"},
	}
}

func TestSyncRepoIdempotent(t *testing.T) {
	st := store.NewMemoryStore()
	s := &Syncer{Store: st, Source: fixture(), RunsPerRepo: 30, LogTailLines: 200}
	ctx := context.Background()

	res, err := s.SyncRepo(ctx, "o", "r")
	if err != nil {
		t.Fatalf("SyncRepo: %v", err)
	}
	if res.Runs != 1 || res.Jobs != 2 || res.Logs != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Second sync must change nothing (and not re-download the log).
	res2, err := s.SyncRepo(ctx, "o", "r")
	if err != nil {
		t.Fatalf("SyncRepo (2nd): %v", err)
	}
	if res2.Logs != 0 {
		t.Fatalf("second sync re-fetched logs: %+v", res2)
	}
	repo, err := st.GetRepo(ctx, "o", "r")
	if err != nil {
		t.Fatal(err)
	}
	if repo.LastSyncedAt == nil {
		t.Fatal("repo not marked synced")
	}
	runs, err := st.ListRuns(ctx, repo.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %v, err = %v", runs, err)
	}
	jobs, err := st.ListJobs(ctx, runs[0].ID, 1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("attempt-1 jobs = %v, err = %v", jobs, err)
	}
	tail, have, err := st.GetJobLog(ctx, jobs[0].ID)
	if err != nil || !have {
		t.Fatalf("log missing: have=%v err=%v", have, err)
	}
	if !strings.Contains(tail, "--- FAIL: TestX") || strings.Count(tail, "\n") > 200 {
		t.Fatalf("tail not kept correctly (%d lines)", strings.Count(tail, "\n"))
	}
	steps, err := st.ListSteps(ctx, jobs[0].ID)
	if err != nil || len(steps) != 1 || steps[0].Name != "Run tests" {
		t.Fatalf("steps = %v, err = %v", steps, err)
	}
}

func TestTail(t *testing.T) {
	if got := Tail("a\nb\nc", 2); got != "b\nc" {
		t.Fatalf("Tail = %q", got)
	}
	if got := Tail("a\nb", 5); got != "a\nb" {
		t.Fatalf("Tail short = %q", got)
	}
}
