-- Night Watch persistence schema (write-behind audit log + restore source).
-- Append-only tables are protected by a trigger that rejects UPDATE/DELETE.

CREATE TABLE IF NOT EXISTS sessions (
    session_id  text PRIMARY KEY,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- Every ruleset version ever seen; never overwritten. Liveness is recorded
-- at insert time only, so the table can be fully immutable.
CREATE TABLE IF NOT EXISTS rulesets (
    id             bigserial PRIMARY KEY,
    session_id     text        NOT NULL,
    seq            bigint      NOT NULL,
    version        text,
    raw_json       jsonb,
    compiled_json  jsonb,
    compile_ok     boolean     NOT NULL DEFAULT false,
    live           boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq)
);
CREATE INDEX IF NOT EXISTS rulesets_session_seq_desc ON rulesets (session_id, seq DESC);

-- Accepted events (processed or 422) in processing order.
-- payload_raw keeps the exact bytes received (used for restore);
-- payload is the jsonb form for querying (NULL if the bytes were not valid JSON).
CREATE TABLE IF NOT EXISTS events (
    session_id    text        NOT NULL,
    seq           bigint      NOT NULL,
    proc_order    bigint      NOT NULL,
    type          text,
    ts            timestamptz,
    payload_hash  text,
    payload       jsonb,
    payload_raw   bytea,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq)
);
CREATE INDEX IF NOT EXISTS events_session_proc_order ON events (session_id, proc_order);
CREATE INDEX IF NOT EXISTS events_session_type_ts ON events (session_id, type, ts);
CREATE INDEX IF NOT EXISTS events_session_customer_ts
    ON events (session_id, (payload->'customer'->>'id'), ts);
CREATE INDEX IF NOT EXISTS events_session_counterparty_ts
    ON events (session_id, (payload->'counterparty'->>'account_id'), ts);

-- Seqs a session gave up on (gap timeout). They share the proc_order
-- sequence with events, which is why they live in their own table.
CREATE TABLE IF NOT EXISTS give_ups (
    session_id  text        NOT NULL,
    seq         bigint      NOT NULL,
    proc_order  bigint      NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq)
);
CREATE INDEX IF NOT EXISTS give_ups_session_proc_order ON give_ups (session_id, proc_order);

-- Stored response per (session_id, seq). Immutable.
CREATE TABLE IF NOT EXISTS responses (
    session_id  text        NOT NULL,
    seq         bigint      NOT NULL,
    status      integer     NOT NULL,
    body        jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq)
);

-- Money movements, append-only. ordinal = position of the entry among the
-- entries produced by the same event (makes re-submits idempotent).
CREATE TABLE IF NOT EXISTS ledger_entries (
    id             bigserial PRIMARY KEY,
    session_id     text        NOT NULL,
    account_id     text        NOT NULL,
    seq            bigint      NOT NULL,
    ordinal        integer     NOT NULL DEFAULT 0,
    ts             timestamptz,
    kind           text        NOT NULL CHECK (kind IN ('debit','reserve','release','capture','credit')),
    amount         bigint      NOT NULL,
    balance_after  bigint      NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq, ordinal)
);
CREATE INDEX IF NOT EXISTS ledger_session_account_ts ON ledger_entries (session_id, account_id, ts);

-- Account snapshots after every balance/freeze change, append-only.
CREATE TABLE IF NOT EXISTS account_state_versions (
    id          bigserial PRIMARY KEY,
    session_id  text        NOT NULL,
    account_id  text        NOT NULL,
    seq         bigint      NOT NULL,
    ordinal     integer     NOT NULL DEFAULT 0,
    balance     bigint      NOT NULL,
    frozen      boolean     NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq, ordinal)
);
CREATE INDEX IF NOT EXISTS account_state_versions_session_account
    ON account_state_versions (session_id, account_id, seq);

-- Current account state (mutable projection; only moves forward by seq).
CREATE TABLE IF NOT EXISTS accounts (
    session_id  text        NOT NULL,
    account_id  text        NOT NULL,
    balance     bigint      NOT NULL,
    frozen      boolean     NOT NULL,
    last_seq    bigint      NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, account_id)
);
CREATE INDEX IF NOT EXISTS accounts_frozen ON accounts (session_id) WHERE frozen = true;

-- Immutability guard.
CREATE OR REPLACE FUNCTION nw_reject_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'table % is append-only (% rejected)', TG_TABLE_NAME, TG_OP
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

CREATE TRIGGER events_immutable BEFORE UPDATE OR DELETE ON events
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
CREATE TRIGGER give_ups_immutable BEFORE UPDATE OR DELETE ON give_ups
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
CREATE TRIGGER responses_immutable BEFORE UPDATE OR DELETE ON responses
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
CREATE TRIGGER rulesets_immutable BEFORE UPDATE OR DELETE ON rulesets
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
CREATE TRIGGER ledger_entries_immutable BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
CREATE TRIGGER account_state_versions_immutable BEFORE UPDATE OR DELETE ON account_state_versions
    FOR EACH ROW EXECUTE FUNCTION nw_reject_mutation();
