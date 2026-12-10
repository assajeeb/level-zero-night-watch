package main

import (
	"net/http"

	"github.com/assajeeb/nightwatch/internal/api"
	"github.com/assajeeb/nightwatch/internal/session"
	"github.com/assajeeb/nightwatch/internal/store"
)

func init() {
	inprocHandler = func() http.Handler {
		return api.NewHandler(session.NewManager(store.NopSink{}))
	}
}
