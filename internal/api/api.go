// Package api is the HTTP layer: GET /health and POST /decide.
package api

import (
	"io"
	"log"
	"net/http"
	"runtime/debug"

	"github.com/assajeeb/nightwatch/internal/session"
)

const maxBody = 1 << 20 // 1 MiB

// NewHandler returns the service's HTTP handler.
func NewHandler(m *session.Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /decide", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			write(w, session.Reply{Status: 400, Body: []byte(`{"error":"MALFORMED_JSON"}`)})
			return
		}
		write(w, m.Handle(body))
	})
	return recoverer(mux)
}

func write(w http.ResponseWriter, rep session.Reply) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rep.Status)
	_, _ = w.Write(rep.Body)
}

// recoverer turns a panic into a 500 instead of killing the connection.
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("panic: %v\n%s", v, debug.Stack())
				http.Error(w, `{"error":"INTERNAL"}`, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
