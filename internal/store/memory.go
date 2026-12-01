package store

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is the in-memory Store for tests and offline smoke runs.
type MemoryStore struct {
	mu             sync.Mutex
	nextID         int64
	repos          map[int64]Repo
	repoKeys       map[string]int64
	runs           map[int64]Run
	runKeys        map[string]int64
	jobs           map[int64]Job
	jobKeys        map[string]int64
	steps          map[int64][]Step
	logs           map[int64]string
	classification map[int64]Classification
}

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		nextID:         1,
		repos:          map[int64]Repo{},
		repoKeys:       map[string]int64{},
		runs:           map[int64]Run{},
		runKeys:        map[string]int64{},
		jobs:           map[int64]Job{},
		jobKeys:        map[string]int64{},
		steps:          map[int64][]Step{},
		logs:           map[int64]string{},
		classification: map[int64]Classification{},
	}
}

func key(parts ...int64) string {
	b := make([]byte, 0, len(parts)*8)
	for _, p := range parts {
		for i := 0; i < 8; i++ {
			b = append(b, byte(p>>(8*i)))
		}
	}
	return string(b)
}

func (m *MemoryStore) id() int64 {
	v := m.nextID
	m.nextID++
	return v
}

func (m *MemoryStore) UpsertRepo(_ context.Context, owner, name string, isSample bool) (Repo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := owner + "/" + name
	if id, ok := m.repoKeys[k]; ok {
		r := m.repos[id]
		r.IsSample = isSample
		m.repos[id] = r
		return r, nil
	}
	r := Repo{ID: m.id(), Owner: owner, Name: name, IsSample: isSample, CreatedAt: time.Now()}
	m.repos[r.ID] = r
	m.repoKeys[k] = r.ID
	return r, nil
}

func (m *MemoryStore) ListRepos(_ context.Context) ([]Repo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Repo, 0, len(m.repos))
	for _, r := range m.repos {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FullName() < out[j].FullName() })
	return out, nil
}

func (m *MemoryStore) GetRepo(_ context.Context, owner, name string) (Repo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.repoKeys[owner+"/"+name]
	if !ok {
		return Repo{}, ErrNotFound
	}
	return m.repos[id], nil
}

func (m *MemoryStore) MarkRepoSynced(_ context.Context, repoID int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.repos[repoID]
	if !ok {
		return ErrNotFound
	}
	r.LastSyncedAt = &at
	m.repos[repoID] = r
	return nil
}

func (m *MemoryStore) UpsertRun(_ context.Context, repoID int64, r Run) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(repoID, r.GHRunID)
	if id, ok := m.runKeys[k]; ok {
		r.ID = id
		r.RepoID = repoID
		m.runs[id] = r
		return r, nil
	}
	r.ID = m.id()
	r.RepoID = repoID
	m.runs[r.ID] = r
	m.runKeys[k] = r.ID
	return r, nil
}

func (m *MemoryStore) UpsertJob(_ context.Context, runID int64, j Job) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(runID, int64(j.RunAttempt), j.GHJobID)
	if id, ok := m.jobKeys[k]; ok {
		j.ID = id
		j.RunID = runID
		m.jobs[id] = j
		return j, nil
	}
	j.ID = m.id()
	j.RunID = runID
	m.jobs[j.ID] = j
	m.jobKeys[k] = j.ID
	return j, nil
}

func (m *MemoryStore) ReplaceSteps(_ context.Context, jobID int64, steps []Step) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]Step, len(steps))
	for i, s := range steps {
		s.ID = m.id()
		s.JobID = jobID
		cp[i] = s
	}
	m.steps[jobID] = cp
	return nil
}

func (m *MemoryStore) UpsertJobLog(_ context.Context, jobID int64, tail string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs[jobID] = tail
	return nil
}

func (m *MemoryStore) GetJobLog(_ context.Context, jobID int64) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.logs[jobID]
	return t, ok, nil
}

func (m *MemoryStore) ListRuns(_ context.Context, repoID int64, limit int) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for _, r := range m.runs {
		if r.RepoID == repoID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) GetRun(_ context.Context, id int64) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	return r, nil
}

func (m *MemoryStore) ListJobs(_ context.Context, runID int64, attempt int) ([]Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Job
	for _, j := range m.jobs {
		if j.RunID == runID && j.RunAttempt == attempt {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) ListSteps(_ context.Context, jobID int64) ([]Step, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Step, len(m.steps[jobID]))
	copy(out, m.steps[jobID])
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func (m *MemoryStore) ListClassifiableJobs(_ context.Context) ([]Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Job
	for _, j := range m.jobs {
		if j.Conclusion == "failure" {
			if _, ok := m.logs[j.ID]; ok {
				out = append(out, j)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) UpsertClassification(_ context.Context, c Classification) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c.ClassifiedAt = time.Now()
	m.classification[c.JobID] = c
	return nil
}

func (m *MemoryStore) GetClassification(_ context.Context, jobID int64) (*Classification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.classification[jobID]
	if !ok {
		return nil, nil
	}
	return &c, nil
}

func (m *MemoryStore) ListJobClassifications(ctx context.Context, runID int64, attempt int) ([]JobClassification, error) {
	jobs, err := m.ListJobs(ctx, runID, attempt)
	if err != nil {
		return nil, err
	}
	out := make([]JobClassification, 0, len(jobs))
	for _, j := range jobs {
		jc := JobClassification{Job: j}
		if j.Conclusion == "failure" {
			c, err := m.GetClassification(ctx, j.ID)
			if err != nil {
				return nil, err
			}
			jc.Classification = c
		}
		out = append(out, jc)
	}
	return out, nil
}
