# Stage 3 notes — UI, README, public repo (2026-12-01)

## What landed

- **UI** (`internal/httpapi/ui.go`): server-rendered, house style
  (dark slate + teal). Four pages:
  - `/` dashboard — per-repo runs, 7d/30d success rates, top failure
    category, flakiest job, last-synced; SAMPLE badge on demo data.
  - `/repo/{owner}/{name}` — stat cards, flaky & failing jobs table,
    recent runs with per-run verdict chips.
  - `/run/{id}` — drill-down: jobs → steps → verdict cards with rule
    id and evidence lines; attempt switcher for retried runs.
  - `/flaky` — global flaky board across repos.
- **README**: what it is, how classification works (including the
  rule-ordering rationale), the flaky definition, the eval, demo-data
  honesty, API table, run instructions.
- **Public repo**: https://github.com/TanSayHuan1999/buildscope
  (topics: go, github-actions, ci, devtools, postgresql, flaky-tests).

## Verification

- All tests green locally: unit + UI page tests (dashboard, repo,
  run drill-down, flaky board, 404s), Postgres integration test, and
  the eval at 15/15.
- Live smoke test against the local Postgres holding the real synced
  data + SAMPLE dataset: all four pages returned 200 with the
  expected content (five real repos on the dashboard, all four failure
  categories on the sample repo page, a `test_failure` / `test-go`
  verdict with evidence on the run page).
- The eval corpus is now also embedded in the binary
  (`//go:embed`), so `seed-sample` works from any directory —
  including inside the deployed container. Verified from /tmp.

## One step left for CI — needs the web UI

The gh OAuth token's scopes are `gist, read:org, repo` — **no
`workflow` scope**. The code push succeeded, but pushing
`.github/workflows/ci.yml` was rejected by GitHub (verified:
"refusing to allow an OAuth App to create or update workflow …
without `workflow` scope") — the same wall the other projects hit.

The file is ready in this checkout at `.github/workflows/ci.yml`
(untracked locally, content identical to what CI should run: Postgres
16 service, vet, unit tests, integration tests, eval). It needs one
web-UI add on github.com (create `.github/workflows/ci.yml` in the
buildscope repo with that content) — after which CI runs on every
push and its status can be verified with `gh run list`. Until then,
"CI green" rests on the identical local pipeline: vet + all tests +
integration + eval, all passing.

## CI resolution (2026-12-01, parent session)
- Workflow file added via the GitHub web UI (commit ed90f26) — the gh
  token lacks the workflow scope, as documented.
- CI run #1 FAILED on the fresh checkout: `LoadCorpus: open
  dotnet-build-error.log: no such file or directory`. Root cause: the
  blanket `*.log` rule in .gitignore had swallowed every eval-corpus
  .log fixture, so only the .job.json/expected.json halves were ever
  committed. Local tests passed because the files exist on disk.
- Fix (commit 9915131): `!eval/corpus/*.log` negation + all 15 fixture
  logs committed. CI run #2 on 9915131: SUCCESS — vet, unit tests,
  Postgres integration test and the eval all pass on GitHub's runners.
