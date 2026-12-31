package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/moez-rd/coralspace/internal/access"
)

const sessionScheme = "session"

func platformAPI(mux *http.ServeMux, users *access.Access) huma.API {
	config := huma.DefaultConfig("Coralspace API", "0.0.0")
	config.Info.Description = "The platform API, which the console uses. It takes the session of a user who signed in."
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionScheme: {Type: "apiKey", In: "cookie", Name: sessionCookie},
	}
	config.Security = []map[string][]string{{sessionScheme: {}}}
	// The built-in page loads its scripts from a CDN.
	config.DocsPath = ""
	// Without these, every answer gets a $schema field with a link to its JSON Schema.
	config.SchemasPath = ""
	config.CreateHooks = nil

	api := humago.NewWithPrefix(mux, "/api", config)
	api.UseMiddleware(requireSession(api, users))

	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/me",
		Summary:     "Who is signed in",
		Tags:        []string{"Me"},
		Errors:      []int{http.StatusUnauthorized},
	}, getMe)
	return api
}

func OpenAPI() ([]byte, error) {
	document, err := json.Marshal(platformAPI(http.NewServeMux(), nil).OpenAPI())
	if err != nil {
		return nil, err
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, document, "", "  "); err != nil {
		return nil, err
	}
	indented.WriteByte('\n')
	return indented.Bytes(), nil
}

type userKey struct{}

func requireSession(api huma.API, users *access.Access) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		// Signed out, the browser must not show an answer from its cache.
		ctx.SetHeader("Cache-Control", "no-store")
		cookie, err := huma.ReadCookie(ctx, sessionCookie)
		if err != nil {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "not signed in")
			return
		}
		user, err := users.SessionUser(ctx.Context(), cookie.Value)
		if errors.Is(err, access.ErrNoSession) {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "the session has ended")
			return
		}
		if err != nil {
			slog.ErrorContext(ctx.Context(), "request failed", "path", ctx.URL().Path, "error", err)
			_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "the request failed; the log of serve says why")
			return
		}
		next(huma.WithValue(ctx, userKey{}, user))
	}
}

type Me struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

type getMeOutput struct {
	Body Me
}

func getMe(ctx context.Context, _ *struct{}) (*getMeOutput, error) {
	user := ctx.Value(userKey{}).(access.User)
	return &getMeOutput{Body: Me(user)}, nil
}
