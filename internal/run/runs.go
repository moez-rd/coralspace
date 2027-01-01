package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/tool"
)

var (
	ErrNoRun = errors.New("there is no such run")
	ErrEnded = errors.New("the run has ended")
)

type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

func (s State) Ended() bool { return s != Queued && s != Running }

type Reason string

const (
	ToolError   Reason = "tool_error"
	OutOfMemory Reason = "out_of_memory"
	TimeLimit   Reason = "time_limit"
	NoResult    Reason = "no_result"
	// The platform stopped it.
	Interrupted Reason = "interrupted"
	// Its launcher fell silent.
	Lost Reason = "lost"
	// The platform could not start its tool.
	NotStarted Reason = "not_started"
	// The project's memory quota was lowered below what it takes while it was queued.
	OverQuota Reason = "over_quota"
)

type Runs struct {
	database    *db.DB
	projects    *project.Projects
	catalogs    *catalog.Catalogs
	connections *connection.Connections
	targets     *Targets
	tokens      *access.Tokens
	// Where runs reach the catalog.
	catalogURL string
	now        func() time.Time
	changed    *bell
	// Held by a claim: two at once could each see room for one.
	claiming sync.Mutex
	// Closed when serve stops.
	stopping chan struct{}
}

type Summary struct {
	// In its project, from 1.
	Number int64
	// Of its target.
	Kind            tool.Kind
	Target          string
	State           State
	Reason          Reason
	CancelRequested bool
	StartedBy       string
	CreatedAt       time.Time
	StartedAt       *time.Time
	EndedAt         *time.Time
	// Nil for one that is not queued, or that can start now.
	WaitsFor *Wait
}

type Run struct {
	Summary
	// As launchers know it.
	id int64
	// What its target had when the run was made. The name and the target are the same.
	Settings    Settings
	ToolVersion string
	ImageID     *string
	ExitCode    *int32
	// What the tool said last about why it failed.
	Error *string
	// As the tool gave it.
	Result    json.RawMessage
	ResultCut bool
	EventsCut bool
	LogCut    bool
}

// The URL is serve's, as runs reach it.
func New(database *db.DB, projects *project.Projects, catalogs *catalog.Catalogs, connections *connection.Connections,
	targets *Targets, tokens *access.Tokens, internalURL *url.URL, now func() time.Time,
) *Runs {
	return &Runs{
		database: database, projects: projects, catalogs: catalogs, connections: connections, targets: targets, tokens: tokens,
		catalogURL: internalURL.JoinPath("iceberg").String(), now: now, changed: newBell(), stopping: make(chan struct{}),
	}
}

func (r *Runs) Start(ctx context.Context, member access.User, projectName string, kind tool.Kind, name string) (Run, error) {
	return r.start(ctx, member, projectName, func(queries *sqlc.Queries, in project.Project) (sqlc.GetTargetRow, error) {
		return get(ctx, queries, in.ID, kind, name)
	})
}

// Starts another run of the same target, with the settings that the target has now.
func (r *Runs) Again(ctx context.Context, member access.User, projectName string, number int64) (Run, error) {
	return r.start(ctx, member, projectName, func(queries *sqlc.Queries, in project.Project) (sqlc.GetTargetRow, error) {
		row, err := queries.GetTargetOfRun(ctx, sqlc.GetTargetOfRunParams{ProjectID: in.ID, Number: number})
		return sqlc.GetTargetRow(row), orNoRun(err, in, number)
	})
}

func (r *Runs) start(ctx context.Context, member access.User, projectName string,
	find func(*sqlc.Queries, project.Project) (sqlc.GetTargetRow, error),
) (Run, error) {
	var made Run
	// The change keeps the target, and what it uses, from being deleted meanwhile.
	err := r.projects.ChangeAsMember(ctx, member, projectName, func(queries *sqlc.Queries, in project.Project) error {
		row, err := find(queries, in)
		if err != nil {
			return err
		}
		settings, err := settingsOf(row)
		if err != nil {
			return err
		}
		// The operator may have changed the tool since the target was saved.
		checked, err := r.targets.check(tool.Kind(row.Target.Kind), settings)
		if err == nil {
			err = checked.mustFit(in)
		}
		if refused, ok := errors.AsType[*RefusedError](err); ok {
			return &RefusedError{Reason: fmt.Sprintf("%s cannot run with its %s: %s", settings.Name, refused.Field, refused.Reason)}
		}
		if err != nil {
			return err
		}
		wanted, err := newRun(member, row, checked, r.now())
		if err != nil {
			return err
		}
		if wanted.Number, err = queries.NextRunNumber(ctx, in.ID); err == nil {
			err = queries.CreateRun(ctx, wanted)
		}
		if err != nil {
			return fmt.Errorf("start a run of %s %q: %w", row.Target.Kind, settings.Name, err)
		}
		made, err = read(ctx, queries, in, wanted.Number)
		return err
	})
	if err != nil {
		return Run{}, err
	}
	r.changed.ring()
	return made, nil
}

func newRun(by access.User, row sqlc.GetTargetRow, checked checked, now time.Time) (sqlc.CreateRunParams, error) {
	target := row.Target
	timeLimit := checked.tool.TimeLimit
	if own := checked.limits.TimeLimit; own != nil {
		timeLimit = *own
	}
	parameters, err := json.Marshal(checked.Parameters)
	if err != nil {
		return sqlc.CreateRunParams{}, err
	}
	return sqlc.CreateRunParams{
		ProjectID: target.ProjectID, TargetID: target.ID, StartedBy: by.ID, CreatedAt: now,
		Tool: checked.tool.Name, ToolVersion: checked.tool.Version, Image: checked.tool.Image,
		ConnectionID: &target.ConnectionID, ConnectionName: row.Connection, GitRef: target.GitRef, GitPath: target.GitPath,
		CatalogName: target.CatalogName, NamespaceName: target.NamespaceName, Parameters: parameters,
		RunAsID: &target.RunAsID, RunAsName: row.RunAs,
		MemoryMib: int32(checked.memory()), TimeLimitSeconds: int32(time.Duration(timeLimit).Seconds()),
	}, nil
}

// Part of a list whose newest runs are first.
type Page struct {
	// The number of the run that the page before ended with. 0 for the first page.
	After int64
	Size  int
}

func (r *Runs) List(ctx context.Context, member access.User, projectName string, page Page) ([]Summary, error) {
	in, err := r.projects.Get(ctx, member, projectName)
	if err != nil {
		return nil, err
	}
	return list(ctx, r.database.Queries, in, nil, page)
}

func (r *Runs) ListOf(ctx context.Context, member access.User, projectName string, kind tool.Kind, name string, page Page) ([]Summary, error) {
	in, err := r.projects.Get(ctx, member, projectName)
	if err != nil {
		return nil, err
	}
	target, err := get(ctx, r.database.Queries, in.ID, kind, name)
	if err != nil {
		return nil, err
	}
	return list(ctx, r.database.Queries, in, &target.Target.ID, page)
}

// Of every target, if that is nil.
func list(ctx context.Context, queries *sqlc.Queries, in project.Project, target *uuid.UUID, page Page) ([]Summary, error) {
	wanted := sqlc.ListRunsParams{ProjectID: in.ID, TargetID: target, Most: int32(page.Size)}
	if page.After != 0 {
		wanted.Before = &page.After
	}
	rows, err := queries.ListRuns(ctx, wanted)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	runs := make([]Summary, len(rows))
	for i, row := range rows {
		runs[i] = Summary{
			Number: row.Number, Kind: tool.Kind(row.Kind), Target: row.Target, State: State(row.State), Reason: reasonOf(row.Reason),
			CancelRequested: row.CancelRequested, StartedBy: row.StartedBy, CreatedAt: row.CreatedAt, StartedAt: row.StartedAt,
			EndedAt: row.EndedAt,
		}
	}
	return runs, findWaits(ctx, queries, in, runs)
}

func (r *Runs) Get(ctx context.Context, member access.User, projectName string, number int64) (Run, error) {
	in, err := r.projects.Get(ctx, member, projectName)
	if err != nil {
		return Run{}, err
	}
	return read(ctx, r.database.Queries, in, number)
}

// A queued run is cancelled at once, a running one when its launcher has stopped it.
func (r *Runs) Cancel(ctx context.Context, member access.User, projectName string, number int64) (Run, error) {
	in, err := r.projects.Get(ctx, member, projectName)
	if err != nil {
		return Run{}, err
	}
	run, err := read(ctx, r.database.Queries, in, number)
	if err != nil {
		return Run{}, err
	}
	cancelled, err := r.database.CancelRun(ctx, sqlc.CancelRunParams{ID: run.id, Now: r.now()})
	if err != nil {
		return Run{}, fmt.Errorf("cancel run %d of project %s: %w", number, in.Name, err)
	}
	if cancelled == 0 {
		return Run{}, ErrEnded
	}
	r.changed.ring()
	return read(ctx, r.database.Queries, in, number)
}

func read(ctx context.Context, queries *sqlc.Queries, in project.Project, number int64) (Run, error) {
	row, err := queries.GetRun(ctx, sqlc.GetRunParams{ProjectID: in.ID, Number: number})
	if err != nil {
		return Run{}, orNoRun(err, in, number)
	}
	saved := row.Run
	run := Run{
		Summary: Summary{
			Number: saved.Number, Kind: tool.Kind(row.Kind), Target: row.Target, State: State(saved.State), Reason: reasonOf(saved.Reason),
			CancelRequested: saved.CancelRequested, StartedBy: row.StartedBy, CreatedAt: saved.CreatedAt,
			StartedAt: saved.StartedAt, EndedAt: saved.EndedAt,
		},
		id: saved.ID,
		Settings: Settings{
			Name: row.Target, Tool: saved.Tool, Connection: row.Connection, Catalog: saved.CatalogName,
			Namespace: saved.NamespaceName, RunAs: row.RunAs, Memory: memory.Amount(saved.MemoryMib).String(),
			TimeLimit: tool.TimeLimit(time.Duration(saved.TimeLimitSeconds) * time.Second).String(),
		},
		ToolVersion: saved.ToolVersion, ImageID: saved.ImageID, ExitCode: saved.ExitCode, Error: saved.Error,
		Result: saved.Result, ResultCut: saved.ResultCut, EventsCut: saved.EventsCut, LogCut: saved.LogCut,
	}
	if saved.GitRef != nil {
		run.Settings.Ref, run.Settings.Path = *saved.GitRef, *saved.GitPath
	}
	if err := json.Unmarshal(saved.Parameters, &run.Settings.Parameters); err != nil {
		return Run{}, fmt.Errorf("read the parameters of run %d of project %s: %w", number, in.Name, err)
	}
	alone := []Summary{run.Summary}
	if err := findWaits(ctx, queries, in, alone); err != nil {
		return Run{}, err
	}
	run.Summary = alone[0]
	return run, nil
}

func reasonOf(saved *string) Reason {
	if saved == nil {
		return ""
	}
	return Reason(*saved)
}

func orNoRun(err error, in project.Project, number int64) error {
	if errors.Is(err, db.ErrNotFound) {
		return ErrNoRun
	}
	if err != nil {
		return fmt.Errorf("read run %d of project %s: %w", number, in.Name, err)
	}
	return nil
}
