//go:build integration

package store

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TanSayHuan1999/buildscope/migrations"
)

// Integration tests for the Postgres store. They run only with
// -tags=integration and TEST_DATABASE_URL set — CI provides a Postgres
// service container; locally, the throwaway PG16 instance works.

func testStore(t *testing.T) *PostgresStore {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	t.Cleanup(pool.Close)
	for _, sql := range []string{migrations.InitSQL, migrations.ClassifySQL} {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatalf("applying migrations: %v", err)
		}
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM repos`); err != nil {
		t.Fatalf("cleaning: %v", err)
	}
	return &PostgresStore{Pool: pool}
}

func TestPostgresStoreRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	repo, err := st.UpsertRepo(ctx, "o", "r", false)
	if err != nil {
		t.Fatalf("UpsertRepo: %v", err)
	}
	again, err := st.UpsertRepo(ctx, "o", "r", false)
	if err != nil || again.ID != repo.ID {
		t.Fatalf("UpsertRepo not idempotent: %v %+v vs %+v", err, again, repo)
	}

	run, err := st.UpsertRun(ctx, repo.ID, Run{
		GHRunID: 101, WorkflowName: "CI", HeadBranch: "main", HeadSHA: "abc",
		Status: "completed", Conclusion: "failure", RunNumber: 7, RunAttempt: 2,
	})
	if err != nil {
		t.Fatalf("UpsertRun: %v", err)
	}
	job, err := st.UpsertJob(ctx, run.ID, Job{
		GHJobID: 555, RunAttempt: 1, Name: "test", Status: "completed", Conclusion: "failure",
	})
	if err != nil {
		t.Fatalf("UpsertJob: %v", err)
	}
	if err := st.ReplaceSteps(ctx, job.ID, []Step{{Number: 1, Name: "Run tests", Conclusion: "failure"}}); err != nil {
		t.Fatalf("ReplaceSteps: %v", err)
	}
	if err := st.UpsertJobLog(ctx, job.ID, "log tail"); err != nil {
		t.Fatalf("UpsertJobLog: %v", err)
	}
	tail, have, err := st.GetJobLog(ctx, job.ID)
	if err != nil || !have || tail != "log tail" {
		t.Fatalf("GetJobLog = %q, %v, %v", tail, have, err)
	}

	runs, err := st.ListRuns(ctx, repo.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRuns = %v, %v", runs, err)
	}
	jobs, err := st.ListJobs(ctx, run.ID, 1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ListJobs = %v, %v", jobs, err)
	}
	steps, err := st.ListSteps(ctx, job.ID)
	if err != nil || len(steps) != 1 || steps[0].Name != "Run tests" {
		t.Fatalf("ListSteps = %v, %v", steps, err)
	}
	classifiable, err := st.ListClassifiableJobs(ctx)
	if err != nil || len(classifiable) != 1 {
		t.Fatalf("ListClassifiableJobs = %v, %v", classifiable, err)
	}

	if err := st.UpsertClassification(ctx, Classification{
		JobID: job.ID, Category: "test_failure", RuleID: "go-test-fail",
		Evidence: []string{"--- FAIL: TestX"},
	}); err != nil {
		t.Fatalf("UpsertClassification: %v", err)
	}
	c, err := st.GetClassification(ctx, job.ID)
	if err != nil || c == nil || c.Category != "test_failure" || len(c.Evidence) != 1 {
		t.Fatalf("GetClassification = %+v, %v", c, err)
	}
	jcs, err := st.ListJobClassifications(ctx, run.ID, 1)
	if err != nil || len(jcs) != 1 || jcs[0].Classification == nil {
		t.Fatalf("ListJobClassifications = %+v, %v", jcs, err)
	}
}
