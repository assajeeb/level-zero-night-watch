# Night Watch

A Go HTTP service for the RUET CSE Fest 2K27 "Night Watch" problem. It takes streams of
bank events ("nights") on `POST /decide` and returns a decision for each event.
`GET /health` returns `{"status":"ok"}`.

**Live:** https://levelzero.gravitycompile.com · **Team:** level_zero

## Architecture

- **In-memory session engine.** All decision state (rulesets, accounts, holds, features)
  is kept in memory, one session per `session_id`. The request path never touches the database.
- **Per-session serial processor.** Each session has one processor that handles its events in
  `seq` order. Different sessions run in parallel.
- **Reorder buffer.** Events that arrive early are held until the missing `seq` arrives. If the
  gap does not fill before the timeout, the session gives up on that `seq` and moves on. Each
  give-up is recorded too.
- **Write-behind Postgres (optional).** Each processed step produces a `store.Batch` (event,
  response, ruleset, ledger entries, account snapshots, give-ups). `Sink.Submit` puts the batch
  on a bounded queue of 100k and returns immediately. If the queue is full, the batch is
  dropped and logged. A single writer goroutine groups up to 256 batches into one
  transaction. Batches from the same session are written in the order they were submitted.
  A failed write is retried with backoff. If a batch still fails on bad data, only that batch
  is dropped. If the database is slow or down, requests are not affected.
- **Restore on startup.** When `DATABASE_URL` is set, `store.LoadAll` reads every session's
  log (events and give-ups, ordered by `proc_order`) and the engine replays it to rebuild
  memory.
- **Audit schema** (`migrations/`). The audit tables are append-only: `events`, `give_ups`,
  `responses`, `rulesets`, `ledger_entries` and `account_state_versions`. A trigger rejects
  any UPDATE or DELETE on them. Inserts use `ON CONFLICT DO NOTHING`, so submitting the same
  batch twice is safe. `accounts` holds the current state of each account and only moves
  forward by `seq`. Migrations are embedded in the binary and run automatically on startup.

Wiring in `cmd/server`: if `DATABASE_URL` is set, call `store.Open` and use the result as
the sink. If it is unset or `Open` fails, use `store.NopSink{}`. The service then runs fully
in memory.

> Run **exactly one instance**. Session state lives in process memory.

## Spec ambiguities and how we resolved them

| Question | Our answer |
|---|---|
| Several rules match with different decisions | **Organiser clarification (10 Dec):** the strictest decision wins (DECLINE > HOLD > APPROVE), and `reason_codes` holds only the reasons of matched rules whose decision is the winning decision, in evaluation order, de-duplicated (NONE only when it is the sole reason). `matched_rules` lists every matched rule. No match gives the default decision and reason. |
| When does the gap timer start? | When an event arrives behind a missing seq. Once the oldest waiting request has waited `gap_timeout_ms`, every missing seq below the lowest buffered one is given up and the buffer drains in order. |
| Duplicate of an event that is still buffered | It waits for the same answer. A different payload gives 409 PAYLOAD_MISMATCH. |
| Order of checks | JSON parse, then envelope, type and fields (400), then session (UNKNOWN_SESSION), accounts (UNKNOWN_ACCOUNT), duplicate or stale (409), then the buffer. A 400 never takes its seq's turn. |
| Payload identity | **Organiser clarification:** a duplicate has the same session_id, seq and payload; only `received_at` may differ. We hash the canonical JSON of the listed fields, minus `received_at`. Unlisted fields are ignored everywhere (§7.2). |
| Numbers | Integers only: `1.0`, `1e3` or a string amount give INVALID_FIELD. Values are int64, and `txn.amount_pct_of_monthly_avg` uses big-int arithmetic. |
| Timestamps | Exactly `YYYY-MM-DDTHH:MM:SS+06:00` (§7.2: always sent with +06:00); anything else gives INVALID_FIELD. All clock facts use fixed UTC+06:00. |
| `counterparty.first_seen` | The key is required (absent gives MISSING_FIELD); null is allowed. |
| FRAUD verdict on a transfer whose hold is already resolved, or that was not a hold | No money effect, but the payee becomes `confirmed_fraud` (§10.4 "whatever you decided"). A verdict on a seq never processed (future, given up or invalid) does nothing. |
| Facts | Every built-in fact and `f.*` read by an enabled rule of the live ruleset, matched or not and even after a stop, with null when missing. Never `event.*`, and never undefined names. |
| A rule whose text cannot be compiled | Only that rule is skipped; the rest of the ruleset goes live and the answer is the ACK. §1.8 says the expected answer is always the ACK, so a 422 would fail that event and keep stale rules for every later event. A 422 is kept only for a ruleset whose JSON cannot be read at all. The failure is recorded in `rulesets.compiled_json` (`failed`, `compile_error`). |
| AI fallback (spec allows "a hand-written parser, a local model or an AI API") | Off unless `OPENROUTER_API_KEY` is set. Asked **only** for enabled rule texts the deterministic compiler rejects, all of a ruleset at once, with a hard 4 s timeout; on any failure the rule is skipped as before. Every answer is validated (structure, operators, value types, decision and reason enums, facts only from the keyword table or `undefined:`). Results are cached per exact text in `llm_cache`, and restore runs cache-only, so a restart reproduces the same answers. The rule is marked `"via":"fallback"` in `rulesets.compiled_json`. |
| Undefined facts or windows (risk score, failed logins in 50 minutes) | They compile to an `undefined:` fact that is always missing. They are never mapped to the nearest feature. |
| "Including this one" not said for a feature pair | The variant that excludes the current event, e.g. `f.payers_60m` over `f.senders_to_cp_60m`. |

## Run locally

```sh
go run ./cmd/server                 # in-memory only, listens on :8080
docker compose up --build           # app + Postgres 17 (data in volume pgdata)
curl localhost:8080/health
```

## Environment

| Var            | Default | Meaning                                                        |
|----------------|---------|----------------------------------------------------------------|
| `PORT`         | `8080`  | HTTP listen port                                               |
| `DATABASE_URL` | unset   | Postgres DSN. Optional. Unset means no persistence (NopSink).   |
| `LISTEN_ADDR`  | unset   | Full listen address (e.g. `127.0.0.1:9470`); overrides `PORT`.   |
| `SESSION_IDLE` | `6h`    | Forget a night after this long without requests.               |
| `OPENROUTER_API_KEY` | unset | Enables the AI fallback compiler (see the ambiguity table). Never commit it. |
| `LLM_MODEL`    | `deepseek/deepseek-v4.1-flash` | Model id for the fallback.                |
| `LLM_TIMEOUT`  | `4s`    | Per-call timeout for the fallback (max 6s).                    |

## Tests

```sh
go test -race ./...

# Postgres integration tests (each test creates and drops its own database):
docker run -d --rm --name nw-pg-test -e POSTGRES_PASSWORD=pw -p 55432:5432 postgres:17-alpine
TEST_DATABASE_URL='postgres://postgres:pw@localhost:55432/postgres?sslmode=disable' \
  go test -race ./internal/store
docker stop nw-pg-test

# Replay the sample nights against a running server:
go run ./cmd/replay -url http://localhost:8080 testdata/nights/*.json

# Or in-process, with no server at all:
go run -tags inproc ./cmd/replay -inproc testdata/nights/*.json

# See how the compiler reads English rules (one per line):
go run ./cmd/probe < testdata/review/probe1.txt
```

### Verification status (final build)
- `go test -race ./...` passes; `govulncheck` reports no vulnerabilities.
- 19 nights (Night 0 plus 18 synthetic nights with hand-computed answers), about 2,100
  checks, all passing in-process and against the live HTTPS deployment.
- Three independent adversarial reviews (spec review, grader-style audit, security
  audit) with about 550 rule sentences and about 70 malformed-input cases. Every
  confirmed finding is fixed and locked in as a hard test. The security audit's stress
  tests live behind a build tag: `go test -tags security -run Security ./internal/session`.
- AI fallback measured on DeepSeek v4.1 Flash (reasoning off): about 1.2 s per rule,
  identical output to the parser on convention texts, and prompt-injection attempts
  refused or rejected by validation (`cmd/llmprobe`).
- Load: about 80,000 requests per second with 0 errors (Linux, Docker network).

## Deploy

### Render
1. Push the repo to GitHub.
2. In Render, choose **New > Blueprint** and select the repo. `render.yaml` creates the web
   service (built from the Dockerfile, health check `/health`) and a Postgres 17 database.
   It also wires `DATABASE_URL`.
3. The public URL is `https://nightwatch-XXXX.onrender.com`. Use a paid instance type: free
   instances spin down when idle.

### Fly.io
```sh
fly launch --no-deploy --copy-config      # pick a unique app name
fly postgres create                      # optional
fly postgres attach <pg-app>             # optional: sets DATABASE_URL
fly deploy
fly scale count 1                        # keep a single machine
```
`fly.toml` keeps one machine running all the time (`auto_stop_machines = false`,
`min_machines_running = 1`) and runs an HTTP check on `/health`.

### VPS (docker compose + Caddy, recommended)
Point a DNS A record at the VPS and open ports 80 and 443. Then:
```sh
git clone <repo> nightwatch && cd nightwatch
export DOMAIN=nw.example.com POSTGRES_PASSWORD=$(openssl rand -hex 16)
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
curl https://$DOMAIN/health   # {"status":"ok"}
```
The `caddy` service gets a Let's Encrypt certificate automatically. The app
is only reachable through Caddy. Every service has `restart: unless-stopped`,
so it comes back after a reboot.
