package project

import (
	"context"
	"fmt"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

func (p *Projects) Members(ctx context.Context, user access.User, name string) ([]access.ProjectMember, error) {
	project, err := p.Get(ctx, user, name)
	if err != nil {
		return nil, err
	}
	return access.Members(ctx, p.database.Queries, project.ID)
}

func (p *Projects) AddMember(ctx context.Context, owner access.User, name, email string, role access.Role) (access.ProjectMember, error) {
	var added access.ProjectMember
	err := p.changeMembers(ctx, owner, name, func(queries *sqlc.Queries, project uuid.UUID) (err error) {
		added, err = access.AddMember(ctx, queries, project, email, role)
		return err
	})
	return added, err
}

func (p *Projects) ChangeRole(ctx context.Context, owner access.User, name string, member uuid.UUID, role access.Role) (access.ProjectMember, error) {
	var changed access.ProjectMember
	err := p.changeMembers(ctx, owner, name, func(queries *sqlc.Queries, project uuid.UUID) (err error) {
		changed, err = access.ChangeRole(ctx, queries, project, member, role)
		return err
	})
	return changed, err
}

func (p *Projects) RemoveMember(ctx context.Context, owner access.User, name string, member uuid.UUID) error {
	return p.changeMembers(ctx, owner, name, func(queries *sqlc.Queries, project uuid.UUID) error {
		return access.RemoveMember(ctx, queries, project, member)
	})
}

func (p *Projects) changeMembers(ctx context.Context, user access.User, name string, change func(*sqlc.Queries, uuid.UUID) error) error {
	return p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		// Before the role is read: of two owners who remove each other at once, the second is no longer one.
		if err := queries.LockMembers(ctx, name); err != nil {
			return fmt.Errorf("lock the members of project %q: %w", name, err)
		}
		project, err := get(ctx, queries, user, name)
		if err != nil {
			return err
		}
		if project.Role != access.Owner {
			return ErrOwnersOnly
		}
		return change(queries, project.ID)
	})
}
