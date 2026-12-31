package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/project"
)

const maxIcebergRequest = 1 << 20

var (
	// Also for one that the caller may not read, who must not learn that it exists.
	errNoNamespace     = &icebergError{"there is no such namespace", "NoSuchNamespaceException", http.StatusNotFound}
	errNamespaceExists = &icebergError{"the catalog has a namespace of this name", "AlreadyExistsException", http.StatusConflict}
	errMayNotCreate    = &icebergError{"creating a namespace takes write on the catalog, or on the namespace's name",
		"ForbiddenException", http.StatusForbidden}
	errMayNotChange = &icebergError{"changing or dropping a namespace takes write on it", "ForbiddenException", http.StatusForbidden}
	errNotOneLevel  = badRequest("a namespace has one level")
)

func badRequest(reason string) *icebergError {
	return &icebergError{reason, "BadRequestException", http.StatusBadRequest}
}

func (c *Catalogs) Namespaces(ctx context.Context, user access.User, projectName, name string) ([]string, error) {
	in, reach, err := c.projects.Reach(ctx, user, projectName)
	if err != nil {
		return nil, err
	}
	if reach.Check(access.Read, access.Object{Catalog: name}) != access.Allowed {
		return nil, ErrNotFound
	}
	id, err := c.database.GetCatalogID(ctx, sqlc.GetCatalogIDParams{ProjectID: in.ID, ProjectName: projectName, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog %q of project %q: %w", name, projectName, err)
	}
	return c.namespacesIn(ctx, opened{id, name, reach})
}

// The catalog that a request is about, and what its caller may do there.
type opened struct {
	id    uuid.UUID
	name  string
	reach access.Reach
}

func (c *Catalogs) namespacesIn(ctx context.Context, in opened) ([]string, error) {
	names, err := c.database.ListNamespaces(ctx, in.id)
	if err != nil {
		return nil, fmt.Errorf("list the namespaces of catalog %q: %w", in.name, err)
	}
	return access.Readable(in.reach, names, in.object), nil
}

func (in opened) object(namespace string) access.Object {
	return access.Object{Catalog: in.name, Namespace: namespace}
}

func (c *Catalogs) open(ctx context.Context, bearer access.Bearer, r *http.Request) (opened, error) {
	id, err := uuid.Parse(r.PathValue("prefix"))
	if err != nil {
		return opened{}, errNoWarehouse
	}
	name, err := c.database.GetCatalogName(ctx, sqlc.GetCatalogNameParams{ID: id, ProjectID: bearer.Project})
	if errors.Is(err, db.ErrNotFound) {
		return opened{}, errNoWarehouse
	}
	if err != nil {
		return opened{}, fmt.Errorf("read catalog %s: %w", id, err)
	}
	reach, err := access.ReachOf(ctx, c.database.Queries, bearer.Project, bearer.Principal, access.Member)
	if err != nil {
		return opened{}, err
	}
	if reach.Check(access.Read, access.Object{Catalog: name}) != access.Allowed {
		return opened{}, errNoWarehouse
	}
	return opened{id, name, reach}, nil
}

type properties map[string]string

func (c *Catalogs) readNamespace(ctx context.Context, in opened, name string) (properties, error) {
	// A name that breaks the rule has no namespace, and PostgreSQL refuses some, such as one with a zero byte.
	if project.CheckNameInCatalog(name) != nil || in.reach.Check(access.Read, in.object(name)) != access.Allowed {
		return nil, errNoNamespace
	}
	saved, err := c.database.GetNamespaceProperties(ctx, sqlc.GetNamespacePropertiesParams{CatalogID: in.id, Name: name})
	return in.properties(name, saved, err)
}

func (in opened) properties(namespace string, saved []byte, err error) (properties, error) {
	if errors.Is(err, db.ErrNotFound) {
		return nil, errNoNamespace
	}
	var read properties
	if err == nil {
		err = json.Unmarshal(saved, &read)
	}
	if err != nil {
		return nil, fmt.Errorf("read namespace %s: %w", in.object(namespace), err)
	}
	return read, nil
}

func (c *Catalogs) openToChange(ctx context.Context, bearer access.Bearer, r *http.Request) (opened, string, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return opened{}, "", err
	}
	name := r.PathValue("namespace")
	if _, err := c.readNamespace(ctx, in, name); err != nil {
		return opened{}, "", err
	}
	if in.reach.Check(access.Write, in.object(name)) != access.Allowed {
		return opened{}, "", errMayNotChange
	}
	return in, name, nil
}

type namespaceAnswer struct {
	Namespace  []string   `json:"namespace"`
	Properties properties `json:"properties"`
}

func (c *Catalogs) listNamespaces(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	var names []string
	if parent := r.URL.Query().Get("parent"); parent != "" {
		// With one level, a namespace holds no others.
		_, err = c.readNamespace(ctx, in, parent)
	} else {
		names, err = c.namespacesIn(ctx, in)
	}
	if err != nil {
		return nil, err
	}
	listed := make([][]string, len(names))
	for i, name := range names {
		listed[i] = []string{name}
	}
	return map[string][][]string{"namespaces": listed}, nil
}

func (c *Catalogs) createNamespace(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted namespaceAnswer
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	if len(wanted.Namespace) != 1 {
		return nil, errNotOneLevel
	}
	name := wanted.Namespace[0]
	if err := project.CheckNameInCatalog(name); err != nil {
		return nil, badRequest(err.Error())
	}
	if wanted.Properties == nil {
		wanted.Properties = properties{}
	}

	in, err := c.open(ctx, bearer, r)
	if errors.Is(err, errNoWarehouse) {
		// Iceberg's API has no 404 for this request.
		return nil, errMayNotCreate
	}
	if err != nil {
		return nil, err
	}
	// Before the right to create: clients create a namespace each time they write to it, and go on after a 409 only.
	if _, err := c.readNamespace(ctx, in, name); err == nil {
		return nil, errNamespaceExists
	} else if !errors.Is(err, errNoNamespace) {
		return nil, err
	}
	if in.reach.Check(access.Write, in.object(name)) != access.Allowed {
		return nil, errMayNotCreate
	}
	saved, err := json.Marshal(wanted.Properties)
	if err != nil {
		return nil, fmt.Errorf("write the properties of namespace %s: %w", in.object(name), err)
	}
	created, err := c.database.CreateNamespace(ctx, sqlc.CreateNamespaceParams{CatalogID: in.id, Name: name, Properties: saved})
	if db.IsTaken(err, "namespaces_name") {
		return nil, errNamespaceExists
	}
	if err != nil {
		return nil, fmt.Errorf("save namespace %s: %w", in.object(name), err)
	}
	if created == 0 {
		return nil, errMayNotCreate
	}
	return wanted, nil
}

func (c *Catalogs) loadNamespace(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	name := r.PathValue("namespace")
	read, err := c.readNamespace(ctx, in, name)
	if err != nil {
		return nil, err
	}
	return namespaceAnswer{[]string{name}, read}, nil
}

func (c *Catalogs) namespaceExists(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	_, err := c.loadNamespace(ctx, bearer, r)
	return nil, err
}

func (c *Catalogs) dropNamespace(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, name, err := c.openToChange(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	dropped, err := c.database.DeleteNamespace(ctx, sqlc.DeleteNamespaceParams{CatalogID: in.id, Name: name})
	if err != nil {
		return nil, fmt.Errorf("drop namespace %s: %w", in.object(name), err)
	}
	if dropped == 0 {
		return nil, errNoNamespace
	}
	return nil, nil
}

type propertiesChange struct {
	Updated []string `json:"updated"`
	Removed []string `json:"removed"`
	Missing []string `json:"missing"`
}

func (c *Catalogs) changeNamespaceProperties(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted struct {
		Removals []string   `json:"removals"`
		Updates  properties `json:"updates"`
	}
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	change := propertiesChange{Updated: slices.AppendSeq([]string{}, maps.Keys(wanted.Updates)), Removed: []string{}, Missing: []string{}}
	slices.Sort(change.Updated)
	slices.Sort(wanted.Removals)
	for _, key := range wanted.Removals {
		if _, both := wanted.Updates[key]; both {
			return nil, &icebergError{fmt.Sprintf("the property %q is both updated and removed", key),
				"UnprocessableEntityException", http.StatusUnprocessableEntity}
		}
	}

	in, name, err := c.openToChange(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	err = c.database.Tx(ctx, func(queries *sqlc.Queries) error {
		saved, err := queries.LockNamespaceProperties(ctx, sqlc.LockNamespacePropertiesParams{CatalogID: in.id, Name: name})
		changed, err := in.properties(name, saved, err)
		if err != nil {
			return err
		}
		for _, key := range slices.Compact(wanted.Removals) {
			if _, set := changed[key]; set {
				delete(changed, key)
				change.Removed = append(change.Removed, key)
			} else {
				change.Missing = append(change.Missing, key)
			}
		}
		maps.Copy(changed, wanted.Updates)
		if saved, err = json.Marshal(changed); err == nil {
			err = queries.SetNamespaceProperties(ctx, sqlc.SetNamespacePropertiesParams{CatalogID: in.id, Name: name, Properties: saved})
		}
		if err != nil {
			return fmt.Errorf("save the properties of namespace %s: %w", in.object(name), err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return change, nil
}

func readJSON(r *http.Request, into any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxIcebergRequest)).Decode(into); err != nil {
		return badRequest("the request's body cannot be read: " + err.Error())
	}
	return nil
}
