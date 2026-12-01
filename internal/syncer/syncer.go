// Package syncer pulls workflow runs, per-attempt jobs and failed-job logs
// from GitHub into the store. Syncs are idempotent: everything is upserted
// on its natural key, so re-running a sync changes nothing.
package syncer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/TanSayHuan1999/buildscope/internal/ghclient"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// Source is the slice of the GitHub API the syncer needs.
type Source interface {
	ListRuns(ctx context.Context, owner, repo string, perPage int) ([]ghclient.Run, error)
	ListJobsForAttempt(ctx context.Context, owner, repo string, runID int64, attempt int) ([]ghclient.Job, error)
	DownloadJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error)
}

// Result counts what one repo sync did.
type Result struct {
	Repo      string `json:"repo"`
	Runs      int    `json:"runs"`
	Jobs      int    `json:"jobs"`
	Logs      int    `json:"logs"`
	LogErrors int    `json:"log_errors"`
}

// Syncer syncs configured repos into the store.
type Syncer struct {
	Store        store.Store
	Source       Source
	RunsPerRepo  int // default 30
	LogTailLines int // default 200
}

// Tail returns the last n lines of a log.
func Tail(log string, n int) string {
	if n <= 0 {
		return log
	}
	lines := strings.Split(strings.TrimRight(log, "\n"), "\n")
	if len(lines) <= n {
		return log
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

// SyncRepo syncs one repo ("owner/name" parts given separately).
func (s *Syncer) SyncRepo(ctx context.Context, owner, name string) (Result, error) {
	res := Result{Repo: owner + "/" + name}
	repo, err := s.Store.UpsertRepo(ctx, owner, name, false)
	if err != nil {
		return res, fmt.Errorf("upserting repo: %w", err)
	}
	perPage := s.RunsPerRepo
	if perPage <= 0 {
		perPage = 30
	}
	tailLines := s.LogTailLines
	if tailLines <= 0 {
		tailLines = 200
	}
	runs, err := s.Source.ListRuns(ctx, owner, name, perPage)
	if err != nil {
		return res, fmt.Errorf("listing runs: %w", err)
	}
	for _, gr := range runs {
		run, err := s.Store.UpsertRun(ctx, repo.ID, store.Run{
			GHRunID: gr.ID, WorkflowName: gr.Name, WorkflowPath: gr.Path,
			DisplayTitle: gr.DisplayTitle, HeadBranch: gr.HeadBranch,
			HeadSHA: gr.HeadSHA, Event: gr.Event, Status: gr.Status,
			Conclusion: gr.Conclusion, RunNumber: gr.RunNumber,
			RunAttempt: gr.RunAttempt, HTMLURL: gr.HTMLURL,
			CreatedAt: gr.CreatedAt, UpdatedAt: gr.UpdatedAt, StartedAt: gr.RunStartedAt,
		})
		if err != nil {
			return res, fmt.Errorf("upserting run %d: %w", gr.ID, err)
		}
		res.Runs++
		for attempt := 1; attempt <= gr.RunAttempt; attempt++ {
			jobs, err := s.Source.ListJobsForAttempt(ctx, owner, name, gr.ID, attempt)
			if err != nil {
				return res, fmt.Errorf("listing jobs for run %d attempt %d: %w", gr.ID, attempt, err)
			}
			for _, gj := range jobs {
				job, err := s.Store.UpsertJob(ctx, run.ID, store.Job{
					GHJobID: gj.ID, RunAttempt: attempt, Name: gj.Name,
					Status: gj.Status, Conclusion: gj.Conclusion,
					StartedAt: gj.StartedAt, CompletedAt: gj.CompletedAt,
					HTMLURL: gj.HTMLURL,
				})
				if err != nil {
					return res, fmt.Errorf("upserting job %d: %w", gj.ID, err)
				}
				res.Jobs++
				steps := make([]store.Step, 0, len(gj.Steps))
				for _, gs := range gj.Steps {
					steps = append(steps, store.Step{
						Number: gs.Number, Name: gs.Name, Status: gs.Status,
						Conclusion: gs.Conclusion, StartedAt: gs.StartedAt,
						CompletedAt: gs.CompletedAt,
					})
				}
				if err := s.Store.ReplaceSteps(ctx, job.ID, steps); err != nil {
					return res, fmt.Errorf("storing steps for job %d: %w", gj.ID, err)
				}
				if gj.Conclusion != "failure" {
					continue
				}
				if _, have, err := s.Store.GetJobLog(ctx, job.ID); err != nil {
					return res, fmt.Errorf("checking log for job %d: %w", gj.ID, err)
				} else if have {
					continue
				}
				logText, err := s.Source.DownloadJobLog(ctx, owner, name, gj.ID)
				if err != nil {
					// Logs expire and runners vanish; a missing log must
					// not fail the whole sync. Count it and move on.
					res.LogErrors++
					continue
				}
				if err := s.Store.UpsertJobLog(ctx, job.ID, Tail(logText, tailLines)); err != nil {
					return res, fmt.Errorf("storing log for job %d: %w", gj.ID, err)
				}
				res.Logs++
			}
		}
	}
	if err := s.Store.MarkRepoSynced(ctx, repo.ID, time.Now()); err != nil {
		return res, fmt.Errorf("marking repo synced: %w", err)
	}
	return res, nil
}

// SyncAll syncs each "owner/name" entry, continuing past individual
// failures and reporting them together at the end.
func (s *Syncer) SyncAll(ctx context.Context, repos []string) ([]Result, error) {
	var results []Result
	var errs []string
	for _, full := range repos {
		owner, name, ok := strings.Cut(full, "/")
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: not owner/name", full))
			continue
		}
		res, err := s.SyncRepo(ctx, owner, name)
		results = append(results, res)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", full, err))
		}
	}
	if len(errs) > 0 {
		return results, fmt.Errorf("sync failures: %s", strings.Join(errs, "; "))
	}
	return results, nil
}
