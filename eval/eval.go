// Package eval loads the classifier fixture corpus: realistic failed-run
// log tails with the verdict each one should produce.
package eval

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/TanSayHuan1999/buildscope/internal/store"
)

//go:embed corpus
var corpusFS embed.FS

// LoadCorpusFS reads the corpus embedded in the binary, so commands like
// seed-sample work anywhere (including the deployed container, which
// contains only the binary).
func LoadCorpusFS() ([]Case, error) {
	sub, err := fs.Sub(corpusFS, "corpus")
	if err != nil {
		return nil, err
	}
	return loadCorpus(sub)
}

// LoadCorpusAuto prefers the on-disk corpus (repo checkouts, tests) and
// falls back to the embedded copy.
func LoadCorpusAuto() ([]Case, error) {
	dir := DefaultCorpusDir()
	if _, err := os.Stat(filepath.Join(dir, "expected.json")); err == nil {
		return LoadCorpus(dir)
	}
	return LoadCorpusFS()
}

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
	return loadCorpus(os.DirFS(dir))
}

func loadCorpus(fsys fs.FS) ([]Case, error) {
	expRaw, err := fs.ReadFile(fsys, "expected.json")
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
		logRaw, err := fs.ReadFile(fsys, name+".log")
		if err != nil {
			return nil, err
		}
		jobRaw, err := fs.ReadFile(fsys, name+".job.json")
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
