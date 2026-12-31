package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/moez-rd/coralspace/internal/db"
)

const healthTimeout = 2 * time.Second

func Public(database *db.DB, console fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health(database))
	mux.HandleFunc("/", serveConsole(console))
	// Programs call these paths. The console's page, with status 200, would hide that a path is wrong.
	for _, path := range []string{"/api/", "/auth/", "/iceberg/", "/oauth/", "/.well-known/"} {
		mux.HandleFunc(path, http.NotFound)
	}
	return mux
}

func health(database *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
		defer cancel()
		if err := database.Ping(ctx); err != nil {
			slog.WarnContext(ctx, "health check failed", "error", err)
			http.Error(w, "the database does not answer", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	}
}
