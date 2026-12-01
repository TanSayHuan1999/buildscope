// Package classify turns failed CI jobs into verdicts with evidence.
//
// The classifier is deterministic: an ordered rule library over the
// failed step's name and the job's log tail. Every verdict carries the
// rule that fired and the exact lines (or step fact) that triggered it —
// no classification is ever shown without its evidence.
package classify

import (
	"context"
	"regexp"
	"strings"

	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// Categories a failed job can be classified into.
const (
	TestFailure       = "test_failure"
	LintOrType        = "lint_or_type"
	BuildFailure      = "build_failure"
	DependencyOrSetup = "dependency_or_setup"
	InfraOrRunner     = "infra_or_runner"
	Unknown           = "unknown"
)

type rule struct {
	id       string
	category string
	patterns []*regexp.Regexp
}

func rx(patterns ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(patterns))
	for i, p := range patterns {
		out[i] = regexp.MustCompile(p)
	}
	return out
}

// Rule groups are evaluated in order; the first rule with a matching
// log line wins. Ordering is root-cause-first: a dead runner makes
// every other signal meaningless, explicit test markers beat the
// network errors a failing test may also print, and dependency
// failures beat the compile errors they cascade into.
var infraRules = []rule{
	{"infra-runner-shutdown", InfraOrRunner, rx(
		`The runner has received a shutdown signal`,
		`The self-hosted runner lost communication`,
		`Runner connect error`,
	)},
	{"infra-oom", InfraOrRunner, rx(
		`(?i)out of memory`,
		`Cannot allocate memory`,
		`JavaScript heap out of memory`,
		`Killed\s*$`,
		`exit code 137`,
		`code 137`,
	)},
	{"infra-timeout", InfraOrRunner, rx(
		`(?i)has timed out`,
		`(?i)operation timed out`,
		`##\[error\].*(?i:timeout)`,
	)},
}

var testRules = []rule{
	{"test-go", TestFailure, rx(
		`--- FAIL:`,
		`^FAIL(\s|\t|$)`,
		`panic: test timed out`,
	)},
	{"test-pytest", TestFailure, rx(
		`^FAILED `,
		`short test summary info`,
		`=+ .* failed.* in [\d.]+s =+`,
	)},
	{"test-jest", TestFailure, rx(
		`Tests:\s+.*\bfailed\b`,
		`Test Suites:\s+.*\bfailed\b`,
		`^FAIL `, // jest prints "FAIL src/x.test.ts"
	)},
	{"test-maven", TestFailure, rx(
		`Tests run: \d+, Failures: [1-9]`,
		`Tests run: \d+, Errors: [1-9]`,
	)},
	{"test-generic", TestFailure, rx(
		`(?i)tests? (suite )?failed`,
		`AssertionError`,
		`assertions? failed`,
	)},
}

var depRules = []rule{
	{"dep-npm", DependencyOrSetup, rx(
		`^npm ERR!`,
		`^npm error`,
		`ERESOLVE`,
		`ENOENT.*package\.json`,
	)},
	{"dep-download", DependencyOrSetup, rx(
		`(?i)failed to download`,
		`(?i)error downloading`,
		`Could not resolve host`,
		`Temporary failure in name resolution`,
		`dial tcp .*connect: connection refused`,
		`^go: .*Get "https?://`,
		`checksum mismatch`,
		`(?i)unable to download`,
	)},
	{"dep-go-mod", DependencyOrSetup, rx(
		`missing go\.sum entry`,
		`no required module provides package`,
		`updates to go\.mod needed`,
	)},
	{"dep-generic", DependencyOrSetup, rx(
		`(?i)could not resolve dependenc`,
		`(?i)failed to fetch`,
		`(?i)error: failed to get .* as a dependency`,
	)},
}

var lintRules = []rule{
	{"lint-ts", LintOrType, rx(
		`error TS\d+:`,
	)},
	{"lint-go-vet", LintOrType, rx(
		`^vet: `,
		`golangci-lint`,
		`\((ineffassign|staticcheck|gosimple|errcheck|govet|unused)\)`,
	)},
	{"lint-eslint", LintOrType, rx(
		`✖ \d+ problems?`,
		`ESLint`,
		`Code style issues found`,
	)},
}

// buildRules run after the step-name rules: a vet step and a compile
// step can print near-identical file:line:col lines, and the step name
// is the honest disambiguator.
var buildRules = []rule{
	{"build-go", BuildFailure, rx(
		`\.go:\d+:\d+: `,
		`^# github\.com/`,
		`^# \S+\.\S+/`,
	)},
	{"build-dotnet", BuildFailure, rx(
		`error CS\d+`,
		`error MSB\d+`,
	)},
	{"build-rust", BuildFailure, rx(
		`^error\[E\d+\]`,
		`could not compile`,
	)},
	{"build-generic", BuildFailure, rx(
		`(?i)compilation failed`,
		`cannot find symbol`,
		`BUILD FAILED`,
		`error: \[`,
	)},
}

var stepRules = []struct {
	id       string
	category string
	pattern  *regexp.Regexp
}{
	{"step-test", TestFailure, regexp.MustCompile(`(?i)\btests?\b|test_|_test|pytest|jest|vitest`)},
	{"step-lint", LintOrType, regexp.MustCompile(`(?i)lint|vet|eslint|typecheck|type-check|tsc|staticcheck|gofmt|prettier`)},
	{"step-build", BuildFailure, regexp.MustCompile(`(?i)build|compile`)},
}

// failedStep returns the first step of the job that failed, if any.
func failedStep(steps []store.Step) *store.Step {
	for i := range steps {
		if steps[i].Conclusion == "failure" {
			return &steps[i]
		}
	}
	return nil
}

// matchLines returns up to n log lines matching any of the patterns.
func matchLines(lines []string, patterns []*regexp.Regexp, n int) []string {
	var out []string
	for _, ln := range lines {
		for _, p := range patterns {
			if p.MatchString(ln) {
				out = append(out, evidenceLine(ln))
				break
			}
		}
		if len(out) >= n {
			break
		}
	}
	return out
}

func evidenceLine(ln string) string {
	ln = strings.TrimSpace(ln)
	// GitHub timestamps prefix every log line; strip for readability.
	if len(ln) > 28 && ln[4] == '-' && ln[10] == 'T' {
		if idx := strings.Index(ln, " "); idx > 0 && idx < 30 {
			ln = strings.TrimSpace(ln[idx+1:])
		}
	}
	if len(ln) > 220 {
		ln = ln[:220] + "…"
	}
	return ln
}

func firstMatch(lines []string, rules []rule) (rule, []string, bool) {
	for _, r := range rules {
		if ev := matchLines(lines, r.patterns, 3); len(ev) > 0 {
			return r, ev, true
		}
	}
	return rule{}, nil, false
}

// errorishLines picks the log's error-looking lines as fallback evidence.
func errorishLines(lines []string) []string {
	var out []string
	for _, ln := range lines {
		l := strings.ToLower(ln)
		if strings.Contains(l, "error") || strings.Contains(l, "fail") {
			out = append(out, evidenceLine(ln))
			if len(out) >= 3 {
				return out
			}
		}
	}
	if len(out) == 0 && len(lines) > 0 {
		start := len(lines) - 3
		if start < 0 {
			start = 0
		}
		for _, ln := range lines[start:] {
			if strings.TrimSpace(ln) != "" {
				out = append(out, evidenceLine(ln))
			}
		}
	}
	return out
}

// Classify produces the verdict for one job. It returns nil when the job
// did not fail (only failures are classified).
func Classify(job store.Job, steps []store.Step, logTail string) *store.Classification {
	if job.Conclusion != "failure" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(logTail, "\n"), "\n")

	// A step that hit its time limit is an infra verdict regardless of
	// what the log happens to contain.
	for _, st := range steps {
		if st.Conclusion == "timed_out" {
			return &store.Classification{
				JobID: job.ID, Category: InfraOrRunner, RuleID: "infra-step-timeout",
				Evidence: []string{"step \"" + st.Name + "\" timed out"},
			}
		}
	}

	if r, ev, ok := firstMatch(lines, infraRules); ok {
		return &store.Classification{JobID: job.ID, Category: r.category, RuleID: r.id, Evidence: ev}
	}
	if r, ev, ok := firstMatch(lines, testRules); ok {
		return &store.Classification{JobID: job.ID, Category: r.category, RuleID: r.id, Evidence: ev}
	}
	if r, ev, ok := firstMatch(lines, depRules); ok {
		return &store.Classification{JobID: job.ID, Category: r.category, RuleID: r.id, Evidence: ev}
	}
	if r, ev, ok := firstMatch(lines, lintRules); ok {
		return &store.Classification{JobID: job.ID, Category: r.category, RuleID: r.id, Evidence: ev}
	}

	// Step-name rules sit before the build log rules on purpose (see
	// buildRules comment).
	if fs := failedStep(steps); fs != nil {
		for _, sr := range stepRules {
			if sr.pattern.MatchString(fs.Name) {
				ev := errorishLines(lines)
				if len(ev) == 0 {
					ev = []string{"step \"" + fs.Name + "\" failed"}
				}
				return &store.Classification{JobID: job.ID, Category: sr.category, RuleID: sr.id, Evidence: ev}
			}
		}
	}

	if r, ev, ok := firstMatch(lines, buildRules); ok {
		return &store.Classification{JobID: job.ID, Category: r.category, RuleID: r.id, Evidence: ev}
	}

	return &store.Classification{
		JobID: job.ID, Category: Unknown, RuleID: "no-match",
		Evidence: errorishLines(lines),
	}
}

// Run classifies every failed job that has a stored log and returns how
// many verdicts were written.
func Run(ctx context.Context, st store.Store) (int, error) {
	jobs, err := st.ListClassifiableJobs(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, job := range jobs {
		tail, have, err := st.GetJobLog(ctx, job.ID)
		if err != nil {
			return n, err
		}
		if !have {
			continue
		}
		steps, err := st.ListSteps(ctx, job.ID)
		if err != nil {
			return n, err
		}
		c := Classify(job, steps, tail)
		if c == nil {
			continue
		}
		if err := st.UpsertClassification(ctx, *c); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
