package api

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/project"
)

type Grant struct {
	ID         uuid.UUID        `json:"id"`
	Principal  GrantedPrincipal `json:"principal"`
	Object     string           `json:"object" doc:"The name of a catalog, namespace or table: lake, lake.raw or lake.raw.orders."`
	ObjectKind string           `json:"objectKind" enum:"catalog,namespace,table"`
	Level      access.Level     `json:"level" enum:"read,write"`
	Waiting    bool             `json:"waiting" doc:"Nothing has the object's name yet. The grant works once something does."`
	GivenBy    string           `json:"givenBy" doc:"The name of the owner who gave it, or changed its level."`
	GivenAt    time.Time        `json:"givenAt"`
}

type GrantedPrincipal struct {
	Kind  access.PrincipalKind `json:"kind" enum:"user,service_account"`
	ID    uuid.UUID            `json:"id"`
	Name  string               `json:"name"`
	Email string               `json:"email,omitempty" doc:"Of a user."`
}

type NewGrant struct {
	Principal NewGrantPrincipal `json:"principal" doc:"A member or a service account of the project. Owners need no grant."`
	Object    string            `json:"object" doc:"The name of a catalog, namespace or table: lake, lake.raw or lake.raw.orders. It need not exist yet."`
	Level     access.Level      `json:"level" enum:"read,write" doc:"write reads too."`
}

type NewGrantPrincipal struct {
	Kind access.PrincipalKind `json:"kind" enum:"user,service_account"`
	ID   uuid.UUID            `json:"id"`
}

type ofGrant struct {
	Project string    `path:"project" doc:"The project's name."`
	Grant   uuid.UUID `path:"grant" format:"uuid" doc:"The grant's id."`
}

func grantRoutes(api huma.API, projects *project.Projects) {
	tags := []string{"Grants"}

	register(api, huma.Operation{
		OperationID: "list-grants",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/grants",
		Summary:     "List a project's grants",
		Description: "For its members. Lists the grants on what the user may read. Owners reach everything without a grant.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Grant], error) {
		grants, err := projects.Grants(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Grant, len(grants))
		for i, one := range grants {
			answer[i] = projectGrant(one)
		}
		return &body[[]Grant]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID: "give-grant",
		Method:      http.MethodPost,
		Path:        "/projects/{project}/grants",
		Summary:     "Give a grant",
		Description: "For the project's owners. A principal has one grant on an object: given again, it changes its level. " +
			"A grant on a catalog or namespace covers all it holds, also what is made later.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *toProject[NewGrant]) (*body[Grant], error) {
		wanted := input.Body
		given, err := projects.GiveGrant(ctx, userOf(ctx), input.Project, access.Principal(wanted.Principal), wanted.Object, wanted.Level)
		if err != nil {
			return nil, err
		}
		return &body[Grant]{projectGrant(given)}, nil
	})

	register(api, huma.Operation{
		OperationID: "take-grant",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/grants/{grant}",
		Summary:     "Take a grant",
		Description: "For the project's owners. It counts at the principal's next request.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *ofGrant) (*struct{}, error) {
		return nil, projects.TakeGrant(ctx, userOf(ctx), input.Project, input.Grant)
	})
}

func projectGrant(g access.Grant) Grant {
	return Grant{
		ID:         g.ID,
		Principal:  GrantedPrincipal{g.Principal.Kind, g.Principal.ID, g.Name, g.Email},
		Object:     g.Object.String(),
		ObjectKind: g.Object.Kind(),
		Level:      g.Level,
		Waiting:    g.Waiting,
		GivenBy:    g.GivenBy,
		GivenAt:    g.GivenAt,
	}
}
