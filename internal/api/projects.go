package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/run"
)

type Project struct {
	Name        string      `json:"name" doc:"Fixed. Clients use it."`
	DisplayName string      `json:"displayName" doc:"What the console shows."`
	Role        access.Role `json:"role" enum:"owner,member" doc:"The role of the user who asks."`
}

type PlatformProject struct {
	Name        string    `json:"name"`
	DisplayName string    `json:"displayName"`
	Owners      []Owner   `json:"owners"`
	MemoryQuota string    `json:"memoryQuota" doc:"What the project's running runs may take together."`
	CreatedAt   time.Time `json:"createdAt"`
}

type Owner struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type NewProject struct {
	Name        string `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique on the platform, and fixed."`
	DisplayName string `json:"displayName,omitempty" doc:"1 to 80 characters. Other projects may have the same. The name, if left out."`
	OwnerEmail  string `json:"ownerEmail" doc:"The first owner, a user who has signed in once."`
	MemoryQuota string `json:"memoryQuota" doc:"What the project's running runs may take together, such as 8 GiB. 0 for none: its runs are refused."`
}

type QuotaChange struct {
	MemoryQuota string `json:"memoryQuota" doc:"Such as 8 GiB, or 0."`
}

type PlatformMemory struct {
	Total string `json:"total" doc:"For the runs of all projects together. The operator sets it."`
	Given string `json:"given" doc:"All quotas together."`
	Left  string `json:"left" doc:"What can still be given."`
	Over  string `json:"over,omitempty" doc:"How much more is given than there is, since the operator lowered the total. Until it fits again, no quota can grow."`
}

type NewOwner struct {
	OwnerEmail string `json:"ownerEmail" doc:"A user who has signed in once. A member becomes an owner."`
}

type ProjectChange struct {
	DisplayName string `json:"displayName" doc:"1 to 80 characters. Other projects may have the same."`
}

type body[T any] struct {
	Body T
}

type ofProject struct {
	Project string `path:"project" doc:"The project's name."`
}

type toProject[T any] struct {
	Project string `path:"project" doc:"The project's name."`
	Body    T
}

func platformRoutes(api huma.API, projects *project.Projects, runs *run.Runs) {
	tags := []string{"Platform"}

	register(api, huma.Operation{
		OperationID: "list-platform-projects",
		Method:      http.MethodGet,
		Path:        "/platform/projects",
		Summary:     "List projects",
		Description: "For platform admins. Lists all projects on the platform, without what they hold.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*body[[]PlatformProject], error) {
		listed, err := projects.ListAll(ctx, userOf(ctx))
		if err != nil {
			return nil, err
		}
		answer := make([]PlatformProject, len(listed))
		for i, one := range listed {
			answer[i] = platformProject(one)
		}
		return &body[[]PlatformProject]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "create-project",
		Method:        http.MethodPost,
		Path:          "/platform/projects",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a project",
		Description:   "For platform admins.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, input *body[NewProject]) (*body[PlatformProject], error) {
		created, err := projects.Create(ctx, userOf(ctx), project.NewProject(input.Body))
		if err != nil {
			return nil, err
		}
		return &body[PlatformProject]{platformProject(created)}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-memory-quota",
		Method:      http.MethodPatch,
		Path:        "/platform/projects/{project}",
		Summary:     "Change a project's memory quota",
		Description: "For platform admins. It counts for the runs that start from now on, and stops none. A queued run that takes more than the new quota fails.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *toProject[QuotaChange]) (*body[PlatformProject], error) {
		changed, err := runs.SetQuota(ctx, userOf(ctx), input.Project, input.Body.MemoryQuota)
		if err != nil {
			return nil, err
		}
		return &body[PlatformProject]{platformProject(changed)}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-platform-memory",
		Method:      http.MethodGet,
		Path:        "/platform/memory",
		Summary:     "Read how much memory is left to give",
		Description: "For platform admins. Tells what the projects' quotas take, not what their runs do.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*body[PlatformMemory], error) {
		all, err := projects.Memory(ctx, userOf(ctx))
		if err != nil {
			return nil, err
		}
		answer := PlatformMemory{Total: all.Total.String(), Given: all.Given.String(), Left: max(all.Left(), 0).String()}
		if all.Left() < 0 {
			answer.Over = (-all.Left()).String()
		}
		return &body[PlatformMemory]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "add-project-owner",
		Method:        http.MethodPost,
		Path:          "/platform/projects/{project}/owners",
		DefaultStatus: http.StatusCreated,
		Summary:       "Add an owner to a project",
		Description:   "For platform admins.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewOwner]) (*body[Owner], error) {
		owner, err := projects.AddOwner(ctx, userOf(ctx), input.Project, input.Body.OwnerEmail)
		if err != nil {
			return nil, err
		}
		return &body[Owner]{Owner{owner.Email, owner.Name}}, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-project",
		Method:      http.MethodDelete,
		Path:        "/platform/projects/{project}",
		Summary:     "Delete a project",
		Description: "For platform admins. The project must hold no catalog. The name can be used again.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofProject) (*struct{}, error) {
		return nil, projects.Delete(ctx, userOf(ctx), input.Project)
	})
}

func projectRoutes(api huma.API, projects *project.Projects) {
	tags := []string{"Projects"}

	register(api, huma.Operation{
		OperationID: "get-project",
		Method:      http.MethodGet,
		Path:        "/projects/{project}",
		Summary:     "Read a project",
		Description: "For its members. To anyone else, the project does not exist.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[Project], error) {
		found, err := projects.Get(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		return &body[Project]{memberProject(found)}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-project",
		Method:      http.MethodPatch,
		Path:        "/projects/{project}",
		Summary:     "Change a project's display name",
		Description: "For its owners.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[ProjectChange]) (*body[Project], error) {
		changed, err := projects.SetDisplayName(ctx, userOf(ctx), input.Project, input.Body.DisplayName)
		if err != nil {
			return nil, err
		}
		return &body[Project]{memberProject(changed)}, nil
	})
}

func memberProject(p project.Project) Project {
	return Project{Name: p.Name, DisplayName: p.DisplayName, Role: p.Role}
}

func platformProject(p project.Listed) PlatformProject {
	owners := make([]Owner, len(p.Owners))
	for i, owner := range p.Owners {
		owners[i] = Owner{owner.Email, owner.Name}
	}
	return PlatformProject{p.Name, p.DisplayName, owners, p.MemoryQuota.String(), p.CreatedAt}
}
