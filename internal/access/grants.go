package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrNoGrant          = errors.New("there is no such grant")
	ErrUnknownPrincipal = errors.New("a grant goes to a member or a service account of the project")
	ErrOwnerNeedsNone   = errors.New("owners reach everything; they need no grant")
)

type Level string

const (
	Read Level = "read"
	// Reads too.
	Write Level = "write"
)

type PrincipalKind string

const (
	UserPrincipal           PrincipalKind = "user"
	ServiceAccountPrincipal PrincipalKind = "service_account"
)

type Principal struct {
	Kind PrincipalKind
	ID   uuid.UUID
}

// A catalog, namespace or table by its name. What is wider has the narrower names empty.
type Object struct {
	Catalog   string
	Namespace string
	Table     string
}

type Grant struct {
	ID        uuid.UUID
	Principal Principal
	// Of the principal. A service account has no email.
	Name, Email string
	Object      Object
	Level       Level
	// Nothing has the object's name yet.
	Waiting bool
	GivenBy string
	GivenAt time.Time
}

func (o Object) Kind() string {
	switch {
	case o.Table != "":
		return "table"
	case o.Namespace != "":
		return "namespace"
	}
	return "catalog"
}

func (o Object) String() string {
	switch o.Kind() {
	case "table":
		return o.Catalog + "." + o.Namespace + "." + o.Table
	case "namespace":
		return o.Catalog + "." + o.Namespace
	}
	return o.Catalog
}

// An object holds itself too.
func (o Object) holds(other Object) bool {
	return o.Catalog == other.Catalog &&
		(o.Namespace == "" || o.Namespace == other.Namespace) &&
		(o.Table == "" || o.Table == other.Table)
}

func Grants(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) ([]Grant, error) {
	rows, err := queries.ListGrants(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	grants := make([]Grant, len(rows))
	for i, row := range rows {
		grants[i] = Grant{
			ID:        row.ID,
			Principal: Principal{PrincipalKind(row.PrincipalKind), row.PrincipalID},
			Name:      row.Name,
			Email:     row.Email,
			Object:    Object{row.CatalogName, row.NamespaceName, row.TableName},
			Level:     Level(row.Level),
			Waiting:   row.Waiting,
			GivenBy:   row.GivenBy,
			GivenAt:   row.GivenAt,
		}
	}
	return grants, nil
}

// Changes the level of the grant that the principal has on the object, if there is one.
func GiveGrant(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, owner User, to Principal, object Object, level Level) (Grant, error) {
	if err := takesGrants(ctx, queries, project, to); err != nil {
		return Grant{}, err
	}
	id, err := queries.GiveGrant(ctx, sqlc.GiveGrantParams{
		ProjectID:     project,
		PrincipalKind: string(to.Kind),
		PrincipalID:   to.ID,
		ObjectKind:    object.Kind(),
		CatalogName:   object.Catalog,
		NamespaceName: object.Namespace,
		TableName:     object.Table,
		Level:         string(level),
		GivenBy:       owner.ID,
	})
	if err != nil {
		return Grant{}, fmt.Errorf("save the grant on %s: %w", object, err)
	}
	grants, err := Grants(ctx, queries, project)
	if err != nil {
		return Grant{}, err
	}
	return grants[slices.IndexFunc(grants, func(grant Grant) bool { return grant.ID == id })], nil
}

func takesGrants(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, principal Principal) error {
	if principal.Kind == ServiceAccountPrincipal {
		_, err := serviceAccount(ctx, queries, project, principal.ID)
		if errors.Is(err, ErrNoAccount) {
			return ErrUnknownPrincipal
		}
		return err
	}
	role, err := queries.GetRole(ctx, sqlc.GetRoleParams{ProjectID: project, UserID: principal.ID})
	switch {
	case errors.Is(err, db.ErrNotFound):
		return ErrUnknownPrincipal
	case err != nil:
		return fmt.Errorf("read the role of user %s: %w", principal.ID, err)
	case Role(role) == Owner:
		return ErrOwnerNeedsNone
	}
	return nil
}

func TakeGrant(ctx context.Context, queries *sqlc.Queries, project, grant uuid.UUID) error {
	taken, err := queries.TakeGrant(ctx, sqlc.TakeGrantParams{ProjectID: project, ID: grant})
	if err != nil {
		return fmt.Errorf("take the grant: %w", err)
	}
	if taken == 0 {
		return ErrNoGrant
	}
	return nil
}

func takeGrantsOf(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, principal Principal) error {
	err := queries.TakeGrantsOfPrincipal(ctx, sqlc.TakeGrantsOfPrincipalParams{
		ProjectID: project, PrincipalKind: string(principal.Kind), PrincipalID: principal.ID,
	})
	if err != nil {
		return fmt.Errorf("take the grants of %s %s: %w", principal.Kind, principal.ID, err)
	}
	return nil
}

// Of a catalog that is deleted: without it, a new one of the same name would be open to those who reached the old one.
func TakeGrantsInCatalog(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, catalog string) error {
	err := queries.TakeGrantsInCatalog(ctx, sqlc.TakeGrantsInCatalogParams{ProjectID: project, CatalogName: catalog})
	if err != nil {
		return fmt.Errorf("take the grants in catalog %q: %w", catalog, err)
	}
	return nil
}

// Of a table that is dropped for good, for the reason of TakeGrantsInCatalog.
func TakeGrantsOnTable(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, table Object) error {
	err := queries.TakeGrantsOnTable(ctx, sqlc.TakeGrantsOnTableParams{
		ProjectID: project, CatalogName: table.Catalog, NamespaceName: table.Namespace, TableName: table.Table,
	})
	if err != nil {
		return fmt.Errorf("take the grants on table %s: %w", table, err)
	}
	return nil
}
