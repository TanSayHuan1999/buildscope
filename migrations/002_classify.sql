CREATE TABLE IF NOT EXISTS classifications (
    job_id        BIGINT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
    category      TEXT NOT NULL,
    rule_id       TEXT NOT NULL DEFAULT '',
    evidence      JSONB NOT NULL DEFAULT '[]',
    classified_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS classifications_category ON classifications (category);
