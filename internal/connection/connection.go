package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/egress"
	"github.com/moez-rd/coralspace/internal/project"
)

var (
	ErrNotFound  = errors.New("there is no such connection")
	ErrNameTaken = errors.New("another connection of the project has this name")
	ErrOtherKind = errors.New("a connection keeps its kind; make a new one instead")
	ErrNotGit    = errors.New("only a Git connection has branches and tags")
)

type RefusedError struct {
	// The value at fault, such as postgres.host, or secret. Empty if it is none alone.
	Field  string
	Reason string
}

func (e *RefusedError) Error() string { return e.Reason }

type Kind string

const (
	PostgresKind Kind = "postgres"
	GitKind      Kind = "git"
)

type Fields interface {
	Kind() Kind
	// Fills in what was left out, and refuses what breaks a rule.
	complete() (Fields, error)
	// Whether a secret saved for the others may be sent to these.
	sameAddress(others Fields) bool
	check(ctx context.Context, guard *egress.Guard, secret string) error
}

type Connection struct {
	Name      string
	Fields    Fields
	HasSecret bool
	CreatedAt time.Time
	ChangedAt time.Time
}

// What is nil stays as it is. An empty secret removes the saved one.
type Change struct {
	Name   *string
	Fields Fields
	Secret *string
}

type Connections struct {
	database *db.DB
	projects *project.Projects
	sealer   *db.Sealer
	guard    *egress.Guard
}

func New(database *db.DB, projects *project.Projects, sealer *db.Sealer, guard *egress.Guard) *Connections {
	return &Connections{database, projects, sealer, guard}
}

func (c *Connections) List(ctx context.Context, member access.User, projectName string) ([]Connection, error) {
	project, err := c.projects.Get(ctx, member, projectName)
	if err != nil {
		return nil, err
	}
	rows, err := c.database.ListConnections(ctx, project.ID)
	if err != nil {
		return nil, fmt.Errorf("list the connections of project %q: %w", projectName, err)
	}
	connections := make([]Connection, len(rows))
	for i, row := range rows {
		if connections[i], err = read(row); err != nil {
			return nil, err
		}
	}
	return connections, nil
}

func (c *Connections) Get(ctx context.Context, member access.User, projectName, name string) (Connection, error) {
	project, err := c.projects.Get(ctx, member, projectName)
	if err != nil {
		return Connection{}, err
	}
	saved, err := c.get(ctx, project.ID, name)
	return saved.Connection, err
}

func (c *Connections) Create(ctx context.Context, owner access.User, projectName, name string, fields Fields, secret string) (Connection, error) {
	if _, err := c.projects.Owned(ctx, owner, projectName); err != nil {
		return Connection{}, err
	}
	if err := project.CheckName(name); err != nil {
		return Connection{}, err
	}
	fields, err := fields.complete()
	if err != nil {
		return Connection{}, err
	}
	if err := c.check(ctx, fields, secret); err != nil {
		return Connection{}, err
	}
	text, err := json.Marshal(fields)
	if err != nil {
		return Connection{}, err
	}
	var created sqlc.Connection
	err = c.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, project project.Project) error {
		created, err = queries.CreateConnection(ctx, sqlc.CreateConnectionParams{
			ProjectID: project.ID, Name: name, Kind: string(fields.Kind()), Fields: text, SecretSealed: c.seal(secret),
		})
		return notSaved(err, name)
	})
	if err != nil {
		return Connection{}, err
	}
	return read(created)
}

// Checks the connection first, unless only its name changes.
func (c *Connections) Change(ctx context.Context, owner access.User, projectName, name string, change Change) (Connection, error) {
	found, err := c.projects.Owned(ctx, owner, projectName)
	if err != nil {
		return Connection{}, err
	}
	saved, err := c.get(ctx, found.ID, name)
	if err != nil {
		return Connection{}, err
	}
	if change.Name != nil {
		if err := project.CheckName(*change.Name); err != nil {
			return Connection{}, err
		}
		name = *change.Name
	}
	fields, secret, err := c.merge(saved, change.Fields, change.Secret)
	if err != nil {
		return Connection{}, err
	}
	if fields != saved.Fields || change.Secret != nil {
		if err := c.check(ctx, fields, secret); err != nil {
			return Connection{}, err
		}
	}
	return c.save(ctx, owner, projectName, saved.id, name, fields, secret)
}

func (c *Connections) save(ctx context.Context, owner access.User, projectName string, id uuid.UUID, name string, fields Fields, secret string) (Connection, error) {
	text, err := json.Marshal(fields)
	if err != nil {
		return Connection{}, err
	}
	var changed sqlc.Connection
	err = c.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, _ project.Project) error {
		// The secret goes with the address it was checked at, whatever another change saved meanwhile.
		changed, err = queries.ChangeConnection(ctx, sqlc.ChangeConnectionParams{
			ID: id, Name: name, Fields: text, SecretSealed: c.seal(secret),
		})
		return notSaved(err, name)
	})
	if err != nil {
		return Connection{}, err
	}
	return read(changed)
}

func (c *Connections) Delete(ctx context.Context, owner access.User, projectName, name string) error {
	return c.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, in project.Project) error {
		saved, err := queries.GetConnection(ctx, sqlc.GetConnectionParams{ProjectID: in.ID, Name: name})
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		if err == nil {
			err = project.MustBeUnused(ctx, queries, in.ID, saved.ID)
		}
		if err == nil {
			err = queries.DeleteConnection(ctx, saved.ID)
		}
		if err != nil {
			return fmt.Errorf("delete connection %q: %w", name, err)
		}
		return nil
	})
}

func (c *Connections) Check(ctx context.Context, member access.User, projectName, name string) error {
	project, err := c.projects.Get(ctx, member, projectName)
	if err != nil {
		return err
	}
	saved, err := c.get(ctx, project.ID, name)
	if err != nil {
		return err
	}
	secret, err := c.open(saved)
	if err != nil {
		return err
	}
	return c.check(ctx, saved.Fields, secret)
}

// Checks what an owner is about to save: a new connection if the name is empty, else a change of that one.
func (c *Connections) CheckUnsaved(ctx context.Context, owner access.User, projectName, name string, fields Fields, secret *string) error {
	project, err := c.projects.Owned(ctx, owner, projectName)
	if err != nil {
		return err
	}
	var saved savedConnection
	if name != "" {
		if saved, err = c.get(ctx, project.ID, name); err != nil {
			return err
		}
	}
	fields, opened, err := c.merge(saved, fields, secret)
	if err != nil {
		return err
	}
	return c.check(ctx, fields, opened)
}

func (c *Connections) Refs(ctx context.Context, member access.User, projectName, name string) ([]Ref, error) {
	project, err := c.projects.Get(ctx, member, projectName)
	if err != nil {
		return nil, err
	}
	saved, err := c.get(ctx, project.ID, name)
	if err != nil {
		return nil, err
	}
	git, ok := saved.Fields.(Git)
	if !ok {
		return nil, ErrNotGit
	}
	secret, err := c.open(saved)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return git.refs(ctx, c.guard, secret)
}

// With its secret, for a run.
func (c *Connections) Open(ctx context.Context, queries *sqlc.Queries, id uuid.UUID) (Connection, string, error) {
	row, err := queries.GetConnectionByID(ctx, id)
	if err != nil {
		return Connection{}, "", fmt.Errorf("read connection %s: %w", id, err)
	}
	connection, err := read(row)
	if err != nil {
		return Connection{}, "", err
	}
	secret, err := c.open(savedConnection{connection, row.ID, row.SecretSealed})
	return connection, secret, err
}

func (c *Connections) check(ctx context.Context, fields Fields, secret string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return fields.check(ctx, c.guard, secret)
}

type savedConnection struct {
	Connection
	id     uuid.UUID
	sealed []byte
}

func (c *Connections) get(ctx context.Context, project uuid.UUID, name string) (savedConnection, error) {
	row, err := c.database.GetConnection(ctx, sqlc.GetConnectionParams{ProjectID: project, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return savedConnection{}, ErrNotFound
	}
	if err != nil {
		return savedConnection{}, fmt.Errorf("read connection %q: %w", name, err)
	}
	connection, err := read(row)
	return savedConnection{connection, row.ID, row.SecretSealed}, err
}

// The fields and the secret that the saved connection, if there is one, will have.
func (c *Connections) merge(saved savedConnection, fields Fields, secret *string) (Fields, string, error) {
	if fields == nil {
		fields = saved.Fields
	}
	fields, err := fields.complete()
	if err != nil {
		return nil, "", err
	}
	if saved.Fields != nil && fields.Kind() != saved.Fields.Kind() {
		return nil, "", ErrOtherKind
	}
	if secret != nil {
		return fields, *secret, nil
	}
	if saved.HasSecret && !fields.sameAddress(saved.Fields) {
		return nil, "", &RefusedError{"secret", "the saved secret goes to no other address or account: give it again"}
	}
	opened, err := c.open(saved)
	return fields, opened, err
}

func (c *Connections) seal(secret string) []byte {
	if secret == "" {
		return nil
	}
	return c.sealer.Seal(secret)
}

func (c *Connections) open(saved savedConnection) (string, error) {
	if !saved.HasSecret {
		return "", nil
	}
	secret, err := c.sealer.Open(saved.sealed)
	if err != nil {
		return "", fmt.Errorf("read the secret of connection %q: %w", saved.Name, err)
	}
	return secret, nil
}

func read(row sqlc.Connection) (Connection, error) {
	connection := Connection{Name: row.Name, HasSecret: row.SecretSealed != nil, CreatedAt: row.CreatedAt, ChangedAt: row.ChangedAt}
	var err error
	switch Kind(row.Kind) {
	case PostgresKind:
		connection.Fields, err = parse[Postgres](row.Fields)
	case GitKind:
		connection.Fields, err = parse[Git](row.Fields)
	}
	if err != nil {
		return Connection{}, fmt.Errorf("read the fields of connection %q: %w", row.Name, err)
	}
	return connection, nil
}

func parse[F Fields](text []byte) (fields F, err error) {
	err = json.Unmarshal(text, &fields)
	return fields, err
}

func notSaved(err error, name string) error {
	switch {
	case err == nil:
		return nil
	case db.IsTaken(err, "connections_name"):
		return ErrNameTaken
	case errors.Is(err, db.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("save connection %q: %w", name, err)
}
