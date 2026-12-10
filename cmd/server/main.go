// Command server runs the Night Watch service.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/assajeeb/nightwatch/internal/api"
	"github.com/assajeeb/nightwatch/internal/llm"
	"github.com/assajeeb/nightwatch/internal/rules"
	"github.com/assajeeb/nightwatch/internal/session"
	"github.com/assajeeb/nightwatch/internal/store"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var sink store.Sink = store.NopSink{}
	var pg *store.Postgres
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		octx, cancel := context.WithTimeout(ctx, 30*time.Second)
		p, err := store.Open(octx, dsn)
		cancel()
		if err != nil {
			log.Printf("postgres unavailable, running in-memory only: %v", err)
		} else {
			pg, sink = p, p
		}
	}
	m := session.NewManager(sink)
	fb := setupFallback(ctx, pg)
	if fb != nil {
		fb.SetOffline(true) // restore reproduces past answers from the cache only
	}
	if pg != nil {
		lctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		logs, err := pg.LoadAll(lctx)
		cancel()
		if err != nil {
			log.Printf("restore failed (continuing empty): %v", err)
		} else {
			m.Restore(logs)
		}
	}
	if fb != nil {
		fb.SetOffline(false)
	}

	// Nights are short; forget a night after SESSION_IDLE (default 6h) without requests.
	idle := 6 * time.Hour
	if v, err := time.ParseDuration(os.Getenv("SESSION_IDLE")); err == nil && v > 0 {
		idle = v
	}
	go m.RunJanitor(idle, 10*time.Minute, ctx.Done())

	srv := &http.Server{
		Addr:              listenAddr(port),
		Handler:           api.NewHandler(m),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		log.Printf("night watch listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	if pg != nil {
		pg.Close(sctx)
	}
}

// listenAddr: LISTEN_ADDR (e.g. 127.0.0.1:9470 behind a reverse proxy) wins;
// otherwise all interfaces on PORT (containers / PaaS).
func listenAddr(port string) string {
	if a := os.Getenv("LISTEN_ADDR"); a != "" {
		return a
	}
	return ":" + port
}

// setupFallback enables the AI fallback compiler when OPENROUTER_API_KEY is
// set. It is asked only for rule texts the deterministic compiler rejects.
func setupFallback(ctx context.Context, pg *store.Postgres) *llm.Client {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		log.Printf("AI fallback compiler: off")
		return nil
	}
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "deepseek/deepseek-v4.1-flash"
	}
	url := os.Getenv("LLM_URL")
	if url == "" {
		url = "https://openrouter.ai/api/v1/chat/completions"
	}
	timeout := 4 * time.Second
	if v, err := time.ParseDuration(os.Getenv("LLM_TIMEOUT")); err == nil && v > 0 && v <= 6*time.Second {
		timeout = v
	}
	c := llm.New(key, model, url, timeout)
	if pg != nil {
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		cached, err := pg.LoadLLM(lctx)
		cancel()
		if err != nil {
			log.Printf("AI fallback: load cache: %v", err)
		}
		c.Load(cached)
		c.Persist = pg.SaveLLM
		log.Printf("AI fallback compiler: on (%s, timeout %v, %d cached)", model, timeout, len(cached))
	} else {
		log.Printf("AI fallback compiler: on (%s, timeout %v, no persistence)", model, timeout)
	}
	rules.Fallback = c.Compile
	return c
}
