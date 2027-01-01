package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/connection"
)

type Connection struct {
	Name      string          `json:"name"`
	Kind      connection.Kind `json:"kind" enum:"postgres,git"`
	Postgres  *Postgres       `json:"postgres,omitempty" doc:"Of the kind postgres."`
	Git       *Git            `json:"git,omitempty" doc:"Of the kind git."`
	HasSecret bool            `json:"hasSecret" doc:"Whether a password or token is saved. No answer holds it."`
	CreatedAt time.Time       `json:"createdAt"`
	ChangedAt time.Time       `json:"changedAt"`
}

type Postgres struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	SSLMode  string `json:"sslmode" enum:"disable,require,verify-ca,verify-full"`
	CA       string `json:"ca,omitempty" doc:"Certificates in PEM."`
}

type Git struct {
	URL      string `json:"url"`
	Username string `json:"username"`
}

type NewPostgres struct {
	Host     string `json:"host" minLength:"1" maxLength:"255"`
	Port     int    `json:"port,omitempty" minimum:"1" maximum:"65535" doc:"5432 if left out."`
	Database string `json:"database" minLength:"1" maxLength:"255"`
	User     string `json:"user" minLength:"1" maxLength:"255"`
	SSLMode  string `json:"sslmode,omitempty" enum:"disable,require,verify-ca,verify-full" doc:"As in libpq. require if left out."`
	CA       string `json:"ca,omitempty" doc:"Certificates in PEM. verify-ca needs them; without them, verify-full takes the CAs that the system trusts."`
}

type NewGit struct {
	URL      string `json:"url" maxLength:"2000" doc:"Starts with https://."`
	Username string `json:"username,omitempty" maxLength:"255" doc:"x-access-token if left out."`
}

type NewConnection struct {
	Name     string       `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique in the project."`
	Postgres *NewPostgres `json:"postgres,omitempty" doc:"Either this or git."`
	Git      *NewGit      `json:"git,omitempty"`
	Secret   string       `json:"secret,omitempty" doc:"The password for PostgreSQL. The token for Git, or none for a public repository."`
}

type ConnectionChange struct {
	Name     *string      `json:"name,omitempty" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique in the project."`
	Postgres *NewPostgres `json:"postgres,omitempty" doc:"Replaces every field."`
	Git      *NewGit      `json:"git,omitempty" doc:"Replaces every field."`
	Secret   *string      `json:"secret,omitempty" doc:"Left out, the saved one stays, unless the host, port, database, user or URL changes. Empty, it is removed."`
}

type UnsavedConnection struct {
	Connection string       `json:"connection,omitempty" doc:"The name of the connection to change. A new one if left out."`
	Postgres   *NewPostgres `json:"postgres,omitempty" doc:"Either this or git."`
	Git        *NewGit      `json:"git,omitempty"`
	Secret     *string      `json:"secret,omitempty" doc:"Left out, it is the one saved, under the same rule as for a change."`
}

type Ref struct {
	Name string             `json:"name"`
	Kind connection.RefKind `json:"kind" enum:"branch,tag"`
}

type ofConnection struct {
	Project    string `path:"project" doc:"The project's name."`
	Connection string `path:"connection" doc:"The connection's name."`
}

type toConnection[T any] struct {
	Project    string `path:"project" doc:"The project's name."`
	Connection string `path:"connection" doc:"The connection's name."`
	Body       T
}

func connectionRoutes(api huma.API, connections *connection.Connections) {
	tags := []string{"Connections"}

	register(api, huma.Operation{
		OperationID: "list-connections",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/connections",
		Summary:     "List a project's connections",
		Description: "For its members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Connection], error) {
		listed, err := connections.List(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Connection, len(listed))
		for i, one := range listed {
			answer[i] = projectConnection(one)
		}
		return &body[[]Connection]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "create-connection",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/connections",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a connection",
		Description:   "For the project's owners. Checks the connection first, and saves nothing if that fails.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewConnection]) (*body[Connection], error) {
		wanted := input.Body
		fields, err := oneKind(wanted.Postgres, wanted.Git)
		if err != nil {
			return nil, err
		}
		created, err := connections.Create(ctx, userOf(ctx), input.Project, wanted.Name, fields, wanted.Secret)
		if err != nil {
			return nil, err
		}
		return &body[Connection]{projectConnection(created)}, nil
	})

	register(api, huma.Operation{
		OperationID: "check-unsaved-connection",
		Method:      http.MethodPost,
		Path:        "/projects/{project}/connections/check",
		Summary:     "Check a connection before it is saved",
		Description: "For the project's owners. Answers 422 with the reason if the check fails.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *toProject[UnsavedConnection]) (*struct{}, error) {
		wanted := input.Body
		fields, err := oneKind(wanted.Postgres, wanted.Git)
		if err != nil {
			return nil, err
		}
		return nil, connections.CheckUnsaved(ctx, userOf(ctx), input.Project, wanted.Connection, fields, wanted.Secret)
	})

	register(api, huma.Operation{
		OperationID: "get-connection",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/connections/{connection}",
		Summary:     "Read a connection",
		Description: "For the project's members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofConnection) (*body[Connection], error) {
		found, err := connections.Get(ctx, userOf(ctx), input.Project, input.Connection)
		if err != nil {
			return nil, err
		}
		return &body[Connection]{projectConnection(found)}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-connection",
		Method:      http.MethodPatch,
		Path:        "/projects/{project}/connections/{connection}",
		Summary:     "Change a connection",
		Description: "For the project's owners. What is left out stays, and the kind always does. Unless only the name changes, " +
			"checks the connection first, and saves nothing if that fails.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toConnection[ConnectionChange]) (*body[Connection], error) {
		wanted := input.Body
		change := connection.Change{Name: wanted.Name, Secret: wanted.Secret}
		if wanted.Postgres != nil || wanted.Git != nil {
			var err error
			if change.Fields, err = oneKind(wanted.Postgres, wanted.Git); err != nil {
				return nil, err
			}
		}
		changed, err := connections.Change(ctx, userOf(ctx), input.Project, input.Connection, change)
		if err != nil {
			return nil, err
		}
		return &body[Connection]{projectConnection(changed)}, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-connection",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/connections/{connection}",
		Summary:     "Delete a connection",
		Description: "For the project's owners. The name can be used again. Refused while an ingestion or a transformation uses it.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofConnection) (*struct{}, error) {
		return nil, connections.Delete(ctx, userOf(ctx), input.Project, input.Connection)
	})

	register(api, huma.Operation{
		OperationID: "check-connection",
		Method:      http.MethodPost,
		Path:        "/projects/{project}/connections/{connection}/check",
		Summary:     "Check a connection",
		Description: "For the project's members. Signs in to PostgreSQL and runs SELECT 1, or lists the refs of the Git " +
			"repository. Answers 422 with the reason if that fails.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *ofConnection) (*struct{}, error) {
		return nil, connections.Check(ctx, userOf(ctx), input.Project, input.Connection)
	})

	register(api, huma.Operation{
		OperationID: "list-connection-refs",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/connections/{connection}/refs",
		Summary:     "List the branches and tags of a Git connection",
		Description: "For the project's members. Asks the Git server each time, and answers 422 with the reason if that fails.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *ofConnection) (*body[[]Ref], error) {
		refs, err := connections.Refs(ctx, userOf(ctx), input.Project, input.Connection)
		if err != nil {
			return nil, err
		}
		answer := make([]Ref, len(refs))
		for i, ref := range refs {
			answer[i] = Ref(ref)
		}
		return &body[[]Ref]{answer}, nil
	})
}

func oneKind(postgres *NewPostgres, git *NewGit) (connection.Fields, error) {
	switch {
	case postgres != nil && git == nil:
		return connection.Postgres(*postgres), nil
	case git != nil && postgres == nil:
		return connection.Git(*git), nil
	}
	return nil, errNotOneKind
}

var errNotOneKind = errors.New("a connection holds the fields of one kind: either postgres or git")

func projectConnection(c connection.Connection) Connection {
	answer := Connection{Name: c.Name, Kind: c.Fields.Kind(), HasSecret: c.HasSecret, CreatedAt: c.CreatedAt, ChangedAt: c.ChangedAt}
	switch fields := c.Fields.(type) {
	case connection.Postgres:
		answer.Postgres = new(Postgres(fields))
	case connection.Git:
		answer.Git = new(Git(fields))
	}
	return answer
}
