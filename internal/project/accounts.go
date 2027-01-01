package project

import (
	"context"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

func (p *Projects) ServiceAccounts(ctx context.Context, owner access.User, name string) ([]access.ServiceAccount, error) {
	project, err := p.Owned(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return access.ServiceAccounts(ctx, p.database.Queries, project.ID)
}

func (p *Projects) CreateServiceAccount(ctx context.Context, owner access.User, name, account string) (access.ServiceAccount, string, error) {
	var created access.ServiceAccount
	var secret string
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		if err := CheckName(account); err != nil {
			return err
		}
		created, secret, err = access.CreateServiceAccount(ctx, queries, project.ID, account)
		return err
	})
	return created, secret, err
}

func (p *Projects) EnableServiceAccount(ctx context.Context, owner access.User, name string, account uuid.UUID, enabled bool) (access.ServiceAccount, error) {
	var changed access.ServiceAccount
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		changed, err = access.EnableServiceAccount(ctx, queries, project.ID, account, enabled)
		return err
	})
	return changed, err
}

func (p *Projects) DeleteServiceAccount(ctx context.Context, owner access.User, name string, account uuid.UUID) error {
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		if err := MustBeUnused(ctx, queries, project.ID, account); err != nil {
			return err
		}
		return access.DeleteServiceAccount(ctx, queries, project.ID, account)
	})
}

func (p *Projects) CreateSecret(ctx context.Context, owner access.User, name string, account uuid.UUID) (access.ServiceAccount, string, error) {
	var changed access.ServiceAccount
	var secret string
	err := p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		changed, secret, err = access.CreateSecret(ctx, queries, project.ID, account)
		return err
	})
	return changed, secret, err
}

func (p *Projects) RevokeSecret(ctx context.Context, owner access.User, name string, account, secret uuid.UUID) error {
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		return access.RevokeSecret(ctx, queries, project.ID, account, secret)
	})
}
