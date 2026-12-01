// Package sampledata seeds the built-in SAMPLE dataset: a fictional
// repo (demo/webshop) whose runs are generated locally from the eval
// fixture corpus. It exists so the failure and flaky pages can be
// demonstrated richly. It is badged SAMPLE everywhere it appears, and
// nothing about it ever touches GitHub.
package sampledata

import (
	"context"
	"fmt"
	"time"

	"github.com/TanSayHuan1999/buildscope/eval"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// Owner/Name of the sample repo.
const (
	Owner = "demo"
	Name  = "webshop"
)

type failureSpec struct {
	corpusCase string
	jobName    string
	stepName   string
	daysAgo    int
}

// Seed inserts (idempotently) the sample repo and its run history.
func Seed(ctx context.Context, st store.Store, corpusDir string) error {
	cases, err := eval.LoadCorpus(corpusDir)
	if err != nil {
		return fmt.Errorf("loading corpus for sample data: %w", err)
	}
	byName := map[string]eval.Case{}
	for _, c := range cases {
		byName[c.Name] = c
	}
	repo, err := st.UpsertRepo(ctx, Owner, Name, true)
	if err != nil {
		return err
	}

	now := time.Now().Truncate(time.Hour)
	var ghID int64 = 9_000_000_000
	runNo := 0
	mkRun := func(daysAgo int, conclusion string, attempt int) (store.Run, error) {
		ghID++
		runNo++
		at := now.Add(-time.Duration(daysAgo) * 24 * time.Hour).Add(time.Duration(runNo%7) * time.Hour)
		return st.UpsertRun(ctx, repo.ID, store.Run{
			GHRunID: ghID, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml",
			DisplayTitle: "Sample run", HeadBranch: "main",
			HeadSHA: fmt.Sprintf("sample%035d", runNo), Event: "push",
			Status: "completed", Conclusion: conclusion, RunNumber: runNo,
			RunAttempt: attempt, CreatedAt: at, UpdatedAt: at.Add(4 * time.Minute),
			StartedAt: at,
		})
	}
	mkJob := func(run store.Run, ghJob int64, attempt int, name, conclusion string, steps []store.Step, logTail string) error {
		job, err := st.UpsertJob(ctx, run.ID, store.Job{
			GHJobID: ghJob, RunAttempt: attempt, Name: name, Status: "completed",
			Conclusion: conclusion, StartedAt: run.CreatedAt, CompletedAt: run.CreatedAt.Add(3 * time.Minute),
		})
		if err != nil {
			return err
		}
		if err := st.ReplaceSteps(ctx, job.ID, steps); err != nil {
			return err
		}
		if logTail != "" {
			if err := st.UpsertJobLog(ctx, job.ID, logTail); err != nil {
				return err
			}
		}
		return nil
	}
	okSteps := func(name string) []store.Step {
		return []store.Step{{Number: 1, Name: name, Status: "completed", Conclusion: "success"}}
	}
	failSteps := func(name string) []store.Step {
		return []store.Step{{Number: 1, Name: name, Status: "completed", Conclusion: "failure"}}
	}
	greenRun := func(daysAgo int) error {
		run, err := mkRun(daysAgo, "success", 1)
		if err != nil {
			return err
		}
		base := run.GHRunID * 10
		if err := mkJob(run, base+1, 1, "build", "success", okSteps("Build"), ""); err != nil {
			return err
		}
		if err := mkJob(run, base+2, 1, "test", "success", okSteps("Run tests"), ""); err != nil {
			return err
		}
		return mkJob(run, base+3, 1, "lint", "success", okSteps("Lint"), "")
	}

	// A fortnight of mostly-green history.
	for _, d := range []int{13, 12, 11, 10, 8, 6, 4, 2, 1} {
		if err := greenRun(d); err != nil {
			return err
		}
	}

	// One failure of each interesting kind, log tails from the corpus.
	failures := []failureSpec{
		{"go-test-failure", "test", "Run tests", 9},
		{"npm-install-fail", "build", "Install dependencies", 7},
		{"ts-type-error", "lint", "Typecheck", 5},
		{"oom-kill", "build", "Build frontend", 3},
		{"runner-shutdown", "test", "Run tests", 1},
	}
	for _, f := range failures {
		c, ok := byName[f.corpusCase]
		if !ok {
			return fmt.Errorf("corpus case %q missing", f.corpusCase)
		}
		run, err := mkRun(f.daysAgo, "failure", 1)
		if err != nil {
			return err
		}
		base := run.GHRunID * 10
		if err := mkJob(run, base+1, 1, "build", "success", okSteps("Build"), ""); err != nil {
			return err
		}
		conclusion := "success"
		if f.jobName == "test" {
			conclusion = "failure"
		}
		log := ""
		steps := okSteps("Run tests")
		if conclusion == "failure" {
			log = c.Log
			steps = failSteps(f.stepName)
		}
		if err := mkJob(run, base+2, 1, "test", conclusion, steps, log); err != nil {
			return err
		}
		lintConclusion, lintLog, lintSteps := "success", "", okSteps("Lint")
		if f.jobName == "lint" {
			lintConclusion, lintLog, lintSteps = "failure", c.Log, failSteps(f.stepName)
		}
		if f.jobName == "build" {
			// Rebuild the run with the build job as the failure.
			if err := mkJob(run, base+1, 1, "build", "failure", failSteps(f.stepName), c.Log); err != nil {
				return err
			}
			if err := mkJob(run, base+2, 1, "test", "success", okSteps("Run tests"), ""); err != nil {
				return err
			}
		}
		if err := mkJob(run, base+3, 1, "lint", lintConclusion, lintSteps, lintLog); err != nil {
			return err
		}
	}

	// The flaky story: two runs where "test" failed on attempt 1 and
	// passed on the retry — same commit, no code change.
	flakyLog := byName["go-test-failure"].Log
	for _, d := range []int{6, 2} {
		run, err := mkRun(d, "success", 2)
		if err != nil {
			return err
		}
		base := run.GHRunID * 10
		if err := mkJob(run, base+11, 1, "test", "failure", failSteps("Run tests"), flakyLog); err != nil {
			return err
		}
		if err := mkJob(run, base+12, 2, "test", "success", okSteps("Run tests"), ""); err != nil {
			return err
		}
		if err := mkJob(run, base+13, 1, "build", "success", okSteps("Build"), ""); err != nil {
			return err
		}
	}
	return st.MarkRepoSynced(ctx, repo.ID, time.Now())
}
