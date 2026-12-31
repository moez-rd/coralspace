package api

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/project"
)

type Member struct {
	ID      uuid.UUID   `json:"id" doc:"The user's id."`
	Email   string      `json:"email"`
	Name    string      `json:"name"`
	Role    access.Role `json:"role" enum:"owner,member"`
	AddedAt time.Time   `json:"addedAt"`
}

type NewMember struct {
	Email string      `json:"email" doc:"Of a user who has signed in once."`
	Role  access.Role `json:"role" enum:"owner,member"`
}

type MemberChange struct {
	Role access.Role `json:"role" enum:"owner,member"`
}

type ofMember struct {
	Project string    `path:"project" doc:"The project's name."`
	User    uuid.UUID `path:"user" format:"uuid" doc:"The user's id."`
}

type toMember[T any] struct {
	Project string    `path:"project" doc:"The project's name."`
	User    uuid.UUID `path:"user" format:"uuid" doc:"The user's id."`
	Body    T
}

func memberRoutes(api huma.API, projects *project.Projects) {
	tags := []string{"Members"}

	register(api, huma.Operation{
		OperationID: "list-members",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/members",
		Summary:     "List a project's members",
		Description: "For its members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Member], error) {
		members, err := projects.Members(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Member, len(members))
		for i, one := range members {
			answer[i] = projectMember(one)
		}
		return &body[[]Member]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "add-member",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/members",
		DefaultStatus: http.StatusCreated,
		Summary:       "Add a member to a project",
		Description:   "For its owners.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewMember]) (*body[Member], error) {
		added, err := projects.AddMember(ctx, userOf(ctx), input.Project, input.Body.Email, input.Body.Role)
		if errors.Is(err, access.ErrUnknownEmail) {
			return nil, atField{err, "email"}
		}
		if err != nil {
			return nil, err
		}
		return &body[Member]{projectMember(added)}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-member",
		Method:      http.MethodPatch,
		Path:        "/projects/{project}/members/{user}",
		Summary:     "Change a member's role",
		Description: "For the project's owners. A project keeps at least one owner.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toMember[MemberChange]) (*body[Member], error) {
		changed, err := projects.ChangeRole(ctx, userOf(ctx), input.Project, input.User, input.Body.Role)
		if err != nil {
			return nil, err
		}
		return &body[Member]{projectMember(changed)}, nil
	})

	register(api, huma.Operation{
		OperationID: "remove-member",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/members/{user}",
		Summary:     "Remove a member from a project",
		Description: "For the project's owners. Takes the member's grants. A project keeps at least one owner.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofMember) (*struct{}, error) {
		return nil, projects.RemoveMember(ctx, userOf(ctx), input.Project, input.User)
	})
}

func projectMember(m access.ProjectMember) Member {
	return Member{m.ID, m.Email, m.Name, m.Role, m.AddedAt}
}
