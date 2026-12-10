# Night Watch: explanation video script (team level_zero)

**Length:** about 4½ minutes (keep it under 5).
Each scene has **🎬 SHOW** (what's on screen) and **🎙 SAY** (roughly what to say).
Don't read it word for word. Talk like you're explaining it to a friend, and pause
whenever something is running on screen.

> **Before you press record**
> - Open a terminal in the repo folder, with a big font, a dark theme and notifications off.
> - Run this once so the demos start instantly:
>   `go build ./... && go run -tags inproc ./cmd/replay -inproc testdata/nights/night0_P-03.json`
> - Have `README.md` open in your editor.

---

## Scene 1: Hello (0:00 – 0:25)

🎬 **SHOW:**
```sh
curl https://levelzero.gravitycompile.com/health
```

🎙 **SAY:**
> "Hi! We're team level_zero, and this is Night Watch.
>
> Picture a night at Byte City Bank. Payments keep coming in. Some arrive late, some
> arrive twice, some never arrive at all. And the fraud rules? They come in as plain
> English from the risk desk, and they can change in the middle of the night.
>
> Night Watch takes all of that and decides every payment, correctly, in real time.
> It's live right now, and as you can see, it's healthy."

---

## Scene 2: What makes it hard (0:25 – 0:45)

🎬 **SHOW:** type these three lines in your editor (or show them on a slide):
```
1. Messy delivery
2. Rules written in English
3. Money that must always be exact
```

🎙 **SAY:**
> "When we read the problem, we saw three hard parts.
> One, the events arrive in a mess.
> Two, the rules are sentences, not code.
> And three, the money. Every balance, every hold, every freeze has to be exactly
> right, even when thirty requests hit the same night at the same moment.
> Let me show you how we handled each one."

---

## Scene 3: How it's built (0:45 – 1:25)

🎬 **SHOW:** this diagram (paste it in the editor):
```
POST /decide
   │ check the request first (bad input → 400 straight away)
   ▼
one Session per night, each with its own lock
   │ reorder buffer: wait for the missing seq, or give it up after the timeout
   ▼
decision steps: money in → frozen? → enough money? → RULES → hold limit → freeze → apply
   ▼
answer ─────► saved to PostgreSQL in the background
```

🎙 **SAY:**
> "Here's the big picture.
>
> First, we check the request. If it's broken, it gets its error right away and it
> never holds anything up.
>
> Then, each night lives in memory as its own session, with its own lock. So
> different nights run side by side, but inside one night we handle events strictly
> one at a time, in order. That one decision is what keeps the money safe. There's
> never two things changing the same balance at once.
>
> And everything is saved to PostgreSQL in the background, so no request ever waits
> for the database. If the server restarts, it reloads every night exactly where it
> left off."

---

## Scene 4: Messy delivery (1:25 – 2:05)

🎬 **SHOW:** run this and scroll slowly. Point at seq 4 (answered after 1.5 s) and
at the `STALE_SEQ` line:
```sh
go run -tags inproc ./cmd/replay -inproc -v testdata/nights/syn_02_dropped_events.json | less
```
Then this one, and point at a repeated answer and a `PAYLOAD_MISMATCH`:
```sh
go run -tags inproc ./cmd/replay -inproc -v testdata/nights/syn_03_duplicates.json | less
```

🎙 **SAY:**
> "So what happens when things go wrong? In this night, seq 3 just never shows up.
> When seq 4 comes in, it waits, and you can see it's answered after exactly
> one and a half seconds. That's the night's gap timeout. Then we give up on seq 3
> and keep going. And when seq 3 finally turns up late, it gets a 409 STALE_SEQ, and
> it doesn't touch the money.
>
> Duplicates work the same way. If the exact same event comes twice, you get the exact
> same answer back, even if the rules changed in between. But if someone sends the
> same seq with different content, that's a PAYLOAD_MISMATCH."

---

## Scene 5: Turning English into rules (2:05 – 3:15)

🎬 **SHOW:** run them one by one and give each output a second:
```sh
echo "If the customer has failed to log in 2 or more times in the 45 minutes before this event, and their SIM was swapped 60 minutes ago or less, hold it for the analysts as an account takeover, and keep checking the rest." | go run ./cmd/probe
```
```sh
echo "If it is not the case that all of these are true: the amount is less than 100 Taka, the customer is a student, and it was sent by RTGS, then hold it for the analysts as mule activity and keep checking the rest." | go run ./cmd/probe
```
```sh
echo "If the customer's risk score is more than 80, decline it as an account takeover and don't check any further rules." | go run ./cmd/probe
```

🎙 **SAY:**
> "This is the part we're most proud of. The risk desk writes rules in normal English,
> and we wrote our own compiler that turns them into exact rules. No guessing, and the
> same sentence always gives the same rule.
>
> *(first one)* Look at this one. 'Failed to log in, 2 or more times, in 45 minutes'
> becomes exactly the right feature. We match each phrase to the spec's keyword table
> by what it really means: which events, for whom, over what time window. That's how
> we tell apart features that look almost identical.
>
> *(second one)* This one's tricky. 'It is not the case that all of these are true'
> has to wrap the whole group, and it does.
>
> *(third one)* And here's a trap. A 'risk score' doesn't exist in the spec. So
> instead of guessing the closest thing, we mark it as missing, and the rule simply
> doesn't fire. That's exactly what the spec asks for.
>
> And for the odd sentence our parser can't read at all, we added a safety net: an AI
> fallback, which the spec allows. It only ever sees sentences our parser gave up on.
> Every answer it gives is checked strictly, and if anything looks wrong, we throw it
> away. If it fails, we skip just that one rule, and the rest keep working."

---

## Scene 6: The money (3:15 – 3:40)

🎬 **SHOW:** scroll through `internal/features/features.go` (the feature table), then
show one Night 0 answer from the `-v` output with its `decision`, `reason_codes` and
`facts`.

🎙 **SAY:**
> "All 49 features from the spec live in one table: which events they count, the
> time window, the filters. One small function works them all out.
>
> The money follows the spec step by step. Money coming in is always credited.
> Frozen accounts and empty balances are declined before the rules even run. A hold
> puts the money aside and uses up one of that hour's analyst slots. And when an
> analyst says fraud or legit, we release or capture the money.
>
> And every answer shows its facts, exactly what the rules looked at, so you can see
> why it decided what it did."

---

## Scene 7: Did it actually work? (3:40 – 4:20)

🎬 **SHOW:** run both, and let the green output sit for a second:
```sh
go test -race ./...
go run -tags inproc ./cmd/replay -inproc testdata/nights/*.json testdata/grader_live/*.json
```

🎙 **SAY:**
> "Honestly, testing took about half our time. Apart from Night 0, we built our own
> test nights, each one with answers we worked out by hand from the spec. Out of
> order, dropped events, duplicates, every error, hold limits, freezes, analyst
> verdicts, rule changes in the middle of the night.
>
> That's 24 nights and over 3,000 checks, and they all pass, here and on the live
> server. It all runs under Go's race detector, and in a load test it handled around
> 80,000 requests a second without a single error.
>
> We also tried hard to break it ourselves. A spec review, a grader-style attack with
> hundreds of reworded rules, and a security audit. Everything they found, we fixed,
> and turned into a test so it can't come back."

---

## Scene 8: Wrap up (4:20 – 4:35)

🎬 **SHOW:** README → "Spec ambiguities and how we resolved them".

🎙 **SAY:**
> "Wherever the spec left something open, we made one clear choice and wrote it down
> right here. And when the organisers clarified how multiple matching rules work, we
> updated it to match.
>
> So that's Night Watch: exact rules, correct money, and messy delivery handled.
> Thanks for watching, from team level_zero!"

---

## Short version (about 60 seconds, if you need it)
1. **Hello:** "Night Watch decides every Byte City payment in real time." Show `/health`.
2. **How:** one lock per night, a reorder buffer for messy delivery, saved to Postgres in the background. Show the diagram.
3. **Rules:** our own English-to-rule compiler; things the spec doesn't define are treated as missing, never guessed; an AI safety net that's checked strictly. Show the risk-score demo.
4. **Proof:** 24 nights, over 3,000 checks, all passing. Show the replay output.

## Recording tips
- **Cmd + Shift + 5 → Options → Microphone → MacBook Microphone → Record.**
- Record 10 seconds first and play it back to check your voice.
- If you stumble, just pause and say the sentence again. You can cut it later, or leave it in; it's fine.
- Smile a little when you talk. It really does change how it sounds.
