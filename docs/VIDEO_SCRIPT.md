# Night Watch: explanation video script (team level_zero)

Target length: **about 4 minutes**. Each scene lists what to **say** and what to **show**.
Record the screen with a terminal and the README open. Speak calmly; the timings are guides.

---

## Scene 1: Intro (0:00–0:20)

**Show:** the README title, then a terminal running
`curl https://levelzero.gravitycompile.com/health`

**Say:**
> Hi, we are team **level_zero**, and this is **Night Watch**, the real-time rule
> engine for Byte City Bank. It is a Go service deployed at
> levelzero.gravitycompile.com. Every event of a banking night goes through one
> endpoint, `/decide`. The service puts the night back in order, keeps every
> balance right, turns the risk desk's English rules into exact rules, and answers
> synchronously, well inside the 8-second limit.

---

## Scene 2: Architecture (0:20–1:05)

**Show:** the README "Architecture" section, or this sketch drawn on screen:

```
POST /decide
   │  validate (400s: MALFORMED_JSON, MISSING_FIELD, INVALID_FIELD, UNKNOWN_*)
   ▼
Session manager ── one Session per session_id, each with its own lock
   │  reorder buffer: hold seq N+1 until seq N arrives, or give it up after gap_timeout
   ▼
Decision pipeline (§10.2): money in → frozen → funds → RULE ENGINE → hold capacity → freeze → apply
   │                                   ▲
   │                  compiled rules + 49 features + built-in facts
   ▼
JSON response ──► write-behind PostgreSQL (audit: events, responses, rulesets, ledger)
```

**Say:**
> The hot path is fully in memory. Each night is a Session with its own mutex, so
> nights never block each other, and inside a night events are processed strictly
> one at a time, in seq order. That single rule is what makes the balances safe in a
> rush of 30 requests: there is no double spending because there is exactly one
> writer per night.
>
> PostgreSQL is write-behind. Every response, event, ruleset version and ledger
> movement is stored append-only, but the request never waits for the database. On
> restart we replay the stored log and restore every night, so a duplicate after a
> restart still gets its original answer.

---

## Scene 3: Messy delivery (1:05–1:45)

**Show:** `internal/session/manager.go` (the `submit` and `onGapTimeout` functions),
then run:
`go run -tags inproc ./cmd/replay -inproc -v testdata/nights/syn_02_dropped_events.json`

**Say:**
> Events arrive out of order, twice, or never. When seq 5 arrives before seq 4, it
> waits in a reorder buffer. If seq 4 doesn't come within `gap_timeout_ms`, we give
> it up and move on, so nobody waits more than about 1.5 seconds. A late copy of a
> given-up event gets **409 STALE_SEQ**.
>
> Duplicates are compared on a canonical hash of the payload without
> `received_at`. The same payload gets the exact bytes of the first answer, even if
> the rules changed since. A different payload gets **409 PAYLOAD_MISMATCH**. An
> invalid event gets its 400 immediately and does not take its seq's turn.

---

## Scene 4: The rule compiler (1:45–2:45), the most important part

**Show:** run the probe on the Night 0 rule:

```sh
echo "If the customer has failed to log in 2 or more times in the 45 minutes before this event, and their SIM was swapped 60 minutes ago or less, hold it for the analysts as an account takeover, and keep checking the rest." | go run ./cmd/probe
```

Then an undefined one:

```sh
echo "If the customer's risk score is more than 80, decline it as an account takeover and don't check any further rules." | go run ./cmd/probe
```

**Say:**
> The rules arrive as spoken English. We wrote a **deterministic compiler**: no AI
> and no guessing, so the same text always gives the same rule, in under a
> millisecond.
>
> It works in five steps:
> 1. protect quoted values, so memo words are never read as instructions;
> 2. normalise fixed phrases like "X or more", "missing or null", and the four
>    kinds of outgoing payment;
> 3. cut out the outcome: decision, reason, freeze and stop;
> 4. parse the grouping: "both… and", "either… or", "all of these", "any one of
>    these", "it is not the case that";
> 5. link each phrase to the keyword table by its **signature**: which events it
>    counts, the key (same account, customer, card, device or payee), the window,
>    the filter, and whether the current event counts.
>
> That is how we tell near-twins apart, like `f.payers_60m` and
> `f.senders_to_cp_60m`, which differ only in whether this transfer counts.
> Anything the table does not define, like a risk score or failed logins in 50
> minutes, becomes a **missing** fact. It is never mapped to the nearest feature, so
> the leaf is false, exactly as the spec says. If one rule ever cannot be
> understood, we skip only that rule and keep the rest of the ruleset live.

---

## Scene 5: Money, facts and features (2:45–3:15)

**Show:** `internal/features/features.go` (the `Table` map), then the Night 0 seq 6
response with its `facts` object.

**Say:**
> All 49 features are one data table: event types, key, window, filter,
> aggregation, and whether the current event counts. One generic function computes
> them all over the night's history. Each feature has its own table-driven unit test.
>
> The pipeline follows section 10.2 step by step: money in is always credited;
> frozen accounts and insufficient funds are declined before the rules; a HOLD
> reserves the money and uses this Dhaka-hour's analyst capacity; analyst verdicts
> release or capture it, and a FRAUD verdict marks the payee as confirmed fraud.
> `facts` carries exactly the facts the enabled rules read, with null when missing.

---

## Scene 6: Testing and results (3:15–3:50)

**Show:** run both commands:

```sh
go test -race ./...
go run -tags inproc ./cmd/replay -inproc testdata/nights/*.json
```

**Say:**
> Testing was half our time. Besides Night 0, we wrote **18 synthetic nights** whose
> expected answers were calculated by hand from the spec. They cover out-of-order
> waves, dropped events, duplicates, every 400 and 409, hold capacity, freezes,
> verdicts, INTERNAL transfers, rule changes mid-night, rephrased rules and
> undefined facts.
>
> All 19 nights pass, about 2,100 checks, both locally and against the live HTTPS
> URL. The compiler has about 230 unit tests plus paraphrase sets it had never seen.
> Everything runs under Go's race detector. Under load in Linux the service handled
> about 80,000 requests per second with zero errors, and an independent review
> checked the code against the spec again.

---

## Scene 7: Decisions and close (3:50–4:10)

**Show:** the README section "Spec ambiguities and how we resolved them".

**Say:**
> Where the spec is silent we made one documented choice. For example, when
> several rules match, the strictest decision wins, and the reasons follow
> evaluation order. Every such decision is in the README.
>
> That's Night Watch: exact rules, correct money, messy delivery handled. Thank
> you from team level_zero!

---

### Recording checklist
- [ ] Run `go build ./...` once before recording, so the demo commands start fast.
- [ ] Use a large terminal font (16pt or more) and a dark theme.
- [ ] Hide or blur anything personal: notifications, other tabs, SSH hosts.
- [ ] Keep it under 5 minutes; it is used only for tie-breaks.
