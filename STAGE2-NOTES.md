# Stage 2 notes — classifier, flaky detection, eval (2026-12-01)

## What landed

- **Classifier** (`internal/classify`): a deterministic, ordered rule
  library over the failed step's name and the job's log tail. Groups,
  in root-cause-first order: infra (runner shutdown, OOM/137, timeouts
  — plus a timed-out step verdict that needs no log) → explicit test
  markers (Go `--- FAIL:`, pytest `FAILED`, jest, Maven) → dependency/
  setup (npm ERR, download/DNS/module-fetch failures, go.mod issues) →
  lint/type (TS errors, vet/golangci, ESLint) → step-name rules →
  build markers → `unknown` fallback. Step-name rules deliberately sit
  before the build log rules: a vet step and a compile step print
  near-identical `file:line:col` lines, and the step name is the
  honest disambiguator.
- **Evidence, always**: every verdict stores the rule id and up to 3
  triggering lines (GitHub timestamps stripped). The `unknown`
  fallback still shows the log's error-looking lines — "we couldn't
  classify this, here is what it printed" instead of a bare label.
- **Flaky detection** (`FlakyForRepo`): attempt-based. A job that
  concluded failure on one attempt of a run and success on another —
  same commit, no code change — is a flip. Aggregates per
  (workflow, job): attempts, failures, retried runs, flips, failure
  rate, flip rate, ranked worst-first. Exposed at
  `GET /api/repos/{owner}/{name}/flaky`.
- **Eval corpus** (`eval/corpus`, `cmd/eval`): 15 realistic fixtures —
  Go test/build/vet, TS type errors, npm ERESOLVE, Go module download
  failure, runner shutdown, Node OOM, step timeout, pytest, ESLint,
  .NET build error, jest, an unclassifiable deploy script, and a green
  control. The corpus doubles as a Go regression test.
- **SAMPLE dataset** (`internal/sampledata`, `buildscope seed-sample`):
  fictional `demo/webshop`, badged SAMPLE, generated locally from the
  corpus — 16 runs over a fortnight: 9 green, one failure of each
  interesting kind, and two runs where `test` flips failure→success
  across attempts. Nothing touches GitHub; sample runs carry no
  GitHub URLs.

## Verification

- **Eval score: 15/15 = 100%** (bar: 90%). No misses to fix; the
  ordering decisions above are what the corpus pins down.
- Unit tests: corpus gate, non-failure jobs never classified, evidence
  timestamp stripping, stored-job classification pass, flaky
  aggregation (flip vs plain failure vs always-green).
- End-to-end on the local Postgres: `seed-sample` classified 7 failed
  jobs; verdicts inspected in the DB — dep-npm, infra-oom,
  infra-runner-shutdown, lint-ts, and 3× test-go (one real failure +
  the two flaky first attempts), all correct. The flaky board ranks
  `test` with 2 flips.
