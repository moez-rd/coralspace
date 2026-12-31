package project

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrBadObject = errors.New("name a catalog, catalog.namespace or catalog.namespace.table; a catalog's name has " +
		"1 to 40 lowercase letters, digits and _, and starts with a letter, the others have 1 to 128")
	ErrBadNameInCatalog = errors.New("the name of a namespace or table has 1 to 128 lowercase letters, digits and _")
)

var validNameInCatalog = regexp.MustCompile(`^[a-z0-9_]{1,128}$`)

func (p *Projects) Grants(ctx context.Context, user access.User, name string) ([]access.Grant, error) {
	project, reach, err := p.Reach(ctx, user, name)
	if err != nil {
		return nil, err
	}
	grants, err := access.Grants(ctx, p.database.Queries, project.ID)
	if err != nil {
		return nil, err
	}
	return access.Readable(reach, grants, func(grant access.Grant) access.Object { return grant.Object }), nil
}

func (p *Projects) GiveGrant(ctx context.Context, owner access.User, name string, to access.Principal, on string, level access.Level) (access.Grant, error) {
	var given access.Grant
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		object, err := parseObject(on)
		if err != nil {
			return err
		}
		given, err = access.GiveGrant(ctx, queries, project.ID, owner, to, object, level)
		return err
	})
	return given, err
}

func (p *Projects) TakeGrant(ctx context.Context, owner access.User, name string, grant uuid.UUID) error {
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		return access.TakeGrant(ctx, queries, project.ID, grant)
	})
}

func parseObject(name string) (access.Object, error) {
	names := strings.Split(name, ".")
	isBad := func(name string) bool { return CheckNameInCatalog(name) != nil }
	if len(names) > 3 || CheckName(names[0]) != nil || slices.ContainsFunc(names[1:], isBad) {
		return access.Object{}, ErrBadObject
	}
	names = append(names, "", "")
	return access.Object{Catalog: names[0], Namespace: names[1], Table: names[2]}, nil
}

// The rule for the names of what a catalog holds.
func CheckNameInCatalog(name string) error {
	if !validNameInCatalog.MatchString(name) {
		return ErrBadNameInCatalog
	}
	return nil
}
