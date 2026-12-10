# Night Watch: team validation guide (level_zero)

Use this guide to check our service against the two PDFs (Problem Statement and Rule
Language). Tick each box as you go. Send anything that looks wrong to the team leader
**with the spec section number**, by **9:30 PM**.

## ⚠️ Read first: testing the live server

You **may** test the live URL `https://levelzero.gravitycompile.com` until **9:30 PM**.
At 9:30 PM the team leader wipes the database, so the graders start clean.
**Stop sending traffic once the wipe is announced.**

- The replay tool is safe to run as often as you like. Every run adds a random suffix
  to each session ID (e.g. `S-014-3fa9c2d1`), so runs never collide with each other.
- For hand-made requests (curl, Postman), always use a session ID that starts with
  **`TEAM-yourname-`**, and start each new test with a new ID. Reusing a seq in an
  existing session returns the stored reply or a 409, which is correct behaviour, not
  a bug.

**Replay all 19 nights against the live server** (needs Go 1.27):
```sh
go run ./cmd/replay -url https://levelzero.gravitycompile.com testdata/nights/*.json
```
Expected: `PASS` for all 19 nights with `failed=0`. Night 2 and the other gap nights
take a few seconds, because they wait out the gap timeouts.

**Hand-made request example:**
```sh
curl -s https://levelzero.gravitycompile.com/decide -H 'Content-Type: application/json' -d '{
  "session_id":"TEAM-alice-1","seq":1,"type":"SESSION_START", ... }'
```
Copy a full event from `testdata/nights/night0_P-03.json` (the `"event"` objects)
and change only `session_id`.

---

## 1. Get the code and run it locally

```sh
git clone https://github.com/assajeeb/level-zero-night-watch.git
cd level-zero-night-watch
```

**Option A: locally with Go 1.27, no database needed (fastest)**
```sh
go test -race ./...                                              # all unit tests
go run -tags inproc ./cmd/replay -inproc testdata/nights/*.json  # all 19 nights
```
Expected: every package `ok`, and `PASS` for all 19 nights with `failed=0`.

**Option B: with Docker (service + PostgreSQL, like production)**
```sh
docker compose up -d --build
curl localhost:8080/health
go run ./cmd/replay -url http://localhost:8080 testdata/nights/*.json
docker compose down -v      # clean up afterwards
```

**Show every request and response for one night:**
```sh
go run -tags inproc ./cmd/replay -inproc -v testdata/nights/night0_P-03.json
```

**See how the compiler reads any English rule** (one rule per line):
```sh
echo "If the amount is 50000 Taka or more, decline it as mule activity and don't check any further rules." | go run ./cmd/probe
```

---

## 2. Checklist against the Problem Statement PDF

Each line gives the spec point, where it lives in the code, and what to check.

### Endpoints and errors
- [ ] `GET /health` → 200 `{"status":"ok"}` (`internal/api/api.go`)
- [ ] `POST /decide` response shape matches the PDF field for field (`internal/session/session.go`)
- [ ] 400 codes: MALFORMED_JSON, MISSING_FIELD (absent **or null**), INVALID_FIELD, UNKNOWN_TYPE (`internal/session/validate.go`). Night: `syn_04_validation`
- [ ] 404/409 codes: UNKNOWN_SESSION, UNKNOWN_ACCOUNT, STALE_SEQ, PAYLOAD_MISMATCH (`internal/session/manager.go`)
- [ ] Timestamps: only `YYYY-MM-DDTHH:MM:SS+06:00` is accepted; anything else → INVALID_FIELD
- [ ] Fields the spec doesn't list are ignored (stripped before hashing and storing)

### Delivery: order, duplicates, gaps
- [ ] Out-of-order events wait in a reorder buffer and are processed in seq order. Night: `syn_01_ooo_waves`
- [ ] A missing seq is given up after `gap_timeout_ms`; a late copy of it gets 409 STALE_SEQ. Night: `syn_02_dropped_events`
- [ ] A duplicate with the same payload (ignoring `received_at`) gets the **identical** first reply; a changed payload gets 409 PAYLOAD_MISMATCH. Night: `syn_03_duplicates`
- [ ] An invalid event gets its 400 at once and does **not** take its seq's turn
- [ ] Every reply arrives well under the 8-second limit (worst case is about the gap timeout)

### Money and the decision pipeline (§10.2 order)
- [ ] Money-in is always credited → APPROVE `["NONE"]`
- [ ] A frozen account → DECLINE ACCOUNT_FROZEN, **before** the rules. Night: `syn_06_freeze_frozen`
- [ ] Insufficient funds → DECLINE INSUFFICIENT_FUNDS, before the rules. Night: `syn_08_internal_funds`
- [ ] A HOLD over the analysts' hourly capacity (Dhaka clock hour) → APPROVE HOLD_CAPACITY_EXCEEDED. Night: `syn_05_hold_capacity`
- [ ] A DECLINE from a rule with freeze → the account is frozen for later events
- [ ] APPROVE debits; an INTERNAL transfer credits the receiver; HOLD reserves the money
- [ ] Analyst verdicts: FRAUD releases the reserved money; LEGIT captures it; a FRAUD verdict on a transfer marks the payee as confirmed fraud. Night: `syn_07_analyst_verdicts`

### Facts and features (Problem Statement §2 tables)
- [ ] `facts` holds exactly the facts read by the **enabled** rules, `null` when missing
- [ ] All 49 `f.*` features: same events, key, window, filter, and current event in or out. Table: `internal/features/features.go`; tests: `features_test.go`, `review_test.go`. Nights: `syn_13`–`syn_16`
- [ ] Time windows include both ends: `[t − W, t]`
- [ ] Built-in facts (`txn.*`, `account.*`, `payee.*`): `internal/session/facts.go`

---

## 3. Checklist against the Rule Language PDF

- [ ] Operators §1.3/1.4: types are strict (`"100"` ≠ `100`); a missing fact makes every condition false except `is_missing`, and that includes `neq` and `not_in`. Night: `syn_18_operators`
- [ ] `contains_any` ignores case and Unicode form (Bangla works)
- [ ] Rules run in priority order, then by id; `stop` ends the evaluation. Night: `syn_11_priority_ties_disabled`
- [ ] Disabled rules are not evaluated and their facts are not reported
- [ ] Grouping words: "both… and", "either… or", "all of these", "any one of these", "it is not the case that" (covers the whole group). Night: `syn_09_rephrased_rules`
- [ ] Undefined facts and windows (e.g. "risk score", "failed logins in 50 minutes") count as **missing** and are never matched to the nearest feature. Night: `syn_10_undefined_missing_types`
- [ ] Rules sent mid-night replace the old ruleset for later events only

**Try your own rewordings.** Pick rules from the PDFs, reword them the way the risk desk
might, and run them through `cmd/probe`. Check the `fact`, `op`, `value`, `decision`,
`reason`, `freeze` and `stop` against what the English means. **This is the most
valuable check you can do.** Report any text that compiles to something wrong, or
comes back `ERR` although it follows the PDF's wording conventions.

---

## 4. Choices we made where the spec is silent

Full table: README → "Spec ambiguities and how we resolved them". Please sanity-check these:

| Situation | Our choice |
|---|---|
| Several rules match | **Confirmed by the organisers:** the strictest decision wins (DECLINE > HOLD > APPROVE); `reason_codes` only from matched rules with the winning decision, in evaluation order, de-duplicated |
| No rule matches | The ruleset's default decision and reason |
| A rule our parser cannot understand | The AI fallback tries it, with strict checks; if that also fails, only that rule is skipped and the ruleset still gets an ACK (a 422 only for unreadable JSON) |
| Hold capacity | Counted per Dhaka clock hour; a later verdict does not give the slot back |
| Duplicate after the rules changed | Still the original stored reply |
| Server restart | Every night is restored from PostgreSQL, so duplicates still get their first answers |

---

## 5. What is already verified

- All unit tests pass under the Go race detector; `govulncheck` finds nothing.
- 19 nights (Night 0 plus 18 synthetic ones with hand-calculated answers): about 2,100 checks, all passing locally and on the live server.
- Three independent reviews: a spec review (every feature, the pipeline, ordering, validation), a grader-style audit (about 70 malformed inputs, concurrent bursts, timing boundaries), and a security audit (resource exhaustion, SQL, secrets, prompt injection). Together they tried about 550 rule sentences. Every confirmed finding is fixed and is now a hard test.
- AI fallback (DeepSeek through OpenRouter) is on for the live server. It is asked only for rule texts our parser rejects, with a 4 s limit and strict checks on every answer. Rule texts that compile today never reach it.
- Load: about 80,000 requests per second with zero errors in a Linux test.

## Deadlines
- **Before 10:00 PM:** the team leader submits the URL, the repo and the video.
- **10:00–10:05 PM:** make the repo public. No commits or redeploys after 10:00 PM.
