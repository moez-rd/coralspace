package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/sql"
)

const healthTimeout = 2 * time.Second

func Public(database *db.DB, users *access.Access, tokens *access.Tokens, projects *project.Projects, catalogs *catalog.Catalogs,
	connections *connection.Connections, targets *run.Targets, runs *run.Runs, queries *sql.Queries, publicURL *url.URL, console fs.FS,
) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health(database))
	platformAPI(mux, users, projects, catalogs, connections, targets, runs, queries)
	signInRoutes(mux, users, publicURL)
	tokenRoutes(mux, tokens)
	mux.Handle("/iceberg/", http.StripPrefix("/iceberg", catalogs.IcebergREST(tokens)))
	mux.HandleFunc("/", serveConsole(console))
	// Programs call these paths. The console's page, with status 200, would hide that a path is wrong.
	for _, path := range []string{"/api/", "/auth/", "/oauth/", "/.well-known/"} {
		mux.HandleFunc(path, http.NotFound)
	}
	return refuseOtherOrigins(publicURL, mux)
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
