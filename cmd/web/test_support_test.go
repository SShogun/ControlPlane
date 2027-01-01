package main

import (
	"context"
	"io"
	"log/slog"
	"testing/fstest"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/alexedwards/scs/v2"
)

// stubStore is for tests that need no database. Any method it does not have panics.
type stubStore struct{ data.UserStore }

func (stubStore) InsertAuditLog(context.Context, data.InsertAuditLogParams) error { return nil }

func newTestApplication() *Application {
	return &Application{
		config:         Config{CSRFSecret: []byte("test-csrf-secret-exactly-32bytes")},
		store:          stubStore{},
		sessionManager: scs.New(),
		assets:         fstest.MapFS{"index.html": {Data: []byte("app")}},
		metrics:        newMetrics(nil),
		pingDB:         func(context.Context) error { return nil },
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}
