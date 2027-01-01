package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/tool"
)

type TargetSettings struct {
	Name       string         `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique among the project's ingestions and transformations."`
	Tool       string         `json:"tool" doc:"The name of a tool of this kind."`
	Connection string         `json:"connection" doc:"The name of a connection, of a kind that the tool reads."`
	Catalog    string         `json:"catalog" doc:"The name of a catalog of the project."`
	Namespace  string         `json:"namespace" doc:"The namespace to write to. It need not exist yet."`
	Parameters map[string]any `json:"parameters" doc:"Values for the tool's parameters. Those left out take their defaults."`
	RunAs      string         `json:"runAs" doc:"The name of the service account that runs act as, whoever starts them."`
	Memory     string         `json:"memory,omitempty" doc:"Such as 512 MiB or 2 GiB. Left out, it is the tool's."`
	TimeLimit  string         `json:"timeLimit,omitempty" doc:"Such as 45m or 1h30m. Left out, it is the tool's."`
}

type TargetState struct {
	CanWrite  bool        `json:"canWrite" doc:"Whether the service account has write on the namespace now. Without it, runs fail."`
	LastRun   *RunSummary `json:"lastRun,omitempty"`
	CreatedAt time.Time   `json:"createdAt"`
	ChangedAt time.Time   `json:"changedAt"`
}

type NewIngestion struct {
	TargetSettings
}

type Ingestion struct {
	TargetSettings
	TargetState
}

type NewTransformation struct {
	TargetSettings
	Ref  string `json:"ref" doc:"A branch or tag of the repository."`
	Path string `json:"path,omitempty" maxLength:"1000" doc:"The folder of the code in the repository. Left out, it is the root."`
}

type Transformation struct {
	TargetSettings
	Ref  string `json:"ref"`
	Path string `json:"path" doc:"Empty for the root of the repository."`
	TargetState
}

type ofTarget struct {
	Project string `path:"project" doc:"The project's name."`
	Name    string `path:"name"`
}

type toTarget[T any] struct {
	Project string `path:"project" doc:"The project's name."`
	Name    string `path:"name"`
	Body    T
}

func ingestionRoutes(api huma.API, targets *run.Targets, runs *run.Runs) {
	targetRoutes(api, targets, runs, tool.Ingestion, "Ingestions", "an ingestion",
		func(wanted NewIngestion) run.Settings { return settingsOf(wanted.TargetSettings) },
		func(saved run.Target) Ingestion { return Ingestion{targetSettings(saved), targetState(saved)} })
}

func transformationRoutes(api huma.API, targets *run.Targets, runs *run.Runs) {
	targetRoutes(api, targets, runs, tool.Transformation, "Transformations", "a transformation",
		func(wanted NewTransformation) run.Settings {
			settings := settingsOf(wanted.TargetSettings)
			settings.Ref, settings.Path = wanted.Ref, wanted.Path
			return settings
		},
		func(saved run.Target) Transformation {
			return Transformation{targetSettings(saved), saved.Ref, saved.Path, targetState(saved)}
		})
}

func targetRoutes[In, Out any](api huma.API, targets *run.Targets, runs *run.Runs, kind tool.Kind, tag, one string,
	settings func(In) run.Settings, answer func(run.Target) Out,
) {
	all := "/projects/{project}/" + string(kind) + "s"
	tags := []string{tag}

	register(api, huma.Operation{
		OperationID: "list-" + string(kind) + "s",
		Method:      http.MethodGet,
		Path:        all,
		Summary:     "List a project's " + string(kind) + "s",
		Description: "For its members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Out], error) {
		listed, err := targets.List(ctx, userOf(ctx), input.Project, kind)
		if err != nil {
			return nil, err
		}
		answers := make([]Out, len(listed))
		for i, saved := range listed {
			answers[i] = answer(saved)
		}
		return &body[[]Out]{answers}, nil
	})

	register(api, huma.Operation{
		OperationID:   "create-" + string(kind),
		Method:        http.MethodPost,
		Path:          all,
		DefaultStatus: http.StatusCreated,
		Summary:       "Create " + one,
		Description:   "For the project's owners.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[In]) (*body[Out], error) {
		created, err := targets.Create(ctx, userOf(ctx), input.Project, kind, settings(input.Body))
		if err != nil {
			return nil, err
		}
		return &body[Out]{answer(created)}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-" + string(kind),
		Method:      http.MethodGet,
		Path:        all + "/{name}",
		Summary:     "Read " + one,
		Description: "For the project's members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofTarget) (*body[Out], error) {
		found, err := targets.Get(ctx, userOf(ctx), input.Project, kind, input.Name)
		if err != nil {
			return nil, err
		}
		return &body[Out]{answer(found)}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-" + string(kind),
		Method:      http.MethodPut,
		Path:        all + "/{name}",
		Summary:     "Change " + one,
		Description: "For the project's owners. Replaces every setting, and counts from the next run.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toTarget[In]) (*body[Out], error) {
		changed, err := targets.Change(ctx, userOf(ctx), input.Project, kind, input.Name, settings(input.Body))
		if err != nil {
			return nil, err
		}
		return &body[Out]{answer(changed)}, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-" + string(kind),
		Method:      http.MethodDelete,
		Path:        all + "/{name}",
		Summary:     "Delete " + one,
		Description: "For the project's owners, while none of its runs is queued or running. Its runs go with it. The tables that it wrote stay, and the name can be used again.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofTarget) (*struct{}, error) {
		return nil, targets.Delete(ctx, userOf(ctx), input.Project, kind, input.Name)
	})

	register(api, huma.Operation{
		OperationID:   "run-" + string(kind),
		Method:        http.MethodPost,
		Path:          all + "/{name}/runs",
		DefaultStatus: http.StatusCreated,
		Summary:       "Run " + one + " now",
		Description:   "For the project's members. The run acts as the service account of runAs, whoever starts it.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofTarget) (*body[Run], error) {
		return runAnswer(runs.Start(ctx, userOf(ctx), input.Project, kind, input.Name))
	})

	register(api, huma.Operation{
		OperationID: "list-" + string(kind) + "-runs",
		Method:      http.MethodGet,
		Path:        all + "/{name}/runs",
		Summary:     "List the runs of " + one,
		Description: "For the project's members. The newest first.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *struct {
		Project string `path:"project" doc:"The project's name."`
		Name    string `path:"name"`
		RunPage
	}) (*body[[]RunSummary], error) {
		listed, err := runs.ListOf(ctx, userOf(ctx), input.Project, kind, input.Name, input.page())
		return summaries(listed), err
	})
}

func settingsOf(wanted TargetSettings) run.Settings {
	return run.Settings{
		Name: wanted.Name, Tool: wanted.Tool, Connection: wanted.Connection, Catalog: wanted.Catalog, Namespace: wanted.Namespace,
		Parameters: wanted.Parameters, RunAs: wanted.RunAs, Memory: wanted.Memory, TimeLimit: wanted.TimeLimit,
	}
}

func targetSettings(saved run.Target) TargetSettings {
	return TargetSettings{
		Name: saved.Name, Tool: saved.Tool, Connection: saved.Connection, Catalog: saved.Catalog, Namespace: saved.Namespace,
		Parameters: saved.Parameters, RunAs: saved.RunAs, Memory: saved.Memory, TimeLimit: saved.TimeLimit,
	}
}

func targetState(saved run.Target) TargetState {
	state := TargetState{CanWrite: saved.CanWrite, CreatedAt: saved.CreatedAt, ChangedAt: saved.ChangedAt}
	if saved.LastRun != nil {
		state.LastRun = new(summaryOf(*saved.LastRun))
	}
	return state
}
