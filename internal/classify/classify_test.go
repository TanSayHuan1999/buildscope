package classify

import (
	"context"
	"testing"
	"time"

	"github.com/TanSayHuan1999/buildscope/eval"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// TestCorpus is the regression gate: the fixture corpus in eval/corpus
// must score at least 90%, and the key categories must be exact.
func TestCorpus(t *testing.T) {
	cases, err := eval.LoadCorpus("../../eval/corpus")
	if err != nil {
		t.Fatalf("LoadCorpus: %v", err)
	}
	if len(cases) < 10 {
		t.Fatalf("corpus too small: %d cases", len(cases))
	}
	passed := 0
	for _, c := range cases {
		got := Classify(c.Job, c.Steps, c.Log)
		gotCat := "none"
		if got != nil {
			gotCat = got.Category
			if len(got.Evidence) == 0 {
				t.Errorf("%s: classification has no evidence", c.Name)
			}
		}
		if gotCat == c.Expected {
			passed++
		} else {
			t.Errorf("%s: want %s, got %s (rule %v)", c.Name, c.Expected, gotCat, got)
		}
	}
	score := float64(passed) / float64(len(cases))
	if score < 0.90 {
		t.Fatalf("corpus score %.2f < 0.90", score)
	}
}

func TestNonFailureNotClassified(t *testing.T) {
	job := store.Job{Conclusion: "success"}
	if c := Classify(job, nil, "--- FAIL: TestX"); c != nil {
		t.Fatalf("success job classified: %+v", c)
	}
}

func TestEvidenceStripsTimestamps(t *testing.T) {
	job := store.Job{Conclusion: "failure"}
	log := "2026-11-30T01:02:03.0000000Z --- FAIL: TestX (0.01s)\n"
	c := Classify(job, nil, log)
	if c == nil || c.Category != TestFailure {
		t.Fatalf("got %+v", c)
	}
	if len(c.Evidence) != 1 || c.Evidence[0] != "--- FAIL: TestX (0.01s)" {
		t.Fatalf("evidence = %v", c.Evidence)
	}
}

func TestRunClassifiesStoredJobs(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	repo, _ := st.UpsertRepo(ctx, "o", "r", false)
	run, _ := st.UpsertRun(ctx, repo.ID, store.Run{GHRunID: 1, Conclusion: "failure", RunAttempt: 1})
	job, _ := st.UpsertJob(ctx, run.ID, store.Job{GHJobID: 9, RunAttempt: 1, Name: "test", Conclusion: "failure"})
	_ = st.ReplaceSteps(ctx, job.ID, []store.Step{{Number: 1, Name: "Run tests", Conclusion: "failure"}})
	_ = st.UpsertJobLog(ctx, job.ID, "--- FAIL: TestX (0.01s)\nFAIL\n")

	n, err := Run(ctx, st)
	if err != nil || n != 1 {
		t.Fatalf("Run = %d, %v", n, err)
	}
	c, err := st.GetClassification(ctx, job.ID)
	if err != nil || c == nil || c.Category != TestFailure {
		t.Fatalf("classification = %+v, %v", c, err)
	}
}

func TestFlakyDetection(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	repo, _ := st.UpsertRepo(ctx, "o", "r", false)
	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	// Run 1: two attempts, test job flips failure -> success (flaky).
	r1, _ := st.UpsertRun(ctx, repo.ID, store.Run{GHRunID: 1, WorkflowName: "CI", Conclusion: "success", RunAttempt: 2, CreatedAt: base})
	_, _ = st.UpsertJob(ctx, r1.ID, store.Job{GHJobID: 11, RunAttempt: 1, Name: "test", Conclusion: "failure"})
	_, _ = st.UpsertJob(ctx, r1.ID, store.Job{GHJobID: 12, RunAttempt: 2, Name: "test", Conclusion: "success"})
	// Run 2: single attempt, test job fails outright (not a flip).
	r2, _ := st.UpsertRun(ctx, repo.ID, store.Run{GHRunID: 2, WorkflowName: "CI", Conclusion: "failure", RunAttempt: 1, CreatedAt: base.Add(time.Hour)})
	_, _ = st.UpsertJob(ctx, r2.ID, store.Job{GHJobID: 13, RunAttempt: 1, Name: "test", Conclusion: "failure"})
	// Run 3: build job always green — must not appear.
	r3, _ := st.UpsertRun(ctx, repo.ID, store.Run{GHRunID: 3, WorkflowName: "CI", Conclusion: "success", RunAttempt: 1, CreatedAt: base.Add(2 * time.Hour)})
	_, _ = st.UpsertJob(ctx, r3.ID, store.Job{GHJobID: 14, RunAttempt: 1, Name: "build", Conclusion: "success"})

	stats, err := FlakyForRepo(ctx, st, repo.ID)
	if err != nil {
		t.Fatalf("FlakyForRepo: %v", err)
	}
	if len(stats) != 1 {
		t.Fatalf("stats = %+v, want only the test job", stats)
	}
	s := stats[0]
	if s.JobName != "test" || s.Attempts != 3 || s.Failures != 2 || s.RetriedRuns != 1 || s.Flips != 1 {
		t.Fatalf("stat = %+v", s)
	}
	if s.FlipRate != 1.0 {
		t.Fatalf("flip rate = %v", s.FlipRate)
	}
}
