package classify

import (
	"context"
	"sort"

	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// FlakyStat aggregates one (workflow, job) pair across a repo's runs.
//
// A "flip" is the attempt-based flakiness signal: within one run, the
// same job concluded failure on one attempt and success on another —
// the code did not change between attempts, so the job itself is
// unreliable.
type FlakyStat struct {
	WorkflowName string  `json:"workflow_name"`
	JobName      string  `json:"job_name"`
	Attempts     int     `json:"attempts"`     // total executions across all attempts
	Failures     int     `json:"failures"`     // executions concluded failure
	RetriedRuns  int     `json:"retried_runs"` // runs where this job ran in 2+ attempts
	Flips        int     `json:"flips"`        // retried runs with mixed success/failure
	FailureRate  float64 `json:"failure_rate"`
	FlipRate     float64 `json:"flip_rate"` // flips / retried runs (0 when never retried)
}

// FlakyForRepo computes flaky stats for one repo from stored runs/jobs,
// ranked worst-first (flips, then failure rate, then volume). Jobs that
// never failed and never flipped are omitted.
func FlakyForRepo(ctx context.Context, st store.Store, repoID int64) ([]FlakyStat, error) {
	runs, err := st.ListRuns(ctx, repoID, 500)
	if err != nil {
		return nil, err
	}
	type agg struct {
		stat          FlakyStat
		attemptsInRun map[int64]int
		conclInRun    map[int64]map[string]bool
	}
	aggs := map[string]*agg{}
	for _, run := range runs {
		for attempt := 1; attempt <= run.RunAttempt; attempt++ {
			jobs, err := st.ListJobs(ctx, run.ID, attempt)
			if err != nil {
				return nil, err
			}
			for _, job := range jobs {
				k := run.WorkflowName + "\x00" + job.Name
				a, ok := aggs[k]
				if !ok {
					a = &agg{
						stat:          FlakyStat{WorkflowName: run.WorkflowName, JobName: job.Name},
						attemptsInRun: map[int64]int{},
						conclInRun:    map[int64]map[string]bool{},
					}
					aggs[k] = a
				}
				a.stat.Attempts++
				if job.Conclusion == "failure" {
					a.stat.Failures++
				}
				a.attemptsInRun[run.ID]++
				if a.conclInRun[run.ID] == nil {
					a.conclInRun[run.ID] = map[string]bool{}
				}
				a.conclInRun[run.ID][job.Conclusion] = true
			}
		}
	}
	out := make([]FlakyStat, 0, len(aggs))
	for _, a := range aggs {
		for runID, n := range a.attemptsInRun {
			if n >= 2 {
				a.stat.RetriedRuns++
				if c := a.conclInRun[runID]; c["failure"] && c["success"] {
					a.stat.Flips++
				}
			}
		}
		if a.stat.Attempts > 0 {
			a.stat.FailureRate = float64(a.stat.Failures) / float64(a.stat.Attempts)
		}
		if a.stat.RetriedRuns > 0 {
			a.stat.FlipRate = float64(a.stat.Flips) / float64(a.stat.RetriedRuns)
		}
		if a.stat.Failures > 0 || a.stat.Flips > 0 {
			out = append(out, a.stat)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Flips != out[j].Flips {
			return out[i].Flips > out[j].Flips
		}
		if out[i].FailureRate != out[j].FailureRate {
			return out[i].FailureRate > out[j].FailureRate
		}
		return out[i].Attempts > out[j].Attempts
	})
	return out, nil
}
