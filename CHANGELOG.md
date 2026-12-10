# Changelog

## [0.4.0] - 2026-12-10 (final, before submission)

### Changed (organiser clarification, 10 Dec)
- `reason_codes` now holds only the reasons of matched rules whose decision is the
  winning (strictest) decision. `matched_rules` still lists every matched rule.

### Security (from the security audit)
- A far-ahead `seq` no longer walks every missing integer: gaps over 4096 jump to the
  next buffered seq (one give-up row). Before, one ~500-byte request could exhaust memory.
- The idle-session janitor skips busy sessions (`TryLock`) instead of blocking every request.
- Compile cost is bounded: a rule text over 8 KiB, or over 64 KiB of text per ruleset, is
  skipped (never sent to the fallback). The longest sample rule is 1.3 KB.
- Restore lifts the 5 s statement timeout for its one large read, so a restart after many
  hours of traffic cannot silently start empty.
- AI fallback: at most 8 calls per ruleset, a negative cache for unusable replies, and a
  4 KiB text cap.

### Added (AI fallback)
- Optional AI fallback compiler (`internal/llm`, OpenRouter), asked only for enabled rule
  texts the deterministic compiler rejects. Calls for one ruleset run concurrently with
  a 4 s timeout; every answer is strictly validated against the keyword table; results
  are cached per text in the `llm_cache` table (migration 000002); restore is cache-only,
  so restarts are deterministic. Off unless `OPENROUTER_API_KEY` is set.

### Changed
- A rule whose text cannot be compiled is skipped on its own; the ruleset still gets the
  ACK and its other rules go live. A 422 is kept only for unreadable ruleset JSON.
- Timestamps must be exactly `YYYY-MM-DDTHH:MM:SS+06:00` (§7.2); anything else is INVALID_FIELD.
- A panic while processing one event is recovered and answered with 500 for that event
  only. The night and the process keep running.

### Fixed (compiler, from two independent reviews)
- "it is not the case that all of these / any one of these: A, B, and C" now negates the
  whole list.
- Stop and continue connectives ("After that, …", "… after this one"), "When all three
  hold," and "Do not forget to freeze the account" are now understood.
- Plain-word enums: "sent internally", "an MFS cash-out or a transfer", "sent by NPSB or
  BEFTN", and unquoted lists followed by another condition ("the rail is one of NPSB,
  BEFTN, and …") no longer split.
- Include-current markers ("with this one added", "this payment as well") pick the
  inclusive feature.
- "the payee's / customer's account is (not) equal to …" compiles to the account ID,
  not the account age.
- Features are preferred over event fields that are always missing on money-out events
  (`f.new_device`, `f.last_reset_method`).
- Failed-login wordings ("did not work", "were not successful") map to the
  failed-login features.
- A bare "not" that cannot be mapped to `neq` now fails the compile instead of being
  dropped silently.

### Added
- `testdata/review/` and `testdata/grader/`: about 550 probe sentences from the two
  reviews. Every fixed case is a hard test (`compile_review_test.go`,
  `compile_grader_test.go`, `review_test.go`).
- `docs/TEAM_VALIDATION.md` and `docs/VIDEO_SCRIPT.md`.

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
