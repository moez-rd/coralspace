package api

import (
	"log/slog"
	"net/http"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/storage"
)

type storageList struct {
	Version int64    `json:"version"`
	Hosts   []string `json:"hosts"`
}

// For the platform's own containers in the network data. It asks for no token, so it tells nothing that opens anything.
func Data(database *db.DB, tokens *access.Tokens, storages *storage.Storages) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", publicKeys(tokens))
	mux.HandleFunc("GET /storages", func(w http.ResponseWriter, r *http.Request) {
		version, hosts, err := storages.Hosts(r.Context(), database.Queries)
		if err != nil {
			slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			http.Error(w, failedRequest, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, storageList{version, hosts})
	})
	return mux
}
