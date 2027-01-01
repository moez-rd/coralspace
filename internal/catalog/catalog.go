package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/storage"
)

const changeTimeout = 30 * time.Second

var (
	// Also the answer to a user who may not read the catalog, who must not learn that it exists.
	ErrNotFound    = errors.New("there is no such catalog")
	ErrNameTaken   = errors.New("another catalog of the project has this name")
	ErrBadName     = errors.New("SQL cannot use a catalog with the name main, memory, system or temp: DuckDB has its own")
	ErrBucketTaken = errors.New("another catalog keeps its files in this bucket")
	ErrNotMade     = errors.New("the catalog was not made")
	ErrNotEmpty    = errors.New("the catalog holds a namespace; drop its namespaces first")
)

// DuckDB attaches no catalog by these names.
var namesOfDuckDB = []string{"main", "memory", "system", "temp"}

type Catalogs struct {
	database *db.DB
	projects *project.Projects
	storages *storage.Storages
}

type Catalog struct {
	Name      string
	CreatedAt time.Time
}

type NewCatalog struct {
	Name string
	// The name of a registered storage. Empty for the built-in one.
	Storage string
	// Empty for one that the catalog makes.
	Bucket string
}

func New(database *db.DB, projects *project.Projects, storages *storage.Storages) *Catalogs {
	return &Catalogs{database, projects, storages}
}

func (c *Catalogs) List(ctx context.Context, user access.User, projectName string) ([]Catalog, error) {
	in, reach, err := c.projects.Reach(ctx, user, projectName)
	if err != nil {
		return nil, err
	}
	rows, err := c.database.ListCatalogs(ctx, in.ID)
	if err != nil {
		return nil, fmt.Errorf("list the catalogs of project %q: %w", projectName, err)
	}
	catalogs := make([]Catalog, len(rows))
	for i, row := range rows {
		catalogs[i] = Catalog(row)
	}
	return access.Readable(reach, catalogs, func(one Catalog) access.Object { return access.Object{Catalog: one.Name} }), nil
}

func (c *Catalogs) Get(ctx context.Context, user access.User, projectName, name string) (Catalog, error) {
	in, reach, err := c.projects.Reach(ctx, user, projectName)
	if err != nil {
		return Catalog{}, err
	}
	if reach.Check(access.Read, access.Object{Catalog: name}) != access.Allowed {
		return Catalog{}, ErrNotFound
	}
	row, err := c.database.GetCatalog(ctx, sqlc.GetCatalogParams{ProjectID: in.ID, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return Catalog{}, ErrNotFound
	}
	if err != nil {
		return Catalog{}, fmt.Errorf("read catalog %q of project %q: %w", name, projectName, err)
	}
	return Catalog{row.Name, row.CreatedAt}, nil
}

func (c *Catalogs) Create(ctx context.Context, owner access.User, projectName string, wanted NewCatalog) (Catalog, error) {
	name := wanted.Name
	ctx, cancel := toTheEnd(ctx)
	defer cancel()
	var created Catalog
	err := c.projects.Change(ctx, owner, projectName, func(queries *sqlc.Queries, in project.Project) error {
		if err := project.CheckName(name); err != nil {
			return err
		}
		if slices.Contains(namesOfDuckDB, name) {
			return ErrBadName
		}
		id := uuid.New()
		place, err := c.storages.PlaceFor(ctx, queries, in.ID, id, wanted.Storage, wanted.Bucket)
		if err != nil {
			return err
		}
		createdAt, err := queries.CreateCatalog(ctx, sqlc.CreateCatalogParams{
			ID: id, ProjectID: in.ID, Name: name, StorageID: place.Storage, Bucket: place.Bucket,
		})
		if db.IsTaken(err, "catalogs_name") {
			return ErrNameTaken
		}
		if db.IsTaken(err, "catalogs_bucket") {
			return ErrBucketTaken
		}
		if err != nil {
			return fmt.Errorf("save catalog %q of project %q: %w", name, projectName, err)
		}
		if wanted.Bucket == "" {
			err = c.storages.MakeBucket(ctx, queries, in.ID, place)
		} else {
			err = c.storages.TakeBucket(ctx, queries, place)
		}
		if refused, ok := errors.AsType[*storage.RefusedError](err); ok {
			return refused
		}
		if err != nil {
			return fmt.Errorf("%w: catalog %q of project %q: %w", ErrNotMade, name, projectName, err)
		}
		created = Catalog{name, createdAt}
		return nil
	})
	if err != nil {
		return Catalog{}, err
	}
	return created, nil
}

func (c *Catalogs) Delete(ctx context.Context, user access.User, projectName, name string) error {
	if _, err := c.Get(ctx, user, projectName, name); err != nil {
		return err
	}
	ctx, cancel := toTheEnd(ctx)
	defer cancel()
	return c.projects.Change(ctx, user, projectName, func(queries *sqlc.Queries, in project.Project) error {
		deleted, err := queries.DeleteCatalog(ctx, sqlc.DeleteCatalogParams{ProjectID: in.ID, Name: name})
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		if db.IsInUse(err, "namespaces_catalog") {
			return ErrNotEmpty
		}
		if err == nil {
			err = access.TakeGrantsInCatalog(ctx, queries, in.ID, name)
		}
		if err == nil {
			err = c.storages.DeleteBucket(ctx, queries, in.ID, storage.Place{Storage: deleted.StorageID, Bucket: deleted.Bucket})
		}
		if err != nil {
			return fmt.Errorf("delete catalog %q of project %q: %w", name, projectName, err)
		}
		return nil
	})
}

// A change goes on when the browser that asked for it is gone. Cut off between storage and database, it would leave a
// catalog without its bucket, or a bucket without its catalog.
func toTheEnd(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), changeTimeout)
}
