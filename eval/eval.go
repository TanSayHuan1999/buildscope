// Package eval loads the classifier fixture corpus: realistic failed-run
// log tails with the verdict each one should produce.
package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// Case is one corpus fixture.
type Case struct {
	Name     string
	Expected string // category, or "none" when no classification is expected
	Job      store.Job
	Steps    []store.Step
	Log      string
}

type jobFixture struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	Steps      []struct {
		Name       string `json:"name"`
		Conclusion string `json:"conclusion"`
	} `json:"steps"`
}

// LoadCorpus reads all cases from a corpus directory.
func LoadCorpus(dir string) ([]Case, error) {
	expRaw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		return nil, err
	}
	var expected map[string]string
	if err := json.Unmarshal(expRaw, &expected); err != nil {
		return nil, fmt.Errorf("expected.json: %w", err)
	}
	names := make([]string, 0, len(expected))
	for n := range expected {
		names = append(names, n)
	}
	sort.Strings(names)
	var cases []Case
	for _, name := range names {
		logRaw, err := os.ReadFile(filepath.Join(dir, name+".log"))
		if err != nil {
			return nil, err
		}
		jobRaw, err := os.ReadFile(filepath.Join(dir, name+".job.json"))
		if err != nil {
			return nil, err
		}
		var jf jobFixture
		if err := json.Unmarshal(jobRaw, &jf); err != nil {
			return nil, fmt.Errorf("%s.job.json: %w", name, err)
		}
		c := Case{Name: name, Expected: expected[name], Log: string(logRaw)}
		c.Job = store.Job{Name: jf.Name, Conclusion: jf.Conclusion, Status: "completed"}
		for i, s := range jf.Steps {
			c.Steps = append(c.Steps, store.Step{
				Number: i + 1, Name: s.Name, Conclusion: s.Conclusion, Status: "completed",
			})
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// DefaultCorpusDir resolves the corpus relative to the working directory
// or the binary's location, for the eval command.
func DefaultCorpusDir() string {
	for _, cand := range []string{"eval/corpus", "../eval/corpus", "../../eval/corpus"} {
		if _, err := os.Stat(filepath.Join(cand, "expected.json")); err == nil {
			return cand
		}
	}
	return "eval/corpus"
}
