# Using buildscope

buildscope watches a repo's GitHub Actions runs and explains every
failure in plain terms — a verdict, the rule that produced it, and the
exact log lines that triggered it. Jobs that fail on one attempt of a
run and pass on another are flagged as flaky.

Two ways in:

- **Dashboard** — open the site: per-repo success rates, top failure
  category, flakiest jobs, and a drill-down into every run.
- **JSON API** — the same data, for scripts, bots, and CI-health
  checks.

The public instance in these examples is
**https://buildscope.eveningstack.com**. It tracks five real repos
(Settle, Slotwise, relayhook, doclens, pg-lens-mcp) plus one clearly
badged **SAMPLE** dataset (`demo/webshop`) that exists so the failure
classification has something to chew on — the real repos are,
happily, almost always green.

---

## 5-minute tour (live instance)

1. **Dashboard** — https://buildscope.eveningstack.com — every tracked
   repo with 7d/30d success rates, its top failure category, and its
   flakiest job.
2. **A repo** — click `demo/webshop` (SAMPLE): run history with a
   verdict chip on every failed run.
3. **A failed run** — open run **#12**: the `lint` job carries the
   verdict card —

   > **Verdict: `lint_or_type`** · rule `lint-ts`
   > `src/server.ts(42,13): error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.`
   > `src/server.ts(87,5): error TS2304: Cannot find name 'chunkk'.`

   No log-diving: the category, the rule, and the proving lines are
   the whole story.
4. **Flaky board** — `/flaky`: jobs ranked by flip rate. The sample
   `test` job flipped fail → pass twice across re-runs of the same
   commits — the signature of a flaky test, not a real regression.

---

## Track your own repos

buildscope is self-hosted (it needs a GitHub token and a database, so
there's no shared multi-tenant instance):

```sh
git clone https://github.com/TanSayHuan1999/buildscope
cd buildscope
REPOS=your-org/your-repo,another/repo docker compose up --build
# app on http://localhost:8084
```

Then trigger a sync — the dashboard fills in:

```sh
curl -X POST http://localhost:8084/api/sync
# {"results":[{"repo":"your-org/your-repo","runs":12,"jobs":12,"logs":2,"log_errors":0}]}
```

Sync is idempotent — re-running it updates in place. Poll it on a
schedule (cron, a CI step, a timer) as often as you like; an hourly or
daily sync is typical.

> Without `REPOS`, buildscope defaults to the author's five demo
> repos — set `REPOS` to your own list before the first sync.

### Configuration

| Env | Meaning |
| --- | --- |
| `REPOS` | Comma-separated `owner/name` list to track |
| `GITHUB_TOKEN` | Optional — raises the GitHub API rate limit (60/hr unauthenticated → 5,000/hr). A fine-grained, read-only PAT is enough: repository access = your tracked repos, **Actions: Read-only**. With docker compose, pass it through a `docker-compose.override.yml` next to the main file: `services: {app: {environment: {GITHUB_TOKEN: ${GITHUB_TOKEN:-}}}}` — or set it in the app's environment directly when running the binary. |
| `DATABASE_URL` | Postgres connection string (compose provides one) |
| `PORT` | Default `8084` |
| `RUNS_PER_REPO` | How many recent runs to fetch per repo per sync |
| `STORE_BACKEND` | `postgres` (default) or `memory` for a throwaway look |

Private repos work the same way — the token just needs Actions read
access to them.

---

## API reference

All responses are JSON. Errors come back as `{"error":"..."}`.

| Endpoint | What |
| --- | --- |
| `GET /healthz` | `{"ok":true}` |
| `GET /api/repos` | Tracked repos |
| `GET /api/repos/{owner}/{name}/runs` | A repo's runs, newest first |
| `GET /api/repos/{owner}/{name}/flaky` | Flaky/failing job stats for a repo |
| `GET /api/runs/{id}` | Run drill-down: jobs, steps, verdicts (`?attempt=n` for a specific attempt) |
| `POST /api/sync` | Sync all configured repos now |

### The verdict object

Every failed job in `/api/runs/{id}` carries a `classification`:

```json
{"job_id": 38, "category": "lint_or_type", "rule_id": "lint-ts",
 "evidence": ["src/server.ts(42,13): error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.",
              "src/server.ts(87,5): error TS2304: Cannot find name 'chunkk'."],
 "classified_at": "2026-12-01T12:04:28Z"}
```

Categories (deterministic rule library — no LLM in the verdict path):

| Category | Means |
| --- | --- |
| `test_failure` | A test actually failed — start here |
| `lint_or_type` | Lint or type-check errors |
| `build_failure` | Compile/build step failed |
| `dependency_or_setup` | Install/setup couldn't fetch or prepare dependencies |
| `infra_or_runner` | Runner/infrastructure trouble — usually not your code |
| `unknown` | Nothing matched; the evidence lines still show why it failed |

### Flaky stats

```sh
curl https://buildscope.eveningstack.com/api/repos/demo/webshop/flaky
```

```json
{"flaky":[{"workflow_name":"CI","job_name":"test","attempts":18,"failures":4,
            "retried_runs":2,"flips":2,"failure_rate":0.222,"flip_rate":1}], ...}
```

A **flip** is the same job failing and passing across attempts of the
same run — `flip_rate` near 1 means the job's result is a coin toss and
the job, not the code under test, is the problem.

---

## Integration examples

**"Is CI healthy right now?" for a chat bot or status page**

```sh
curl -s https://buildscope.eveningstack.com/api/repos/TanSayHuan1999/settle/runs \
  | jq '.runs[0] | {run: .run_number, result: .conclusion}'
```

**Fail a nightly job if a flaky job is flipping**

```sh
curl -s https://buildscope.eveningstack.com/api/repos/OWNER/REPO/flaky \
  | jq -e '[.flaky[] | select(.flip_rate > 0)] | length == 0' > /dev/null \
  || echo "flaky jobs are flipping — go look"
```

**Python: newest verdict for a repo**

```python
import requests
base = "https://buildscope.eveningstack.com"
runs = requests.get(f"{base}/api/repos/OWNER/REPO/runs").json()["runs"]
run = requests.get(f"{base}/api/runs/{runs[0]['id']}").json()
for job in run["jobs"]:
    if job.get("classification"):
        c = job["classification"]
        print(job["name"], "→", c["category"], f"(rule {c['rule_id']})")
```

---

## Honesty notes

- Real repos sync **live data only** — buildscope never writes to
  GitHub and never invents runs.
- The `demo/webshop` dataset is fixture data, badged **SAMPLE**
  everywhere it appears (dashboard, repo page, run pages, API
  `is_sample: true`). It's there to demonstrate classification and
  flaky detection; your own deployment doesn't need it
  (`buildscope seed-sample` adds it, nothing forces it).
- Verdicts are only as good as the log tail they classify from —
  failed-job logs are stored (200-line tail), so a verdict can always
  be re-checked against its evidence.
