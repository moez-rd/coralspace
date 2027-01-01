package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/storage"
)

const longestPoll = 30 * time.Second

// For the platform's own containers in the network data. It asks for no token, so it tells nothing that opens anything.
// Once the context ends, no request waits any more.
func Data(ctx context.Context, database *db.DB, tokens *access.Tokens, storages *storage.Storages) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", publicKeys(tokens))
	mux.HandleFunc("GET /storages", func(w http.ResponseWriter, r *http.Request) {
		known, err := strconv.ParseInt(r.URL.Query().Get("known"), 10, 64)
		if err != nil {
			// No list has this version.
			known = -1
		}
		waiting, cancel := context.WithTimeout(r.Context(), longestPoll)
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		list, err := storages.Hosts(waiting, database.Queries, known)
		if err != nil {
			slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			http.Error(w, failedRequest, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	return mux
}
