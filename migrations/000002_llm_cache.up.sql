-- Rules compiled by the AI fallback, so a restart reproduces them exactly
-- (the fallback runs cache-only during restore).
CREATE TABLE IF NOT EXISTS llm_cache (
    rule_text  text        PRIMARY KEY,
    compiled   jsonb       NOT NULL,
    model      text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
