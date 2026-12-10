# Changelog

## [0.3.0] - 2026-12-10 (evening)

### Added
- Deterministic English→rule compiler (`internal/rules/compile*.go`). It links each
  phrase to the keyword table by signature (types, key, window, filter, aggregation,
  whether the current event counts). Anything the table does not define becomes an
  `undefined:` fact, which is always missing. It has about 230 unit tests plus two
  independent paraphrase probe sets (`testdata/probes`, `cmd/probe`).
- Replay harness (`cmd/replay`) and 18 synthetic nights with hand-computed answers.
  All 19 nights pass, Night 0 included.
- `cmd/loadgen` load generator and an engine benchmark (~2.6 µs/event).
- VPS deployment without Docker (`deploy/vps`): a hardened systemd unit, a Caddy
  site with the `Server` header stripped, a localhost-only PostgreSQL 16, and
  deploy/uninstall scripts.

### Changed
- Go 1.27.5 toolchain and updated dependencies; `govulncheck` reports nothing.
- Fields the spec does not list for an event type are ignored (Problem Statement §7.2),
  both for facts and features and for payload identity.
- `LISTEN_ADDR` lets the server bind to localhost behind a reverse proxy.

## [0.2.0] - 2026-12-10

### Added
- Core engine:
  - validation (every 400 code);
  - reorder buffer with gap give-up, STALE_SEQ and PAYLOAD_MISMATCH;
  - pipeline steps 1–7, hold capacity per Dhaka hour, analyst verdicts, freeze;
  - all 49 features as a data table;
  - strict evaluator.

## [0.1.0] - 2026-12-10

### Added
- HTTP service: `POST /decide`, `GET /health`.
- In-memory session engine with a serial processor and reorder buffer for each session.
- Optional write-behind Postgres store (`internal/store`): non-blocking `Submit`, a
  single writer that groups batches into transactions, retry with backoff, restore on
  startup via `LoadAll`.
- Embedded golang-migrate schema (`migrations/000001_init`). The audit tables are
  append-only and a trigger blocks UPDATE/DELETE on them.
- Dockerfile (distroless, non-root), docker-compose with Postgres 17, `render.yaml`,
  `fly.toml`.
