// Package ghclient is a minimal GitHub Actions REST API client covering
// exactly what buildscope syncs: workflow runs, per-attempt jobs (with
// steps), and job logs.
package ghclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client talks to the GitHub API. BaseURL is overridable for tests.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New returns a Client with sane defaults.
func New(token string) *Client {
	return &Client{
		BaseURL: "https://api.github.com",
		Token:   token,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}
}

// Run is one workflow run as the syncer consumes it.
type Run struct {
	ID           int64
	Name         string
	Path         string
	DisplayTitle string
	HeadBranch   string
	HeadSHA      string
	Event        string
	Status       string
	Conclusion   string
	RunNumber    int
	RunAttempt   int
	HTMLURL      string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	RunStartedAt time.Time
}

// Step is one step inside a job.
type Step struct {
	Name        string
	Status      string
	Conclusion  string
	Number      int
	StartedAt   time.Time
	CompletedAt time.Time
}

// Job is one job of one run attempt.
type Job struct {
	ID          int64
	RunID       int64
	Name        string
	Status      string
	Conclusion  string
	HTMLURL     string
	StartedAt   time.Time
	CompletedAt time.Time
	Steps       []Step
}

type apiTime struct{ time.Time }

func (t *apiTime) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	t.Time = parsed
	return nil
}

type runJSON struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	DisplayTitle string  `json:"display_title"`
	HeadBranch   string  `json:"head_branch"`
	HeadSHA      string  `json:"head_sha"`
	Event        string  `json:"event"`
	Status       string  `json:"status"`
	Conclusion   string  `json:"conclusion"`
	RunNumber    int     `json:"run_number"`
	RunAttempt   int     `json:"run_attempt"`
	HTMLURL      string  `json:"html_url"`
	CreatedAt    apiTime `json:"created_at"`
	UpdatedAt    apiTime `json:"updated_at"`
	RunStartedAt apiTime `json:"run_started_at"`
}

type stepJSON struct {
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	Conclusion  string  `json:"conclusion"`
	Number      int     `json:"number"`
	StartedAt   apiTime `json:"started_at"`
	CompletedAt apiTime `json:"completed_at"`
}

type jobJSON struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	HTMLURL     string     `json:"html_url"`
	StartedAt   apiTime    `json:"started_at"`
	CompletedAt apiTime    `json:"completed_at"`
	Steps       []stepJSON `json:"steps"`
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s: %s", path, resp.Status, truncate(string(body), 200))
	}
	return body, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ListRuns returns the most recent workflow runs for a repo.
func (c *Client) ListRuns(ctx context.Context, owner, repo string, perPage int) ([]Run, error) {
	body, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/actions/runs?per_page=%d", owner, repo, perPage))
	if err != nil {
		return nil, err
	}
	var payload struct {
		WorkflowRuns []runJSON `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decoding runs: %w", err)
	}
	runs := make([]Run, 0, len(payload.WorkflowRuns))
	for _, r := range payload.WorkflowRuns {
		attempt := r.RunAttempt
		if attempt < 1 {
			attempt = 1
		}
		runs = append(runs, Run{
			ID: r.ID, Name: r.Name, Path: r.Path, DisplayTitle: r.DisplayTitle,
			HeadBranch: r.HeadBranch, HeadSHA: r.HeadSHA, Event: r.Event,
			Status: r.Status, Conclusion: r.Conclusion, RunNumber: r.RunNumber,
			RunAttempt: attempt, HTMLURL: r.HTMLURL,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
			RunStartedAt: r.RunStartedAt.Time,
		})
	}
	return runs, nil
}

// ListJobsForAttempt returns the jobs (with steps) of one run attempt.
func (c *Client) ListJobsForAttempt(ctx context.Context, owner, repo string, runID int64, attempt int) ([]Job, error) {
	path := fmt.Sprintf("/repos/%s/%s/actions/runs/%d/attempts/%d/jobs?per_page=100", owner, repo, runID, attempt)
	body, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Jobs []jobJSON `json:"jobs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decoding jobs: %w", err)
	}
	jobs := make([]Job, 0, len(payload.Jobs))
	for _, j := range payload.Jobs {
		job := Job{
			ID: j.ID, RunID: j.RunID, Name: j.Name, Status: j.Status,
			Conclusion: j.Conclusion, HTMLURL: j.HTMLURL,
			StartedAt: j.StartedAt.Time, CompletedAt: j.CompletedAt.Time,
		}
		for _, s := range j.Steps {
			job.Steps = append(job.Steps, Step{
				Name: s.Name, Status: s.Status, Conclusion: s.Conclusion,
				Number: s.Number, StartedAt: s.StartedAt.Time,
				CompletedAt: s.CompletedAt.Time,
			})
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// DownloadJobLog returns the plain-text log of a completed job. GitHub
// answers with a redirect to a signed URL; the default client follows it.
func (c *Client) DownloadJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error) {
	body, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs", owner, repo, jobID))
	if err != nil {
		return "", err
	}
	return string(body), nil
}
