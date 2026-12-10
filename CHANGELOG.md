# Changelog

## [0.1.0] - 2026-12-10

### Added
- HTTP service: `POST /decide`, `GET /health`.
- In-memory session engine with a serial processor and reorder buffer for each session.
- Optional write-behind Postgres store (`internal/store`):
  - non-blocking `Submit` onto a bounded queue
  - a single writer that groups batches into one transaction
  - retry with backoff
  - restore on startup via `LoadAll`
- Embedded golang-migrate schema (`migrations/000001_init`). The audit tables are
  append-only and a trigger blocks UPDATE/DELETE on them.
- Dockerfile (distroless, non-root), docker-compose with Postgres 17, `render.yaml` and
  `fly.toml`.
