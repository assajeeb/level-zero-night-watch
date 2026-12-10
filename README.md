# Night Watch

A Go HTTP service for the RUET CSE Fest 2K27 "Night Watch" problem. It takes streams of
bank events ("nights") on `POST /decide` and returns a decision for each event.
`GET /health` returns `{"status":"ok"}`.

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
```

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
