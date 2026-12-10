package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-migrate/migrate/v4"
	migratepgx "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/assajeeb/nightwatch/migrations"
)

const (
	queueSize      = 100_000
	maxCoalesce    = 256 // batches written per transaction
	maxRetries     = 4
	writeTimeout   = 15 * time.Second
	statementLimit = "5000" // ms
)

// Postgres is a write-behind Sink backed by PostgreSQL. Submit never blocks;
// a single writer goroutine persists batches in submission order.
type Postgres struct {
	pool *pgxpool.Pool

	mu     sync.RWMutex // guards closed + send on queue
	closed bool
	queue  chan Batch

	ctx    context.Context // writer context; cancelled when Close gives up
	cancel context.CancelFunc
	done   chan struct{}

	dropped atomic.Int64
	written atomic.Int64
	failed  atomic.Int64
}

var _ Sink = (*Postgres)(nil)

// Open connects to dsn, applies migrations and starts the writer.
// Bound ctx with a timeout: a dead DB must not delay startup for long.
func Open(ctx context.Context, dsn string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse dsn: %w", err)
	}
	cfg.MaxConns = 5
	cfg.MinConns = 1
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	if cfg.ConnConfig.ConnectTimeout == 0 {
		cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = statementLimit
	cfg.ConnConfig.RuntimeParams["application_name"] = "nightwatch"

	if err := migrateUp(ctx, cfg.ConnConfig); err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}

	wctx, cancel := context.WithCancel(context.Background())
	p := &Postgres{
		pool:   pool,
		queue:  make(chan Batch, queueSize),
		ctx:    wctx,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go p.writer()
	return p, nil
}

func migrateUp(ctx context.Context, cc *pgx.ConnConfig) error {
	db := stdlib.OpenDB(*cc.Copy())
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("store: migrate connect: %w", err)
	}
	drv, err := migratepgx.WithInstance(db, &migratepgx.Config{})
	if err != nil {
		return fmt.Errorf("store: migrate driver: %w", err)
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("store: migrate source: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", drv)
	if err != nil {
		return fmt.Errorf("store: migrate init: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("store: migrate up: %w", err)
	}
	return nil
}

// Submit enqueues b without blocking. If the queue is full or the store is
// closed, the batch is dropped and logged.
func (p *Postgres) Submit(b Batch) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return
	}
	select {
	case p.queue <- b:
	default:
		if n := p.dropped.Add(1); n == 1 || n%1000 == 0 {
			log.Printf("store: queue full, dropped %d batch(es) so far", n)
		}
	}
}

// Close stops accepting batches, flushes the queue and closes the pool.
// If ctx expires first, pending writes are abandoned.
func (p *Postgres) Close(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		<-p.done
		return nil
	}
	p.closed = true
	close(p.queue)
	p.mu.Unlock()

	var err error
	select {
	case <-p.done:
	case <-ctx.Done():
		err = fmt.Errorf("store: close: %w (pending writes abandoned)", ctx.Err())
		p.cancel()
		<-p.done
	}
	p.cancel()
	p.pool.Close()
	return err
}

// Stats returns counters (batches written, failed after retries, dropped).
func (p *Postgres) Stats() (written, failed, dropped int64) {
	return p.written.Load(), p.failed.Load(), p.dropped.Load()
}

func (p *Postgres) writer() {
	defer close(p.done)
	buf := make([]Batch, 0, maxCoalesce)
	for {
		b, ok := <-p.queue
		if !ok {
			return
		}
		buf = append(buf[:0], b)
	drain:
		for len(buf) < maxCoalesce {
			select {
			case b, ok := <-p.queue:
				if !ok {
					break drain
				}
				buf = append(buf, b)
			default:
				break drain
			}
		}
		p.persist(buf)
		clear(buf) // release payload references
	}
}

// persist writes bs in one transaction with retries. If the group still
// fails with a server-side (data) error, batches are retried one by one so a
// single bad batch only loses itself; connectivity errors drop the group.
func (p *Postgres) persist(bs []Batch) {
	if p.ctx.Err() != nil { // Close gave up: abandon silently
		p.failed.Add(int64(len(bs)))
		return
	}
	err := p.writeRetry(bs)
	if err == nil {
		p.written.Add(int64(len(bs)))
		return
	}
	var pgErr *pgconn.PgError
	if len(bs) == 1 || !errors.As(err, &pgErr) || p.ctx.Err() != nil {
		p.failed.Add(int64(len(bs)))
		log.Printf("store: dropping %d batch(es) after retries: %v", len(bs), err)
		return
	}
	bad := 0
	for i := range bs {
		if err := p.writeOnce(bs[i : i+1]); err != nil {
			if bad == 0 {
				log.Printf("store: dropping batch for session %q: %v", bs[i].SessionID, err)
			}
			bad++
			continue
		}
		p.written.Add(1)
	}
	if bad > 0 {
		p.failed.Add(int64(bad))
		log.Printf("store: %d of %d batch(es) dropped in group", bad, len(bs))
	}
}

func (p *Postgres) writeRetry(bs []Batch) error {
	backoff := 100 * time.Millisecond
	var err error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if err = p.writeOnce(bs); err == nil {
			return nil
		}
		if p.ctx.Err() != nil || isDataError(err) || attempt == maxRetries-1 {
			return err
		}
		log.Printf("store: write of %d batch(es) failed (attempt %d): %v", len(bs), attempt+1, err)
		select {
		case <-time.After(backoff):
		case <-p.ctx.Done():
			return err
		}
		backoff *= 4
	}
	return err
}

// isDataError reports errors that a retry cannot fix (classes 22 data
// exception, 23 integrity constraint violation).
func isDataError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && len(pgErr.Code) == 5 &&
		(pgErr.Code[:2] == "22" || pgErr.Code[:2] == "23")
}

func (p *Postgres) writeOnce(bs []Batch) error {
	ctx, cancel := context.WithTimeout(p.ctx, writeTimeout)
	defer cancel()

	qb := &pgx.Batch{}
	for i := range bs {
		queueBatch(qb, &bs[i])
	}
	if qb.Len() == 0 {
		return nil
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	if err := tx.SendBatch(ctx, qb).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const (
	sqlSession = `INSERT INTO sessions (session_id) VALUES ($1) ON CONFLICT DO NOTHING`
	sqlRuleset = `INSERT INTO rulesets (session_id, seq, version, raw_json, compiled_json, compile_ok, live)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (session_id, seq) DO NOTHING`
	sqlEvent = `INSERT INTO events (session_id, seq, proc_order, type, ts, payload_hash, payload, payload_raw)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (session_id, seq) DO NOTHING`
	sqlGiveUp = `INSERT INTO give_ups (session_id, seq, proc_order)
		VALUES ($1, $2, $3) ON CONFLICT (session_id, seq) DO NOTHING`
	sqlResponse = `INSERT INTO responses (session_id, seq, status, body)
		VALUES ($1, $2, $3, $4) ON CONFLICT (session_id, seq) DO NOTHING`
	sqlLedger = `INSERT INTO ledger_entries (session_id, account_id, seq, ordinal, ts, kind, amount, balance_after)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (session_id, seq, ordinal) DO NOTHING`
	sqlStateVersion = `INSERT INTO account_state_versions (session_id, account_id, seq, ordinal, balance, frozen)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (session_id, seq, ordinal) DO NOTHING`
	sqlAccount = `INSERT INTO accounts AS a (session_id, account_id, balance, frozen, last_seq, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (session_id, account_id) DO UPDATE
		SET balance = EXCLUDED.balance, frozen = EXCLUDED.frozen,
		    last_seq = EXCLUDED.last_seq, updated_at = now()
		WHERE a.last_seq <= EXCLUDED.last_seq`
)

func queueBatch(qb *pgx.Batch, b *Batch) {
	sids := map[string]struct{}{}
	addSID := func(s string) {
		if _, ok := sids[s]; !ok && s != "" {
			sids[s] = struct{}{}
			qb.Queue(sqlSession, s)
		}
	}
	addSID(b.SessionID)
	for _, r := range b.Rulesets {
		addSID(r.SessionID)
		qb.Queue(sqlRuleset, r.SessionID, r.Seq, r.Version, jsonb(r.Raw), jsonb(r.Compiled), r.CompileOK, r.Live)
	}
	for _, e := range b.Events {
		addSID(e.SessionID)
		var raw []byte
		if e.Payload != nil {
			raw = []byte(e.Payload)
		}
		qb.Queue(sqlEvent, e.SessionID, e.Seq, e.ProcOrder, e.Type, ts(e.TS), e.PayloadHash, jsonb(e.Payload), raw)
	}
	for _, g := range b.GiveUps {
		addSID(g.SessionID)
		qb.Queue(sqlGiveUp, g.SessionID, g.Seq, g.ProcOrder)
	}
	for _, r := range b.Responses {
		addSID(r.SessionID)
		qb.Queue(sqlResponse, r.SessionID, r.Seq, r.Status, jsonb(r.Body))
	}
	ord := map[ordKey]int{}
	for _, l := range b.Ledger {
		k := ordKey{l.SessionID, l.Seq}
		n := ord[k]
		ord[k] = n + 1
		qb.Queue(sqlLedger, l.SessionID, l.AccountID, l.Seq, n, ts(l.TS), l.Kind, l.Amount, l.BalanceAfter)
	}
	clear(ord)
	for _, s := range b.AccountStates {
		k := ordKey{s.SessionID, s.Seq}
		n := ord[k]
		ord[k] = n + 1
		qb.Queue(sqlStateVersion, s.SessionID, s.AccountID, s.Seq, n, s.Balance, s.Frozen)
		qb.Queue(sqlAccount, s.SessionID, s.AccountID, s.Balance, s.Frozen, s.Seq)
	}
}

type ordKey struct {
	sid string
	seq int64
}

// jsonb returns a value for a jsonb parameter: NULL when empty or invalid.
func jsonb(b json.RawMessage) any {
	if len(b) == 0 || !json.Valid(b) {
		return nil
	}
	return string(b)
}

// ts returns NULL for the zero time.
func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// LoadAll returns every session's processing log: events and give-ups merged
// in proc_order. Payloads are the exact bytes originally submitted.
func (p *Postgres) LoadAll(ctx context.Context) ([]SessionLog, error) {
	// The pool's 5 s statement_timeout protects the hot path; a full restore
	// after many hours of traffic may need longer, so lift it for this read.
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: load begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		return nil, fmt.Errorf("store: load timeout: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT session_id, proc_order, seq, false AS given_up, payload_raw FROM events
		UNION ALL
		SELECT session_id, proc_order, seq, true, NULL FROM give_ups
		ORDER BY session_id, proc_order, seq`)
	if err != nil {
		return nil, fmt.Errorf("store: load: %w", err)
	}
	defer rows.Close()

	var (
		out []SessionLog
		cur *SessionLog
	)
	for rows.Next() {
		var (
			sid       string
			procOrder int64
			st        Step
			raw       []byte
		)
		if err := rows.Scan(&sid, &procOrder, &st.Seq, &st.GivenUp, &raw); err != nil {
			return nil, fmt.Errorf("store: load scan: %w", err)
		}
		if !st.GivenUp && raw != nil {
			st.Payload = json.RawMessage(raw)
		}
		if cur == nil || cur.SessionID != sid {
			out = append(out, SessionLog{SessionID: sid})
			cur = &out[len(out)-1]
		}
		cur.Steps = append(cur.Steps, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: load: %w", err)
	}
	return out, nil
}

// SaveLLM records a rule compiled by the AI fallback (first answer wins).
func (p *Postgres) SaveLLM(text string, compiled json.RawMessage, model string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := p.pool.Exec(ctx,
		`INSERT INTO llm_cache (rule_text, compiled, model) VALUES ($1, $2, $3) ON CONFLICT (rule_text) DO NOTHING`,
		text, string(compiled), model); err != nil {
		log.Printf("store: save llm cache: %v", err)
	}
}

// LoadLLM returns every rule compiled by the AI fallback, keyed by text.
func (p *Postgres) LoadLLM(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := p.pool.Query(ctx, `SELECT rule_text, compiled FROM llm_cache`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var t string
		var c []byte
		if err := rows.Scan(&t, &c); err != nil {
			return nil, err
		}
		out[t] = c
	}
	return out, rows.Err()
}
