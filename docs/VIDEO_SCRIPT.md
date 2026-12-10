# Night Watch: explanation video script (team level_zero)

**Length:** about 4¾ minutes (the hard limit we give ourselves is 5).
**Story:** *the problem → how we solved it → proof that it works.*
Each scene has **🎬 SHOW** (what is on screen), **🎙 SAY** (what to say) and **⏱** (time).
Say the lines naturally. You don't need to read them word for word.

> **Before recording**
> - Open a terminal in the repo with a large font (16pt or more), a dark theme and notifications off.
> - Run `go build ./... && go run -tags inproc ./cmd/replay -inproc testdata/nights/night0_P-03.json` once, so the demos start instantly.
> - Open `README.md` in the editor at the "Architecture" section.
> - Record the demos **locally**. Only the `/health` call goes to the live server.

---

## Scene 1: Hook ⏱ 0:00 – 0:25

🎬 **SHOW:** a terminal with one command, then the response:
```sh
curl https://levelzero.gravitycompile.com/health
```

🎙 **SAY:**
> "Imagine one night at Byte City Bank. Thousands of payments arrive late, out of
> order, sometimes twice, and the fraud rules arrive as plain English from the risk
> desk, changing during the night.
>
> We're team **level_zero**, and this is **Night Watch**: a Go service, live at
> levelzero.gravitycompile.com, that decides every payment correctly and keeps every
> taka in the right place, in real time."

---

## Scene 2: The three hard problems ⏱ 0:25 – 0:50

🎬 **SHOW:** a simple title card (or bullet points typed in an editor):
```
1. Messy delivery   → out of order, duplicates, missing events
2. English rules    → must become exact, deterministic logic
3. Money            → balances, holds, freezes, analyst verdicts, always exact
```

🎙 **SAY:**
> "We saw three hard problems. First, delivery is messy. Second, the rules are human
> sentences that must become exact logic, with no guessing. Third, the money: every
> balance, hold and freeze must be exactly right, even when 30 requests hit the same
> night at once. Let me show how we solved each one."

---

## Scene 3: Architecture ⏱ 0:50 – 1:30

🎬 **SHOW:** this diagram (paste it in the editor or draw it):
```
POST /decide
   │ 1. validate   → 400 MALFORMED_JSON / MISSING_FIELD / INVALID_FIELD / UNKNOWN_TYPE
   ▼
Session manager  → one Session per session_id, each with its own lock
   │ 2. reorder buffer: seq N+1 waits for seq N, or N is given up after gap_timeout
   ▼
Decision pipeline (§10.2)
   money in → frozen? → enough funds? → RULE ENGINE → hold capacity → freeze → apply
   ▼
JSON response ─────► PostgreSQL write-behind (append-only audit log, restore on restart)
```

🎙 **SAY:**
> "Every request goes through one path. We validate it first, so a bad event gets its
> 400 immediately and never blocks the night.
>
> Each night is a **Session** in memory with its own lock. Different nights run in
> parallel, but inside one night events are processed **one at a time, in seq
> order**. That single design choice removes double spending and race conditions:
> there is only ever one writer per night.
>
> PostgreSQL is **write-behind**. Every event, answer, ruleset and ledger movement is
> stored in append-only tables, but no request waits for the database. If the server
> restarts, we replay the log and every night comes back exactly as it was."

---

## Scene 4: Messy delivery, live demo ⏱ 1:30 – 2:10

🎬 **SHOW:** run the dropped-events night and point at the `STALE_SEQ` lines
(the description at the top explains the scenario):
```sh
go run -tags inproc ./cmd/replay -inproc -v testdata/nights/syn_02_dropped_events.json | less
```
Then the duplicates night, and point at a repeated reply and a `PAYLOAD_MISMATCH`:
```sh
go run -tags inproc ./cmd/replay -inproc -v testdata/nights/syn_03_duplicates.json | less
```

🎙 **SAY:**
> "Here is a night with dropped and late events. Seq 3 never arrives, so when seq 4
> comes in it waits in a **reorder buffer**. You can see it: seq 4 is answered after
> exactly 1.5 seconds, the night's `gap_timeout_ms`. Then we give seq 3 up and move on.
> When the lost seq 3 finally shows up, it gets **409 STALE_SEQ**, with no effect on
> the money.
>
> Duplicates are matched on a hash of the payload without `received_at`. The same
> payload gets back **the exact bytes of the first answer**, even if the rules have
> changed since. A changed payload gets **409 PAYLOAD_MISMATCH**."

---

## Scene 5: English → rules, the heart of the project ⏱ 2:10 – 3:25

🎬 **SHOW:** run the compiler on a real rule:
```sh
echo "If the customer has failed to log in 2 or more times in the 45 minutes before this event, and their SIM was swapped 60 minutes ago or less, hold it for the analysts as an account takeover, and keep checking the rest." | go run ./cmd/probe
```
Then a tricky one:
```sh
echo "If it is not the case that all of these are true: the amount is less than 100 Taka, the customer is a student, and it was sent by RTGS, then hold it for the analysts as mule activity and keep checking the rest." | go run ./cmd/probe
```
Then one with an undefined fact:
```sh
echo "If the customer's risk score is more than 80, decline it as an account takeover and don't check any further rules." | go run ./cmd/probe
```

🎙 **SAY:**
> "This is the heart of the project. The risk desk writes rules in English, and we
> compile them with a **deterministic compiler**: no AI, no guessing. The same
> sentence always gives the same rule, in under a millisecond.
>
> *(first output)* Each phrase is matched to the spec's keyword table by its
> **signature**: which events it counts, for which key, over which window, and whether
> this event counts. That is how we separate near-twins like `f.payers_60m` and
> `f.senders_to_cp_60m`, which differ only in whether the current transfer is
> included.
>
> *(second output)* Grouping words like 'it is not the case that all of these' wrap
> exactly the group they cover.
>
> *(third output)* A 'risk score' is not in the spec, so it becomes a **missing**
> fact and the condition is false. We never map it to the nearest feature.
>
> And for the rare sentence our parser can't read, we added a **safety net**: an AI
> fallback, DeepSeek through OpenRouter, which the spec explicitly allows. It is only
> ever asked about sentences the parser rejects, so it can never change a rule we
> already understand. It has a 4-second limit, and every answer is checked strictly
> against the keyword table, so an invented fact is thrown away. Answers are cached in
> Postgres, so the same sentence always gets the same rule, even after a restart. If
> the AI fails, we skip just that one rule and keep the rest live."

---

## Scene 6: Money and facts ⏱ 3:25 – 3:50

🎬 **SHOW:** `internal/features/features.go` (scroll the feature table), then one
Night 0 response from the `-v` output showing `decision`, `reasons` and `facts`.

🎙 **SAY:**
> "All **49 features** live in one data table: event types, key, window, filter,
> aggregation, and whether the current event counts. One generic function computes all
> of them, and each has its own table-driven test.
>
> The money follows section 10.2 step by step. Deposits are always credited. Frozen
> accounts and insufficient funds are declined before the rules run. A HOLD reserves
> the money and uses up this Dhaka hour's analyst capacity. Analyst verdicts release
> or capture it, and a FRAUD verdict marks the payee as confirmed fraud. Every answer
> shows its `facts`: exactly what the rules read, `null` when missing."

---

## Scene 7: Proof and security ⏱ 3:50 – 4:30

🎬 **SHOW:** run both, and let the green output sit on screen for a second.
Optionally also show `CHANGELOG.md` → 0.4.0 (the review and security fixes):
```sh
go test -race ./...
go run -tags inproc ./cmd/replay -inproc testdata/nights/*.json testdata/grader_live/*.json
```

🎙 **SAY:**
> "We spent about half our time on testing. Besides Night 0, we wrote **18 synthetic
> nights**, and a grader-style audit added 5 more, with hand-calculated answers for every edge case we could find: waves,
> drops, duplicates, every error code, hold capacity, freezes, verdicts, internal
> transfers, rule changes mid-night and undefined facts.
>
> That's **24 nights and about 3,200 checks, all passing**, locally and against the
> live HTTPS server. Everything runs under Go's race detector. In a Linux load test we
> handled about **80,000 requests per second with zero errors**.
>
> Then we attacked our own code. An **independent reviewer** checked everything
> against the spec, and a **grader-style audit** tried hackathon tricks: malformed
> JSON, bursts of concurrent duplicates, timing boundaries, and about **550 reworded
> rules**. Every compiler issue it found is fixed and locked in as a hard test.
>
> A **security audit** went further. A single request with a huge sequence jump could
> have exhausted memory, and an enormous rule text could have tied up the CPU. Both are
> now bounded, and we tested prompt-injection attacks on the AI fallback: it refuses
> them, and the API key never leaves the server."

---

## Scene 8: Close ⏱ 4:30 – 4:45

🎬 **SHOW:** README → "Spec ambiguities and how we resolved them".

🎙 **SAY:**
> "Where the spec was silent, we made one clear choice and wrote it down. For
> example, when several rules match, the strictest decision wins and only the winning
> rules' reasons are reported, which the organisers later confirmed. It's all in the
> README.
>
> Exact rules. Correct money. Messy delivery handled. That's Night Watch, from team
> **level_zero**. Thank you!"

---

## Optional: 60-second version (if a short cut is needed)
1. **(0–10s)** Hook: "Night Watch decides every Byte City payment in real time." Show the `/health` call.
2. **(10–25s)** One lock per night, a reorder buffer, write-behind Postgres. Show the diagram.
3. **(25–45s)** The deterministic English compiler, undefined → missing, and the validated AI fallback for the rare sentence it can't read. Show the probe on the risk-score rule.
4. **(45–60s)** 24 nights and about 3,200 checks passing, race-free, about 80k req/s, three independent audits (spec, grader, security). Show the replay output.

## Recording tips
- Hide anything personal: notifications, other tabs, SSH hosts, email.
- If a demo command scrolls too fast, pipe it to `| less` and page through.
- Record each scene separately and join them; it's easier to redo one mistake.
- Talk to one person, not to "the judges". Keep it calm and clear.
