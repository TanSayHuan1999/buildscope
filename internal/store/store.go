// Package store persists tracked repos, their workflow runs, jobs, steps,
// job-log tails, and (stage 2) failure classifications. Two implementations
// sit behind the Store interface: Postgres (pgx) for real runs, and an
// in-memory store for tests and offline smoke runs.
package store

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("not found")

// Repo is one tracked GitHub repository.
type Repo struct {
	ID           int64      `json:"id"`
	Owner        string     `json:"owner"`
	Name         string     `json:"name"`
	IsSample     bool       `json:"is_sample"`
	CreatedAt    time.Time  `json:"created_at"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
}

// FullName returns "owner/name".
func (r Repo) FullName() string { return r.Owner + "/" + r.Name }

// Run is one workflow run (latest known attempt in RunAttempt).
type Run struct {
	ID           int64     `json:"id"`
	RepoID       int64     `json:"repo_id"`
	GHRunID      int64     `json:"gh_run_id"`
	WorkflowName string    `json:"workflow_name"`
	WorkflowPath string    `json:"workflow_path"`
	DisplayTitle string    `json:"display_title"`
	HeadBranch   string    `json:"head_branch"`
	HeadSHA      string    `json:"head_sha"`
	Event        string    `json:"event"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	RunNumber    int       `json:"run_number"`
	RunAttempt   int       `json:"run_attempt"`
	HTMLURL      string    `json:"html_url"`
	CreatedAt    time.Time `json:"gh_created_at"`
	UpdatedAt    time.Time `json:"gh_updated_at"`
	StartedAt    time.Time `json:"run_started_at"`
}

// Step is one step inside a job.
type Step struct {
	ID          int64     `json:"id"`
	JobID       int64     `json:"job_id"`
	Number      int       `json:"number"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
}

// Job is one job of one run attempt.
type Job struct {
	ID          int64     `json:"id"`
	RunID       int64     `json:"run_id"`
	GHJobID     int64     `json:"gh_job_id"`
	RunAttempt  int       `json:"run_attempt"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	HTMLURL     string    `json:"html_url"`
	Steps       []Step    `json:"steps,omitempty"`
}

// Classification is the stage-2 verdict for one failed job: a category, the
// rule that fired, and the log lines that prove it.
type Classification struct {
	JobID        int64     `json:"job_id"`
	Category     string    `json:"category"`
	RuleID       string    `json:"rule_id"`
	Evidence     []string  `json:"evidence"`
	ClassifiedAt time.Time `json:"classified_at"`
}

// JobClassification pairs a job with its classification (if any).
type JobClassification struct {
	Job            Job
	Classification *Classification
}

// RunDetail is a run plus its jobs (latest attempt) with steps.
type RunDetail struct {
	Run  Run   `json:"run"`
	Jobs []Job `json:"jobs"`
}

// Store is the persistence contract for buildscope.
type Store interface {
	// UpsertRepo inserts or returns the repo keyed by (owner, name).
	UpsertRepo(ctx context.Context, owner, name string, isSample bool) (Repo, error)
	// ListRepos returns all tracked repos, ordered by owner/name.
	ListRepos(ctx context.Context) ([]Repo, error)
	// GetRepo returns one repo or ErrNotFound.
	GetRepo(ctx context.Context, owner, name string) (Repo, error)
	// MarkRepoSynced stamps the repo's last_synced_at.
	MarkRepoSynced(ctx context.Context, repoID int64, at time.Time) error

	// UpsertRun inserts or updates the run keyed by (repo_id, gh_run_id)
	// and returns it with its internal ID.
	UpsertRun(ctx context.Context, repoID int64, r Run) (Run, error)
	// UpsertJob inserts or updates the job keyed by
	// (run_id, run_attempt, gh_job_id) and returns it with its internal ID.
	UpsertJob(ctx context.Context, runID int64, j Job) (Job, error)
	// ReplaceSteps replaces all steps of a job.
	ReplaceSteps(ctx context.Context, jobID int64, steps []Step) error
	// UpsertJobLog stores the kept tail of a job's log.
	UpsertJobLog(ctx context.Context, jobID int64, tail string) error
	// GetJobLog returns the stored tail and whether one exists.
	GetJobLog(ctx context.Context, jobID int64) (string, bool, error)

	// ListRuns returns a repo's runs, newest first.
	ListRuns(ctx context.Context, repoID int64, limit int) ([]Run, error)
	// GetRun returns one run by internal ID or ErrNotFound.
	GetRun(ctx context.Context, id int64) (Run, error)
	// ListJobs returns the jobs of one run attempt, ordered by start time.
	ListJobs(ctx context.Context, runID int64, attempt int) ([]Job, error)
	// ListSteps returns the steps of one job, ordered by number.
	ListSteps(ctx context.Context, jobID int64) ([]Step, error)
	// ListClassifiableJobs returns failed jobs that have a stored log —
	// the classifier's work queue.
	ListClassifiableJobs(ctx context.Context) ([]Job, error)

	// UpsertClassification stores (or replaces) the verdict for a job.
	UpsertClassification(ctx context.Context, c Classification) error
	// GetClassification returns the verdict for a job, if any.
	GetClassification(ctx context.Context, jobID int64) (*Classification, error)
	// ListJobClassifications returns jobs of a run attempt with verdicts.
	ListJobClassifications(ctx context.Context, runID int64, attempt int) ([]JobClassification, error)
}
