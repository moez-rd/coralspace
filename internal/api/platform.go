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
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/sql"
)

const sessionScheme = "session"

func init() {
	// An empty list is [] in every answer. By default the document says that it may also be null.
	huma.DefaultArrayNullable = false
}

func platformAPI(mux *http.ServeMux, users *access.Access, projects *project.Projects, catalogs *catalog.Catalogs,
	connections *connection.Connections, targets *run.Targets, runs *run.Runs, queries *sql.Queries,
) huma.API {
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

	register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/me",
		Summary:     "Who is signed in",
		Tags:        []string{"Me"},
		Errors:      []int{http.StatusUnauthorized},
	}, getMe(projects))
	platformRoutes(api, projects, runs)
	projectRoutes(api, projects)
	memberRoutes(api, projects)
	serviceAccountRoutes(api, projects)
	grantRoutes(api, projects)
	catalogRoutes(api, catalogs)
	tableRoutes(api, catalogs)
	connectionRoutes(api, connections)
	storageRoutes(api, projects)
	toolRoutes(api, targets)
	ingestionRoutes(api, targets, runs)
	transformationRoutes(api, targets, runs)
	runRoutes(api, runs, users)
	sqlRoutes(api, queries)
	return api
}

func OpenAPI() ([]byte, error) {
	document, err := json.Marshal(platformAPI(http.NewServeMux(), nil, nil, nil, nil, nil, nil, nil).OpenAPI())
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

type (
	userKey    struct{}
	sessionKey struct{}
)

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
			_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, failedRequest)
			return
		}
		next(huma.WithValue(huma.WithValue(ctx, userKey{}, user), sessionKey{}, cookie.Value))
	}
}

func userOf(ctx context.Context) access.User {
	return ctx.Value(userKey{}).(access.User)
}

func sessionOf(ctx context.Context) string {
	return ctx.Value(sessionKey{}).(string)
}

type Me struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	Name          string    `json:"name"`
	PlatformAdmin bool      `json:"platformAdmin" doc:"Whether the user creates and deletes projects and names their owners."`
	Projects      []Project `json:"projects" doc:"The projects the user is a member of."`
}

func getMe(projects *project.Projects) func(context.Context, *struct{}) (*body[Me], error) {
	return func(ctx context.Context, _ *struct{}) (*body[Me], error) {
		user := userOf(ctx)
		found, err := projects.OfUser(ctx, user)
		if err != nil {
			return nil, err
		}
		me := Me{user.ID, user.Email, user.Name, projects.IsPlatformAdmin(user), make([]Project, len(found))}
		for i, one := range found {
			me.Projects[i] = memberProject(one)
		}
		return &body[Me]{me}, nil
	}
}
