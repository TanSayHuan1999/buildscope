# buildscope

**Know why your CI is red.**

buildscope watches a GitHub repo's Actions runs and explains every
failure in plain terms — with receipts. Each failed job gets a verdict
(test failure, lint/type error, build error, dependency/setup problem,
or infra/runner trouble), the rule that produced it, and the exact log
lines that triggered it. Jobs that fail on one attempt of a run and
pass on another are flagged as flaky and ranked on a flaky board.

No LLM anywhere in the verdict path: classification is a deterministic
rule library, so every claim the UI makes can be tested — and is, by a
fixture eval corpus that scores **15/15 (100%)**.

![status](https://github.com/TanSayHuan1999/buildscope/actions/workflows/ci.yml/badge.svg)

**Using it:** the [usage & integration guide](docs/USAGE.md) — track your own repos, the full API, and the verdict categories explained.

## Demo

**Watch it against the live deployment** — five real repos at 100%, then the sample set’s failed run opened up to its verdict with the proving log lines, and the flaky board:

https://github.com/user-attachments/assets/18e53acf-5490-4a63-bc72-dec109dd5b3e

## How it works

1. **Sync** — polls the GitHub Actions API per tracked repo and stores
   runs, jobs and steps in PostgreSQL. Jobs are stored *per attempt*
   (via the `/attempts/{n}/jobs` endpoint), because flaky detection
   compares attempts. For failed jobs it downloads the log and keeps
   the last 200 lines. Syncs are idempotent upserts; run one with
   `buildscope sync` or `POST /api/sync`.
2. **Classify** — an ordered rule library over the failed step's name
   and the log tail. Order is root-cause-first:
   infra (runner shutdown, OOM / exit 137, timeouts) → explicit test
   markers (`--- FAIL:`, pytest `FAILED`, jest, Maven) → dependency /
   setup (npm errors, download & module-fetch failures) → lint / type
   (`error TS…`, vet, ESLint) → step-name rules → build markers →
   `unknown`. Step-name rules deliberately sit before the build log
   rules: a vet step and a compile step print near-identical
   `file:line:col` lines, and the step name is the honest
   disambiguator. Every verdict stores its rule id and up to 3
   evidence lines.
3. **Flaky** — attempt-based: within one run, a job that concluded
   failure on one attempt and success on another has *flipped* (same
   commit, no code change — the job itself is unreliable). Aggregated
   per workflow/job into failure rate and flip rate.
4. **Present** — a server-rendered dashboard (per-repo success rates,
   top failure category, flakiest job), repo pages with verdicts per
   run, a run drill-down (jobs → steps → evidence), and a global flaky
   board. A JSON API mirrors the data.

## The eval

`eval/corpus` holds 15 realistic failed-run fixtures (Go test/build/
vet, TypeScript, npm, Go modules, runner shutdown, OOM, timeouts,
pytest, ESLint, .NET, jest, one unclassifiable script, one green
control) with their expected verdicts:

```
go run ./cmd/eval
# score: 15/15 = 100.0% (bar: 90%)
```

The same corpus runs as a Go test, so a rule change that breaks a
fixture fails CI.

## Demo data honesty

Real repos sync live data. The built-in `demo/webshop` dataset —
seeded with `buildscope seed-sample` — is generated locally from the
eval corpus so the failure and flaky pages can be shown richly. It is
badged **SAMPLE** in the UI, its runs carry no GitHub URLs, and nothing
synthetic is ever created on GitHub itself.

## API

| Endpoint | What |
| --- | --- |
| `GET /healthz` | liveness |
| `GET /api/repos` | tracked repos |
| `GET /api/repos/{owner}/{name}/runs` | a repo's runs, newest first |
| `GET /api/repos/{owner}/{name}/flaky` | flaky/failing job stats |
| `GET /api/runs/{id}` | run drill-down: jobs, steps, verdicts (`?attempt=n`) |
| `POST /api/sync` | sync all configured repos now |

## Run it

```sh
docker compose up --build   # app on :8084, Postgres alongside
# or
DATABASE_URL=postgres://… go run ./cmd/buildscope        # serve
DATABASE_URL=postgres://… go run ./cmd/buildscope sync   # one sync + classify
```

Configuration is by environment: `DATABASE_URL`, `PORT` (default
8084), `STORE_BACKEND` (`postgres` | `memory`), `GITHUB_TOKEN`
(optional, raises API rate limits), `REPOS` (comma-separated
`owner/name` list), `RUNS_PER_REPO`.

## Stack

Go (stdlib `net/http`) + pgx + PostgreSQL. No frameworks, no build
step for the UI — templates are rendered server-side.
