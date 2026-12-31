package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/url"

	"github.com/moez-rd/coralspace/internal/access"
)

const maxTokenRequest = 64 << 10

func tokenRoutes(mux *http.ServeMux, tokens *access.Tokens) {
	mux.HandleFunc("POST /oauth/token", issueToken(tokens))
	mux.HandleFunc("GET /.well-known/jwks.json", publicKeys(tokens))
}

type tokenAnswer struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type tokenRefusal struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

// The client credentials grant of OAuth 2.0, RFC 6749. A scope is accepted and ignored: clients of Iceberg send one,
// and grants say what an account reaches.
func issueToken(tokens *access.Tokens) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		clientID, secret, refusal := readCredentials(w, r)
		if refusal != nil {
			writeJSON(w, http.StatusBadRequest, refusal)
			return
		}
		token, err := tokens.IssueToServiceAccount(r.Context(), clientID, secret)
		if errors.Is(err, access.ErrBadCredentials) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Coralspace"`)
			writeJSON(w, http.StatusUnauthorized, tokenRefusal{"invalid_client", err.Error()})
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			writeJSON(w, http.StatusInternalServerError, tokenRefusal{"server_error", failedRequest})
			return
		}
		writeJSON(w, http.StatusOK, tokenAnswer{token, "Bearer", int(access.ServiceAccountTokenLifetime.Seconds())})
	}
}

func readCredentials(w http.ResponseWriter, r *http.Request) (clientID, secret string, refusal *tokenRefusal) {
	invalid := func(why string) (string, string, *tokenRefusal) {
		return "", "", &tokenRefusal{"invalid_request", why}
	}
	if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType != "application/x-www-form-urlencoded" {
		return invalid("send the request as application/x-www-form-urlencoded")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxTokenRequest)
	if err := r.ParseForm(); err != nil {
		return invalid("the form cannot be read")
	}
	// Not r.Form, which also holds the URL's query: a secret in a URL ends up in logs.
	form := r.PostForm
	for name, values := range form {
		if len(values) > 1 {
			return invalid(name + " is given more than once")
		}
	}
	switch form.Get("grant_type") {
	case "client_credentials":
	case "":
		return invalid("grant_type is missing")
	default:
		return "", "", &tokenRefusal{"unsupported_grant_type", "the only grant_type is client_credentials"}
	}

	clientID, secret = form.Get("client_id"), form.Get("client_secret")
	if basicID, basicSecret, ok := r.BasicAuth(); ok {
		if secret != "" {
			return invalid("the client's secret is both in the form and in the Authorization header")
		}
		var idErr, secretErr error
		clientID, idErr = url.QueryUnescape(basicID)
		secret, secretErr = url.QueryUnescape(basicSecret)
		if idErr != nil || secretErr != nil {
			return invalid("the Authorization header cannot be read")
		}
	}
	if clientID == "" || secret == "" {
		return invalid("client_id or client_secret is missing")
	}
	return clientID, secret, nil
}

func publicKeys(tokens *access.Tokens) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		keys, err := tokens.PublicKeys(r.Context())
		if err != nil {
			slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			http.Error(w, failedRequest, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, keys)
	}
}

func writeJSON(w http.ResponseWriter, status int, answer any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}
