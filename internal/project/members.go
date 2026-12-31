package project

import (
	"context"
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
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		added, err = access.AddMember(ctx, queries, project.ID, email, role)
		return err
	})
	return added, err
}

func (p *Projects) ChangeRole(ctx context.Context, owner access.User, name string, member uuid.UUID, role access.Role) (access.ProjectMember, error) {
	var changed access.ProjectMember
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		changed, err = access.ChangeRole(ctx, queries, project.ID, member, role)
		return err
	})
	return changed, err
}

func (p *Projects) RemoveMember(ctx context.Context, owner access.User, name string, member uuid.UUID) error {
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		return access.RemoveMember(ctx, queries, project.ID, member)
	})
}
