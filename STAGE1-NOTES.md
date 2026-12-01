# Stage 1 notes — core sync + API (2026-12-01)

## What landed

- **Schema** (`migrations/001_init.sql`, `002_classify.sql`): repos,
  runs (keyed by repo + GitHub run id), jobs (keyed by run + attempt +
  GitHub job id — attempts are stored separately because flaky
  detection compares them), steps, job_logs (kept tail), and the
  stage-2 classifications table. Embedded, idempotent, applied at boot.
- **GitHub client** (`internal/ghclient`): runs list, per-attempt jobs
  (the `/attempts/{n}/jobs` endpoint — the plain jobs endpoint only
  ever shows the latest attempt), and job-log download (follows the
  redirect to the signed URL). Token optional.
- **Syncer** (`internal/syncer`): idempotent upserts throughout; for
  failed jobs with no stored log it downloads the log and keeps the
  last 200 lines. A failed log download is counted, never fatal (logs
  expire). Runs as `buildscope sync` or `POST /api/sync`.
- **Store**: Postgres (pgx) + in-memory implementations behind one
  interface, per the house pattern.
- **JSON API**: `GET /healthz`, `GET /api/repos`,
  `GET /api/repos/{owner}/{name}/runs`, `GET /api/runs/{id}`
  (drill-down: jobs + steps + classifications), `POST /api/sync`.

## Verification

- `go vet` clean; unit tests green (ghclient against an httptest
  fixture server, syncer idempotency against the memory store, httpapi
  endpoints + 404s).
- Postgres integration test green against the local throwaway PG 16.15
  (`-tags=integration`, TEST_DATABASE_URL).
- **Live sync of the five real repos** (token from `gh auth token`,
  runtime only): settle 5 runs, slotwise 6, relayhook 3, doclens 8,
  pg-lens-mcp 10 → **32 runs, 32 jobs, 348 steps** stored. All 32 runs
  are green, so 0 job logs — expected; failure data arrives with the
  stage-2 fixture corpus and the SAMPLE dataset. A second sync left
  every count unchanged (idempotency verified on real data).

## Environment note

The VM's original `~/pg16` cluster could not be restarted (its owner
user no longer exists on this rebuilt runtime and the sandbox forbids
chown). A fresh throwaway PG 16.15 cluster was initialised under
`/tmp/pg16bs` (socket `/tmp/pg16bs/run`, port 5434, user `settle`,
database `buildscope`) — dev-only, exactly what the instance is for.
CI uses its own Postgres service container.
