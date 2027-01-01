package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/tool"
)

var (
	ErrNoTarget  = errors.New("there is no such ingestion or transformation")
	ErrNameTaken = errors.New("another ingestion or transformation of the project has this name")
)

type RefusedError struct {
	// The setting at fault, such as runAs or parameters.tables.
	Field  string
	Reason string
}

func (e *RefusedError) Error() string { return e.Reason }

type Targets struct {
	database    *db.DB
	projects    *project.Projects
	connections *connection.Connections
	tools       *tool.Tools
}

type Settings struct {
	Name       string
	Tool       string
	Connection string
	// A branch or tag, and a folder in the repository. Of a transformation only.
	Ref, Path  string
	Catalog    string
	Namespace  string
	Parameters map[string]any
	// The name of a service account.
	RunAs string
	// Empty for those of the tool.
	Memory, TimeLimit string
}

type Target struct {
	Settings
	// Whether the run-as account has write on the namespace now.
	CanWrite bool
	// Nil before the first.
	LastRun   *Summary
	CreatedAt time.Time
	ChangedAt time.Time
}

func NewTargets(database *db.DB, projects *project.Projects, connections *connection.Connections, tools *tool.Tools) *Targets {
	return &Targets{database, projects, connections, tools}
}

func (t *Targets) Tools(ctx context.Context, member access.User, projectName string) ([]tool.Tool, tool.Bounds, error) {
	if _, err := t.projects.Get(ctx, member, projectName); err != nil {
		return nil, tool.Bounds{}, err
	}
	return t.tools.List(), t.tools.Bounds(), nil
}

func (t *Targets) List(ctx context.Context, member access.User, projectName string, kind tool.Kind) ([]Target, error) {
	in, err := t.projects.Get(ctx, member, projectName)
	if err != nil {
		return nil, err
	}
	rows, err := t.database.ListTargets(ctx, sqlc.ListTargetsParams{ProjectID: in.ID, Kind: string(kind)})
	if err != nil {
		return nil, fmt.Errorf("list the %ss of project %q: %w", kind, projectName, err)
	}
	targets := make([]Target, len(rows))
	for i, row := range rows {
		if targets[i], err = view(ctx, t.database.Queries, in, sqlc.GetTargetRow(row)); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

func (t *Targets) Get(ctx context.Context, member access.User, projectName string, kind tool.Kind, name string) (Target, error) {
	in, err := t.projects.Get(ctx, member, projectName)
	if err != nil {
		return Target{}, err
	}
	row, err := get(ctx, t.database.Queries, in.ID, kind, name)
	if err != nil {
		return Target{}, err
	}
	return view(ctx, t.database.Queries, in, row)
}

func (t *Targets) Create(ctx context.Context, owner access.User, projectName string, kind tool.Kind, wanted Settings) (Target, error) {
	if _, err := t.projects.Owned(ctx, owner, projectName); err != nil {
		return Target{}, err
	}
	checked, err := t.check(kind, wanted)
	if err != nil {
		return Target{}, err
	}
	if kind == tool.Transformation {
		if err := t.checkRef(ctx, owner, projectName, checked.Settings); err != nil {
			return Target{}, err
		}
	}
	return t.save(ctx, owner, projectName, kind, checked, func(queries *sqlc.Queries, in project.Project, row sqlc.ChangeTargetParams) error {
		return queries.CreateTarget(ctx, sqlc.CreateTargetParams{
			ProjectID: in.ID, Kind: string(kind), Name: row.Name, Tool: row.Tool, ConnectionID: row.ConnectionID,
			GitRef: row.GitRef, GitPath: row.GitPath, CatalogName: row.CatalogName, NamespaceName: row.NamespaceName,
			Parameters: row.Parameters, RunAsID: row.RunAsID, MemoryMib: row.MemoryMib, TimeLimitSeconds: row.TimeLimitSeconds,
		})
	})
}

// Replaces every setting.
func (t *Targets) Change(ctx context.Context, owner access.User, projectName string, kind tool.Kind, name string, wanted Settings) (Target, error) {
	in, err := t.projects.Owned(ctx, owner, projectName)
	if err != nil {
		return Target{}, err
	}
	saved, err := get(ctx, t.database.Queries, in.ID, kind, name)
	if err != nil {
		return Target{}, err
	}
	checked, err := t.check(kind, wanted)
	if err != nil {
		return Target{}, err
	}
	// Other changes go through while the Git server does not answer.
	if kind == tool.Transformation && (checked.Connection != saved.Connection || checked.Ref != *saved.Target.GitRef) {
		if err := t.checkRef(ctx, owner, projectName, checked.Settings); err != nil {
			return Target{}, err
		}
	}
	return t.save(ctx, owner, projectName, kind, checked, func(queries *sqlc.Queries, _ project.Project, row sqlc.ChangeTargetParams) error {
		row.ID = saved.Target.ID
		changed, err := queries.ChangeTarget(ctx, row)
		if err == nil && changed == 0 {
			return ErrNoTarget
		}
		return err
	})
}

func (t *Targets) Delete(ctx context.Context, owner access.User, projectName string, kind tool.Kind, name string) error {
	return t.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, in project.Project) error {
		saved, err := get(ctx, queries, in.ID, kind, name)
		if err != nil {
			return err
		}
		if err = project.MustBeUnused(ctx, queries, in.ID, saved.Target.ID); err == nil {
			err = queries.DeleteTarget(ctx, saved.Target.ID)
		}
		if err != nil {
			return fmt.Errorf("delete %s %q: %w", kind, name, err)
		}
		return nil
	})
}

// Settings that follow their rules, apart from what they name in the project.
type checked struct {
	Settings
	tool   tool.Tool
	limits tool.Limits
}

func (t *Targets) check(kind tool.Kind, wanted Settings) (checked, error) {
	if err := project.CheckName(wanted.Name); err != nil {
		return checked{}, err
	}
	if err := project.CheckNameInCatalog(wanted.Namespace); err != nil {
		return checked{}, &RefusedError{"namespace", err.Error()}
	}
	with, ok := t.tools.Get(kind, wanted.Tool)
	if !ok {
		return checked{}, &RefusedError{"tool", fmt.Sprintf("the platform offers no tool %q for %ss", wanted.Tool, kind)}
	}
	var err error
	if wanted.Parameters, err = with.Complete(wanted.Parameters); err != nil {
		return checked{}, refused("parameters.", err)
	}
	limits, err := t.tools.Limits(wanted.Memory, wanted.TimeLimit)
	if err != nil {
		return checked{}, refused("", err)
	}
	if kind == tool.Transformation {
		if wanted.Path, err = cleanPath(wanted.Path); err != nil {
			return checked{}, err
		}
	}
	return checked{wanted, with, limits}, nil
}

func refused(in string, err error) error {
	if wrong, ok := errors.AsType[*tool.RefusedError](err); ok {
		return &RefusedError{in + wrong.Field, wrong.Reason}
	}
	return err
}

// Empty for the root of the repository.
func cleanPath(folder string) (string, error) {
	if slices.Contains(strings.Split(folder, "/"), "..") || strings.ContainsFunc(folder, unicode.IsControl) || strings.Contains(folder, `\`) {
		return "", &RefusedError{"path", "a path names a folder in the repository, such as models/shop"}
	}
	return strings.TrimPrefix(path.Clean("/"+folder), "/"), nil
}

func (t *Targets) checkRef(ctx context.Context, owner access.User, projectName string, wanted Settings) error {
	if wanted.Ref == "" {
		return &RefusedError{"ref", "a transformation needs a branch or tag"}
	}
	refs, err := t.connections.Refs(ctx, owner, projectName, wanted.Connection)
	if errors.Is(err, connection.ErrNotFound) {
		return errNoConnection
	}
	if errors.Is(err, connection.ErrNotGit) {
		return &RefusedError{"connection", "a transformation takes its code from a Git connection"}
	}
	if failed, ok := errors.AsType[*connection.RefusedError](err); ok {
		return &RefusedError{"ref", "the branches and tags cannot be read: " + failed.Reason}
	}
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(refs, func(ref connection.Ref) bool { return ref.Name == wanted.Ref }) {
		return &RefusedError{"ref", fmt.Sprintf("the repository has no branch or tag %q", wanted.Ref)}
	}
	return nil
}

var (
	errNoConnection = &RefusedError{"connection", "the project has no such connection"}
	errNoCatalog    = &RefusedError{"catalog", "the project has no such catalog"}
	errNoAccount    = &RefusedError{"runAs", "the project has no such service account"}
)

func (t *Targets) save(ctx context.Context, owner access.User, projectName string, kind tool.Kind, wanted checked,
	write func(*sqlc.Queries, project.Project, sqlc.ChangeTargetParams) error,
) (Target, error) {
	var saved Target
	err := t.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, in project.Project) error {
		if err := wanted.mustFit(in); err != nil {
			return err
		}
		row, err := rowOf(ctx, queries, in.ID, kind, wanted)
		if err != nil {
			return err
		}
		err = write(queries, in, row)
		if db.IsTaken(err, "targets_name") {
			return ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("save %s %q: %w", kind, wanted.Name, err)
		}
		read, err := get(ctx, queries, in.ID, kind, wanted.Name)
		if err != nil {
			return err
		}
		saved, err = view(ctx, queries, in, read)
		return err
	})
	if err != nil {
		return Target{}, err
	}
	return saved, nil
}

// Finds what the settings name.
func rowOf(ctx context.Context, queries *sqlc.Queries, in uuid.UUID, kind tool.Kind, wanted checked) (sqlc.ChangeTargetParams, error) {
	from, err := queries.GetConnection(ctx, sqlc.GetConnectionParams{ProjectID: in, Name: wanted.Connection})
	if err != nil {
		return sqlc.ChangeTargetParams{}, orMissing(err, errNoConnection)
	}
	if !slices.Contains(wanted.tool.ConnectionKinds, connection.Kind(from.Kind)) {
		return sqlc.ChangeTargetParams{}, &RefusedError{"connection", fmt.Sprintf("%s reads no connection of the kind %s", wanted.Tool, from.Kind)}
	}
	if _, err := queries.GetCatalog(ctx, sqlc.GetCatalogParams{ProjectID: in, Name: wanted.Catalog}); err != nil {
		return sqlc.ChangeTargetParams{}, orMissing(err, errNoCatalog)
	}
	account, err := queries.GetServiceAccountID(ctx, sqlc.GetServiceAccountIDParams{ProjectID: in, Name: wanted.RunAs})
	if err != nil {
		return sqlc.ChangeTargetParams{}, orMissing(err, errNoAccount)
	}
	parameters, err := json.Marshal(wanted.Parameters)
	if err != nil {
		return sqlc.ChangeTargetParams{}, err
	}
	row := sqlc.ChangeTargetParams{
		Name: wanted.Name, Tool: wanted.Tool, ConnectionID: from.ID, CatalogName: wanted.Catalog, NamespaceName: wanted.Namespace,
		Parameters: parameters, RunAsID: account,
	}
	if kind == tool.Transformation {
		row.GitRef, row.GitPath = &wanted.Ref, &wanted.Path
	}
	if memory := wanted.limits.Memory; memory != nil {
		row.MemoryMib = new(int32(*memory))
	}
	if limit := wanted.limits.TimeLimit; limit != nil {
		row.TimeLimitSeconds = new(int32(time.Duration(*limit).Seconds()))
	}
	return row, nil
}

func orMissing(err error, missing *RefusedError) error {
	if errors.Is(err, db.ErrNotFound) {
		return missing
	}
	return fmt.Errorf("read what the settings name: %w", err)
}

func get(ctx context.Context, queries *sqlc.Queries, in uuid.UUID, kind tool.Kind, name string) (sqlc.GetTargetRow, error) {
	row, err := queries.GetTarget(ctx, sqlc.GetTargetParams{ProjectID: in, Kind: string(kind), Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return sqlc.GetTargetRow{}, ErrNoTarget
	}
	if err != nil {
		return sqlc.GetTargetRow{}, fmt.Errorf("read %s %q: %w", kind, name, err)
	}
	return row, nil
}

func settingsOf(row sqlc.GetTargetRow) (Settings, error) {
	saved := row.Target
	settings := Settings{
		Name: saved.Name, Tool: saved.Tool, Connection: row.Connection, Catalog: saved.CatalogName,
		Namespace: saved.NamespaceName, RunAs: row.RunAs,
	}
	if saved.GitRef != nil {
		settings.Ref, settings.Path = *saved.GitRef, *saved.GitPath
	}
	if saved.MemoryMib != nil {
		settings.Memory = memory.Amount(*saved.MemoryMib).String()
	}
	if saved.TimeLimitSeconds != nil {
		settings.TimeLimit = tool.TimeLimit(time.Duration(*saved.TimeLimitSeconds) * time.Second).String()
	}
	if err := json.Unmarshal(saved.Parameters, &settings.Parameters); err != nil {
		return Settings{}, fmt.Errorf("read the parameters of %s %q: %w", saved.Kind, saved.Name, err)
	}
	return settings, nil
}

func view(ctx context.Context, queries *sqlc.Queries, in project.Project, row sqlc.GetTargetRow) (Target, error) {
	saved := row.Target
	settings, err := settingsOf(row)
	if err != nil {
		return Target{}, err
	}
	target := Target{Settings: settings, CreatedAt: saved.CreatedAt, ChangedAt: saved.ChangedAt}
	last, err := list(ctx, queries, in, &saved.ID, Page{Size: 1})
	if err != nil {
		return Target{}, err
	}
	if len(last) > 0 {
		target.LastRun = &last[0]
	}
	account := access.Principal{Kind: access.ServiceAccountPrincipal, ID: saved.RunAsID}
	reach, err := access.ReachOf(ctx, queries, saved.ProjectID, account, access.Member)
	if err != nil {
		return Target{}, err
	}
	into := access.Object{Catalog: saved.CatalogName, Namespace: saved.NamespaceName}
	target.CanWrite = reach.Check(access.Write, into) == access.Allowed
	return target, nil
}
