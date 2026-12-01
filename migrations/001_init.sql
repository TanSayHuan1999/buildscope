CREATE TABLE IF NOT EXISTS repos (
    id             BIGSERIAL PRIMARY KEY,
    owner          TEXT NOT NULL,
    name           TEXT NOT NULL,
    is_sample      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_synced_at TIMESTAMPTZ,
    UNIQUE (owner, name)
);

CREATE TABLE IF NOT EXISTS runs (
    id             BIGSERIAL PRIMARY KEY,
    repo_id        BIGINT NOT NULL REFERENCES repos(id) ON DELETE CASCADE,
    gh_run_id      BIGINT NOT NULL,
    workflow_name  TEXT NOT NULL DEFAULT '',
    workflow_path  TEXT NOT NULL DEFAULT '',
    display_title  TEXT NOT NULL DEFAULT '',
    head_branch    TEXT NOT NULL DEFAULT '',
    head_sha       TEXT NOT NULL DEFAULT '',
    event          TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT '',
    conclusion     TEXT NOT NULL DEFAULT '',
    run_number     INT NOT NULL DEFAULT 0,
    run_attempt    INT NOT NULL DEFAULT 1,
    html_url       TEXT NOT NULL DEFAULT '',
    gh_created_at  TIMESTAMPTZ,
    gh_updated_at  TIMESTAMPTZ,
    run_started_at TIMESTAMPTZ,
    UNIQUE (repo_id, gh_run_id)
);

CREATE INDEX IF NOT EXISTS runs_repo_created ON runs (repo_id, gh_created_at DESC);

CREATE TABLE IF NOT EXISTS jobs (
    id           BIGSERIAL PRIMARY KEY,
    run_id       BIGINT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    gh_job_id    BIGINT NOT NULL,
    run_attempt  INT NOT NULL DEFAULT 1,
    name         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT '',
    conclusion   TEXT NOT NULL DEFAULT '',
    started_at   TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    html_url     TEXT NOT NULL DEFAULT '',
    UNIQUE (run_id, run_attempt, gh_job_id)
);

CREATE INDEX IF NOT EXISTS jobs_run ON jobs (run_id, run_attempt);

CREATE TABLE IF NOT EXISTS steps (
    id           BIGSERIAL PRIMARY KEY,
    job_id       BIGINT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    number       INT NOT NULL,
    name         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT '',
    conclusion   TEXT NOT NULL DEFAULT '',
    started_at   TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    UNIQUE (job_id, number)
);

CREATE TABLE IF NOT EXISTS job_logs (
    job_id     BIGINT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
    tail       TEXT NOT NULL,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
