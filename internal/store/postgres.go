package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the Postgres-backed Store.
type PostgresStore struct {
	Pool *pgxpool.Pool
}

func nullable(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func deref(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func (s *PostgresStore) UpsertRepo(ctx context.Context, owner, name string, isSample bool) (Repo, error) {
	var r Repo
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO repos (owner, name, is_sample) VALUES ($1, $2, $3)
		ON CONFLICT (owner, name) DO UPDATE SET is_sample = EXCLUDED.is_sample
		RETURNING id, owner, name, is_sample, created_at, last_synced_at`,
		owner, name, isSample).Scan(&r.ID, &r.Owner, &r.Name, &r.IsSample, &r.CreatedAt, &r.LastSyncedAt)
	return r, err
}

func (s *PostgresStore) ListRepos(ctx context.Context) ([]Repo, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, owner, name, is_sample, created_at, last_synced_at FROM repos ORDER BY owner, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Repo
	for rows.Next() {
		var r Repo
		if err := rows.Scan(&r.ID, &r.Owner, &r.Name, &r.IsSample, &r.CreatedAt, &r.LastSyncedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetRepo(ctx context.Context, owner, name string) (Repo, error) {
	var r Repo
	err := s.Pool.QueryRow(ctx, `SELECT id, owner, name, is_sample, created_at, last_synced_at FROM repos WHERE owner=$1 AND name=$2`, owner, name).
		Scan(&r.ID, &r.Owner, &r.Name, &r.IsSample, &r.CreatedAt, &r.LastSyncedAt)
	if err == pgx.ErrNoRows {
		return Repo{}, ErrNotFound
	}
	return r, err
}

func (s *PostgresStore) MarkRepoSynced(ctx context.Context, repoID int64, at time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE repos SET last_synced_at=$2 WHERE id=$1`, repoID, at)
	return err
}

const runCols = `id, repo_id, gh_run_id, workflow_name, workflow_path, display_title, head_branch, head_sha, event, status, conclusion, run_number, run_attempt, html_url, gh_created_at, gh_updated_at, run_started_at`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	var created, updated, started *time.Time
	err := row.Scan(&r.ID, &r.RepoID, &r.GHRunID, &r.WorkflowName, &r.WorkflowPath,
		&r.DisplayTitle, &r.HeadBranch, &r.HeadSHA, &r.Event, &r.Status, &r.Conclusion,
		&r.RunNumber, &r.RunAttempt, &r.HTMLURL, &created, &updated, &started)
	r.CreatedAt, r.UpdatedAt, r.StartedAt = deref(created), deref(updated), deref(started)
	return r, err
}

func (s *PostgresStore) UpsertRun(ctx context.Context, repoID int64, r Run) (Run, error) {
	row := s.Pool.QueryRow(ctx, `
		INSERT INTO runs (repo_id, gh_run_id, workflow_name, workflow_path, display_title,
			head_branch, head_sha, event, status, conclusion, run_number, run_attempt,
			html_url, gh_created_at, gh_updated_at, run_started_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (repo_id, gh_run_id) DO UPDATE SET
			workflow_name=EXCLUDED.workflow_name, workflow_path=EXCLUDED.workflow_path,
			display_title=EXCLUDED.display_title, head_branch=EXCLUDED.head_branch,
			head_sha=EXCLUDED.head_sha, event=EXCLUDED.event, status=EXCLUDED.status,
			conclusion=EXCLUDED.conclusion, run_number=EXCLUDED.run_number,
			run_attempt=EXCLUDED.run_attempt, html_url=EXCLUDED.html_url,
			gh_created_at=EXCLUDED.gh_created_at, gh_updated_at=EXCLUDED.gh_updated_at,
			run_started_at=EXCLUDED.run_started_at
		RETURNING `+runCols,
		repoID, r.GHRunID, r.WorkflowName, r.WorkflowPath, r.DisplayTitle, r.HeadBranch,
		r.HeadSHA, r.Event, r.Status, r.Conclusion, r.RunNumber, r.RunAttempt, r.HTMLURL,
		nullable(r.CreatedAt), nullable(r.UpdatedAt), nullable(r.StartedAt))
	return scanRun(row)
}

const jobCols = `id, run_id, gh_job_id, run_attempt, name, status, conclusion, started_at, completed_at, html_url`

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	var started, completed *time.Time
	err := row.Scan(&j.ID, &j.RunID, &j.GHJobID, &j.RunAttempt, &j.Name, &j.Status,
		&j.Conclusion, &started, &completed, &j.HTMLURL)
	j.StartedAt, j.CompletedAt = deref(started), deref(completed)
	return j, err
}

func (s *PostgresStore) UpsertJob(ctx context.Context, runID int64, j Job) (Job, error) {
	row := s.Pool.QueryRow(ctx, `
		INSERT INTO jobs (run_id, gh_job_id, run_attempt, name, status, conclusion, started_at, completed_at, html_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (run_id, run_attempt, gh_job_id) DO UPDATE SET
			name=EXCLUDED.name, status=EXCLUDED.status, conclusion=EXCLUDED.conclusion,
			started_at=EXCLUDED.started_at, completed_at=EXCLUDED.completed_at, html_url=EXCLUDED.html_url
		RETURNING `+jobCols,
		runID, j.GHJobID, j.RunAttempt, j.Name, j.Status, j.Conclusion,
		nullable(j.StartedAt), nullable(j.CompletedAt), j.HTMLURL)
	return scanJob(row)
}

func (s *PostgresStore) ReplaceSteps(ctx context.Context, jobID int64, steps []Step) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM steps WHERE job_id=$1`, jobID); err != nil {
		return err
	}
	for _, st := range steps {
		if _, err := tx.Exec(ctx, `
			INSERT INTO steps (job_id, number, name, status, conclusion, started_at, completed_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			jobID, st.Number, st.Name, st.Status, st.Conclusion,
			nullable(st.StartedAt), nullable(st.CompletedAt)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) UpsertJobLog(ctx context.Context, jobID int64, tail string) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO job_logs (job_id, tail) VALUES ($1, $2)
		ON CONFLICT (job_id) DO UPDATE SET tail=EXCLUDED.tail, fetched_at=now()`,
		jobID, tail)
	return err
}

func (s *PostgresStore) GetJobLog(ctx context.Context, jobID int64) (string, bool, error) {
	var tail string
	err := s.Pool.QueryRow(ctx, `SELECT tail FROM job_logs WHERE job_id=$1`, jobID).Scan(&tail)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return tail, true, nil
}

func (s *PostgresStore) ListRuns(ctx context.Context, repoID int64, limit int) ([]Run, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+runCols+` FROM runs WHERE repo_id=$1 ORDER BY gh_created_at DESC NULLS LAST, id DESC LIMIT $2`, repoID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetRun(ctx context.Context, id int64) (Run, error) {
	r, err := scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		return Run{}, ErrNotFound
	}
	return r, err
}

func (s *PostgresStore) ListJobs(ctx context.Context, runID int64, attempt int) ([]Job, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+jobCols+` FROM jobs WHERE run_id=$1 AND run_attempt=$2 ORDER BY started_at NULLS LAST, id`, runID, attempt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListSteps(ctx context.Context, jobID int64) ([]Step, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, job_id, number, name, status, conclusion, started_at, completed_at
		FROM steps WHERE job_id=$1 ORDER BY number`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Step
	for rows.Next() {
		var st Step
		var started, completed *time.Time
		if err := rows.Scan(&st.ID, &st.JobID, &st.Number, &st.Name, &st.Status, &st.Conclusion, &started, &completed); err != nil {
			return nil, err
		}
		st.StartedAt, st.CompletedAt = deref(started), deref(completed)
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListClassifiableJobs(ctx context.Context) ([]Job, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT `+jobCols+` FROM jobs j
		WHERE j.conclusion = 'failure' AND EXISTS (SELECT 1 FROM job_logs l WHERE l.job_id = j.id)
		ORDER BY j.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpsertClassification(ctx context.Context, c Classification) error {
	ev, err := json.Marshal(c.Evidence)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		INSERT INTO classifications (job_id, category, rule_id, evidence) VALUES ($1,$2,$3,$4)
		ON CONFLICT (job_id) DO UPDATE SET category=EXCLUDED.category, rule_id=EXCLUDED.rule_id,
			evidence=EXCLUDED.evidence, classified_at=now()`,
		c.JobID, c.Category, c.RuleID, ev)
	return err
}

func (s *PostgresStore) GetClassification(ctx context.Context, jobID int64) (*Classification, error) {
	var c Classification
	var ev []byte
	err := s.Pool.QueryRow(ctx, `SELECT job_id, category, rule_id, evidence, classified_at FROM classifications WHERE job_id=$1`, jobID).
		Scan(&c.JobID, &c.Category, &c.RuleID, &ev, &c.ClassifiedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(ev) > 0 {
		if err := json.Unmarshal(ev, &c.Evidence); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

func (s *PostgresStore) ListJobClassifications(ctx context.Context, runID int64, attempt int) ([]JobClassification, error) {
	jobs, err := s.ListJobs(ctx, runID, attempt)
	if err != nil {
		return nil, err
	}
	out := make([]JobClassification, 0, len(jobs))
	for _, j := range jobs {
		jc := JobClassification{Job: j}
		if j.Conclusion == "failure" {
			c, err := s.GetClassification(ctx, j.ID)
			if err != nil {
				return nil, err
			}
			jc.Classification = c
		}
		out = append(out, jc)
	}
	return out, nil
}
