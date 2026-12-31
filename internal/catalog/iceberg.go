package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

// An error as Iceberg's REST API writes it. Clients choose their exception by the type and the status.
type icebergError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    int    `json:"code"`
}

func (e *icebergError) Error() string { return e.Message }

var (
	errNoToken = &icebergError{"send a token of a service account, from /oauth/token, as a bearer token",
		"NotAuthorizedException", http.StatusUnauthorized}
	errBadToken = &icebergError{access.ErrBadToken.Error(), "NotAuthorizedException", http.StatusUnauthorized}
	// Also for one that the caller may not read, who must not learn that it exists.
	errNoWarehouse = &icebergError{"there is no such warehouse", "NoSuchWarehouseException", http.StatusNotFound}
	errNameNone    = badRequest("name the warehouse: ?warehouse=<project>/<catalog>")
	errNotServed   = &icebergError{"the catalog does not serve this", "UnsupportedOperationException", http.StatusNotAcceptable}
	errFailed      = &icebergError{"the request failed; the log of serve says why", "InternalServerError", http.StatusInternalServerError}
)

type icebergEndpoint struct {
	// As in Iceberg's OpenAPI document. Clients get it, and it is also the pattern of the route.
	name string
	// A nil answer goes out as 204, without a body.
	answer func(context.Context, access.Bearer, *http.Request) (any, error)
}

func (c *Catalogs) icebergEndpoints() []icebergEndpoint {
	return []icebergEndpoint{
		{"GET /v1/config", c.config},
		{"GET /v1/{prefix}/namespaces", c.listNamespaces},
		{"POST /v1/{prefix}/namespaces", c.createNamespace},
		{"GET /v1/{prefix}/namespaces/{namespace}", c.loadNamespace},
		{"HEAD /v1/{prefix}/namespaces/{namespace}", c.namespaceExists},
		{"DELETE /v1/{prefix}/namespaces/{namespace}", c.dropNamespace},
		{"POST /v1/{prefix}/namespaces/{namespace}/properties", c.changeNamespaceProperties},
		{"GET /v1/{prefix}/namespaces/{namespace}/tables", c.listTables},
		{"POST /v1/{prefix}/namespaces/{namespace}/tables", c.createTable},
		{"POST /v1/{prefix}/namespaces/{namespace}/register", c.registerTable},
		{"GET /v1/{prefix}/namespaces/{namespace}/tables/{table}", c.loadTable},
		{"HEAD /v1/{prefix}/namespaces/{namespace}/tables/{table}", c.tableExists},
		{"POST /v1/{prefix}/namespaces/{namespace}/tables/{table}", c.commitTable},
		{"DELETE /v1/{prefix}/namespaces/{namespace}/tables/{table}", c.dropTable},
		{"GET /v1/{prefix}/namespaces/{namespace}/tables/{table}/credentials", c.loadCredentials},
		{"POST /v1/{prefix}/tables/rename", c.renameTable},
		{"POST /v1/{prefix}/transactions/commit", c.commitTransaction},
	}
}

func (c *Catalogs) IcebergREST(tokens *access.Tokens) http.Handler {
	mux := http.NewServeMux()
	for _, endpoint := range c.icebergEndpoints() {
		mux.HandleFunc(endpoint.name, func(w http.ResponseWriter, r *http.Request) {
			bearer, err := readBearer(r, tokens)
			if err != nil {
				refuse(w, r, err)
				return
			}
			answer, err := endpoint.answer(r.Context(), bearer, r)
			if err != nil {
				refuse(w, r, err)
				return
			}
			if answer == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeJSON(w, http.StatusOK, answer)
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { refuse(w, r, errNotServed) })
	return mux
}

func readBearer(r *http.Request, tokens *access.Tokens) (access.Bearer, error) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		return access.Bearer{}, errNoToken
	}
	bearer, err := tokens.Check(r.Context(), token)
	if errors.Is(err, access.ErrBadToken) {
		return access.Bearer{}, errBadToken
	}
	return bearer, err
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	reason, ok := errors.AsType[*icebergError](err)
	if !ok {
		reason = errFailed
	}
	if reason.Code >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
	}
	if reason.Code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, reason.Code, map[string]*icebergError{"error": reason})
}

func writeJSON(w http.ResponseWriter, status int, answer any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

type clientConfig struct {
	Defaults  map[string]string `json:"defaults"`
	Overrides map[string]string `json:"overrides"`
	Endpoints []string          `json:"endpoints"`
}

func (c *Catalogs) config(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	warehouse := r.URL.Query().Get("warehouse")
	if warehouse == "" {
		return nil, errNameNone
	}
	projectName, name, _ := strings.Cut(warehouse, "/")
	reach, err := access.ReachOf(ctx, c.database.Queries, bearer.Project, bearer.Principal, access.Member)
	if err != nil {
		return nil, err
	}
	if reach.Check(access.Read, access.Object{Catalog: name}) != access.Allowed {
		return nil, errNoWarehouse
	}
	id, err := c.database.GetCatalogID(ctx, sqlc.GetCatalogIDParams{ProjectID: bearer.Project, ProjectName: projectName, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return nil, errNoWarehouse
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog %q: %w", warehouse, err)
	}

	config := clientConfig{
		// The catalog deletes the files of a dropped table itself, so no client must.
		Defaults: map[string]string{"rest-catalog-purge": "true"},
		Overrides: map[string]string{
			"prefix": id.String(),
			// Clients then renew a token as they got it, with the account's credentials.
			"token-exchange-enabled": "false",
		},
	}
	for _, endpoint := range c.icebergEndpoints() {
		config.Endpoints = append(config.Endpoints, endpoint.name)
	}
	return config, nil
}
