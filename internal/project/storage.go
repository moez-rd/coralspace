package project

import (
	"context"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/storage"
)

func (p *Projects) Storages(ctx context.Context, owner access.User, name string) ([]storage.Storage, error) {
	project, err := p.Owned(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.storages.List(ctx, p.database.Queries, project.ID)
}

// Saves nothing if the storage gives no key.
func (p *Projects) RegisterStorage(ctx context.Context, owner access.User, name string, wanted storage.NewStorage) (storage.Storage, error) {
	if _, err := p.Owned(ctx, owner, name); err != nil {
		return storage.Storage{}, err
	}
	if err := CheckName(wanted.Name); err != nil {
		return storage.Storage{}, err
	}
	tested, err := p.storages.Test(ctx, wanted)
	if err != nil {
		return storage.Storage{}, err
	}
	var registered storage.Storage
	err = p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) (err error) {
		registered, err = p.storages.Register(ctx, queries, project.ID, tested)
		return err
	})
	return registered, err
}

func (p *Projects) ReplaceStorageKey(ctx context.Context, owner access.User, name, storageName string, key storage.AccessKey) error {
	project, err := p.Owned(ctx, owner, name)
	if err != nil {
		return err
	}
	id, err := p.storages.TestKey(ctx, p.database.Queries, project.ID, storageName, key)
	if err != nil {
		return err
	}
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, _ Project) error {
		return p.storages.ReplaceKey(ctx, queries, id, key)
	})
}

func (p *Projects) DeleteStorage(ctx context.Context, owner access.User, name, storageName string) error {
	return p.Change(ctx, owner, name, func(queries *sqlc.Queries, project Project) error {
		return p.storages.Delete(ctx, queries, project.ID, storageName)
	})
}
