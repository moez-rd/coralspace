package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/tool"
)

type RunTarget struct {
	Kind tool.Kind `json:"kind" enum:"ingestion,transformation"`
	Name string    `json:"name"`
}

type RunSummary struct {
	Number          int64      `json:"number" doc:"Counts the runs of the project, from 1. It is never used again."`
	Target          RunTarget  `json:"target"`
	State           run.State  `json:"state" enum:"queued,running,succeeded,failed,cancelled"`
	Reason          run.Reason `json:"reason,omitempty" enum:"tool_error,out_of_memory,time_limit,no_result,interrupted,lost,not_started,over_quota" doc:"Why it failed. Interrupted and lost: the platform stopped while it ran. Not started: the platform could not start the tool. Over quota: the project's memory quota was lowered below what it takes before it started."`
	CancelRequested bool       `json:"cancelRequested" doc:"Whether it was cancelled. A running one still has to stop."`
	StartedBy       string     `json:"startedBy" doc:"The name of the user who started it."`
	CreatedAt       time.Time  `json:"createdAt"`
	StartedAt       *time.Time `json:"startedAt,omitempty" doc:"When the tool started."`
	EndedAt         *time.Time `json:"endedAt,omitempty"`
	WaitsFor        *RunWait   `json:"waitsFor,omitempty" doc:"Of a queued run. Left out if it can start now."`
}

type RunWait struct {
	For string `json:"for" enum:"memory,run" doc:"memory: what the project's quota leaves is too little for it, or for a run before it. run: another run of its ingestion or transformation."`
	Run int64  `json:"run,omitempty" doc:"The number of that run."`
}

type ProjectMemory struct {
	Quota string `json:"quota" doc:"What the project's running runs may take together. A platform admin sets it."`
	InUse string `json:"inUse" doc:"What those that run now may take, whatever they use of it."`
}

// The settings are those of the target when the run was made.
type Run struct {
	RunSummary
	Tool        string          `json:"tool"`
	ToolVersion string          `json:"toolVersion"`
	Connection  string          `json:"connection"`
	Ref         string          `json:"ref,omitempty" doc:"Of a transformation only, as the path."`
	Path        string          `json:"path,omitempty"`
	Catalog     string          `json:"catalog"`
	Namespace   string          `json:"namespace"`
	Parameters  map[string]any  `json:"parameters"`
	RunAs       string          `json:"runAs" doc:"The name of the service account that it acts as."`
	Memory      string          `json:"memory"`
	TimeLimit   string          `json:"timeLimit"`
	ImageID     *string         `json:"imageId,omitempty" doc:"Of the image that ran."`
	ExitCode    *int32          `json:"exitCode,omitempty"`
	Error       *string         `json:"error,omitempty" doc:"What the tool said last about why it failed."`
	Result      json.RawMessage `json:"result,omitempty" doc:"As the tool gave it."`
	ResultCut   bool            `json:"resultCut" doc:"Whether the tool gave a result of more than 64 KB, which is not kept."`
	EventsCut   bool            `json:"eventsCut" doc:"Whether there were more events than the 5 MB that are kept."`
	LogCut      bool            `json:"logCut" doc:"Whether the log was longer than the 5 MB that are kept."`
}

type RunEvent struct {
	At    time.Time `json:"at"`
	Event toolEvent `json:"event" doc:"As the tool wrote it. Its field event names it."`
}

// A map would lose the order of the fields, and the digits of large numbers.
type toolEvent json.RawMessage

func (e toolEvent) MarshalJSON() ([]byte, error) { return e, nil }

func (toolEvent) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: true}
}

type RunUpdate struct {
	Run    *Run       `json:"run,omitempty" doc:"Left out if it is as before."`
	Events []RunEvent `json:"events,omitempty" doc:"New ones, in order."`
	Log    string     `json:"log,omitempty" doc:"What follows the log so far."`
}

// Exported, as huma leaves out the parameters of an embedded type that is not.
type RunPage struct {
	After int64 `query:"after" minimum:"0" doc:"The number of the last run of the page before."`
	Limit int   `query:"limit" minimum:"1" maximum:"1000" default:"200"`
}

func (p RunPage) page() run.Page { return run.Page{After: p.After, Size: p.Limit} }

type ofRun struct {
	Project string `path:"project" doc:"The project's name."`
	Run     int64  `path:"run" doc:"The run's number."`
}

func runRoutes(api huma.API, runs *run.Runs, users *access.Access) {
	const all = "/projects/{project}/runs"
	tags := []string{"Runs"}

	register(api, huma.Operation{
		OperationID: "list-runs",
		Method:      http.MethodGet,
		Path:        all,
		Summary:     "List a project's runs",
		Description: "For its members. The newest first.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *struct {
		Project string `path:"project" doc:"The project's name."`
		RunPage
	}) (*body[[]RunSummary], error) {
		listed, err := runs.List(ctx, userOf(ctx), input.Project, input.page())
		return summaries(listed), err
	})

	register(api, huma.Operation{
		OperationID: "get-project-memory",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/memory",
		Summary:     "Read a project's memory quota and its use",
		Description: "For the project's members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[ProjectMemory], error) {
		found, err := runs.Memory(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		return &body[ProjectMemory]{ProjectMemory{found.Quota.String(), found.InUse.String()}}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-run",
		Method:      http.MethodGet,
		Path:        all + "/{run}",
		Summary:     "Read a run",
		Description: "For the project's members.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofRun) (*body[Run], error) {
		return runAnswer(runs.Get(ctx, userOf(ctx), input.Project, input.Run))
	})

	register(api, huma.Operation{
		OperationID: "cancel-run",
		Method:      http.MethodPost,
		Path:        all + "/{run}/cancel",
		Summary:     "Cancel a run",
		Description: "For the project's members. A queued run is cancelled at once. A running one is stopped first.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofRun) (*body[Run], error) {
		return runAnswer(runs.Cancel(ctx, userOf(ctx), input.Project, input.Run))
	})

	register(api, huma.Operation{
		OperationID:   "run-again",
		Method:        http.MethodPost,
		Path:          all + "/{run}/again",
		DefaultStatus: http.StatusCreated,
		Summary:       "Run again",
		Description:   "For the project's members. Starts a new run of the same ingestion or transformation, with the settings that it has now.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofRun) (*body[Run], error) {
		return runAnswer(runs.Again(ctx, userOf(ctx), input.Project, input.Run))
	})

	followRoute(api, runs, users, all+"/{run}/follow", tags)
}

func followRoute(api huma.API, runs *run.Runs, users *access.Access, path string, tags []string) {
	register(api, huma.Operation{
		OperationID: "follow-run",
		Method:      http.MethodGet,
		Path:        path,
		Summary:     "Follow a run",
		Description: "For the project's members. A stream of server-sent events, each with a RunUpdate: first the run with its events and log so far, then what is new. It ends once the run has ended.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
		Responses: map[string]*huma.Response{"200": {
			Description: "OK",
			Content: map[string]*huma.MediaType{"text/event-stream": {
				Schema: api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[RunUpdate](), true, ""),
			}},
		}},
	}, func(ctx context.Context, input *struct {
		Project     string `path:"project" doc:"The project's name."`
		Run         int64  `path:"run" doc:"The run's number."`
		LastEventID string `header:"Last-Event-ID" pattern:"^[0-9]{1,9}[.][0-9]{1,9}$" doc:"The id of the last update that arrived, to go on from there."`
	}) (*huma.StreamResponse, error) {
		user, session := userOf(ctx), sessionOf(ctx)
		// A refusal is an answer of its own. Once the stream is open, it is too late for one.
		if _, err := runs.Get(ctx, user, input.Project, input.Run); err != nil {
			return nil, err
		}
		var from run.Position
		if input.LastEventID != "" {
			if _, err := fmt.Sscanf(input.LastEventID, "%d.%d", &from.Event, &from.Log); err != nil {
				return nil, err
			}
		}
		return &huma.StreamResponse{Body: func(stream huma.Context) {
			stream.SetHeader("Content-Type", "text/event-stream")
			err := runs.Follow(ctx, user, input.Project, input.Run, from, func(update run.Update) error {
				// The stream may outlive the session that opened it.
				if _, err := users.SessionUser(ctx, session); err != nil {
					return err
				}
				return send(stream, update)
			})
			if err != nil && ctx.Err() == nil {
				slog.InfoContext(ctx, "a run is no longer followed", "project", input.Project, "number", input.Run, "error", err)
			}
		}}, nil
	})
}

func send(stream huma.Context, update run.Update) error {
	// A comment, which shows that the connection still stands.
	message := []byte(":\n\n")
	if update.Run != nil || len(update.Events) > 0 || update.Log != "" {
		text, err := json.Marshal(updateOf(update))
		if err != nil {
			return err
		}
		message = fmt.Appendf(nil, "id: %d.%d\ndata: %s\n\n", update.Position.Event, update.Position.Log, text)
	}
	writer := stream.BodyWriter()
	if _, err := writer.Write(message); err != nil {
		return err
	}
	return http.NewResponseController(writer.(http.ResponseWriter)).Flush()
}

func updateOf(update run.Update) RunUpdate {
	answer := RunUpdate{Log: update.Log, Events: make([]RunEvent, len(update.Events))}
	if update.Run != nil {
		answer.Run = new(runOf(*update.Run))
	}
	for i, one := range update.Events {
		answer.Events[i] = RunEvent{one.At, toolEvent(one.Event)}
	}
	return answer
}

func runAnswer(found run.Run, err error) (*body[Run], error) {
	if err != nil {
		return nil, err
	}
	return &body[Run]{runOf(found)}, nil
}

func runOf(found run.Run) Run {
	return Run{
		RunSummary: summaryOf(found.Summary), Tool: found.Settings.Tool, ToolVersion: found.ToolVersion,
		Connection: found.Settings.Connection, Ref: found.Settings.Ref, Path: found.Settings.Path,
		Catalog: found.Settings.Catalog, Namespace: found.Settings.Namespace, Parameters: found.Settings.Parameters,
		RunAs: found.Settings.RunAs, Memory: found.Settings.Memory, TimeLimit: found.Settings.TimeLimit,
		ImageID: found.ImageID, ExitCode: found.ExitCode, Error: found.Error, Result: found.Result,
		ResultCut: found.ResultCut, EventsCut: found.EventsCut, LogCut: found.LogCut,
	}
}

func summaryOf(found run.Summary) RunSummary {
	summary := RunSummary{
		Number: found.Number, Target: RunTarget{found.Kind, found.Target}, State: found.State, Reason: found.Reason,
		CancelRequested: found.CancelRequested, StartedBy: found.StartedBy, CreatedAt: found.CreatedAt,
		StartedAt: found.StartedAt, EndedAt: found.EndedAt,
	}
	if wait := found.WaitsFor; wait != nil {
		summary.WaitsFor = &RunWait{For: "memory"}
		if wait.Run != 0 {
			summary.WaitsFor = &RunWait{"run", wait.Run}
		}
	}
	return summary
}

func summaries(listed []run.Summary) *body[[]RunSummary] {
	answers := make([]RunSummary, len(listed))
	for i, one := range listed {
		answers[i] = summaryOf(one)
	}
	return &body[[]RunSummary]{answers}
}
