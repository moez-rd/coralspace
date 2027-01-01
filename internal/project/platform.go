package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
)

var (
	ErrAdminsOnly    = errors.New("only platform admins manage the platform's projects")
	ErrHoldsCatalogs = errors.New("the project holds a catalog; its owners must delete its catalogs first")
)

// A project as platform admins see it: nothing of what it holds.
type Listed struct {
	Name        string
	DisplayName string
	Owners      []access.User
	MemoryQuota memory.Amount
	CreatedAt   time.Time
}

type NewProject struct {
	Name string
	// The name, if empty.
	DisplayName string
	OwnerEmail  string
	// Such as 8 GiB, or 0.
	MemoryQuota string
}

func (p *Projects) IsPlatformAdmin(user access.User) bool {
	return slices.ContainsFunc(p.admins, func(email string) bool { return strings.EqualFold(email, user.Email) })
}

func (p *Projects) ListAll(ctx context.Context, admin access.User) ([]Listed, error) {
	if !p.IsPlatformAdmin(admin) {
		return nil, ErrAdminsOnly
	}
	rows, err := p.database.ListProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	owners, err := access.Owners(ctx, p.database.Queries)
	if err != nil {
		return nil, err
	}
	projects := make([]Listed, len(rows))
	for i, row := range rows {
		projects[i] = Listed{row.Name, row.DisplayName, owners[row.ID], memory.Amount(row.MemoryQuotaMib), row.CreatedAt}
	}
	return projects, nil
}

func (p *Projects) Create(ctx context.Context, admin access.User, wanted NewProject) (Listed, error) {
	if !p.IsPlatformAdmin(admin) {
		return Listed{}, ErrAdminsOnly
	}
	if err := CheckName(wanted.Name); err != nil {
		return Listed{}, err
	}
	if wanted.DisplayName == "" {
		wanted.DisplayName = wanted.Name
	}
	displayName, err := checkDisplayName(wanted.DisplayName)
	if err != nil {
		return Listed{}, err
	}

	quota, err := parseQuota(wanted.MemoryQuota)
	if err != nil {
		return Listed{}, err
	}

	var created Listed
	err = p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		if err := queries.LockMemoryQuotas(ctx); err != nil {
			return fmt.Errorf("lock the memory quotas: %w", err)
		}
		if err := p.mustBeLeft(ctx, queries, 0, quota); err != nil {
			return err
		}
		owner, err := access.UserByEmail(ctx, queries, wanted.OwnerEmail)
		if err != nil {
			return err
		}
		row, err := queries.CreateProject(ctx, sqlc.CreateProjectParams{
			Name: wanted.Name, DisplayName: displayName, CreatedBy: admin.ID, MemoryQuotaMib: int32(quota),
		})
		if db.IsTaken(err, "projects_name") {
			return ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("create project %q: %w", wanted.Name, err)
		}
		created = Listed{wanted.Name, displayName, []access.User{owner}, quota, row.CreatedAt}
		return access.MakeOwner(ctx, queries, row.ID, owner)
	})
	if err != nil {
		return Listed{}, err
	}
	return created, nil
}

func (p *Projects) AddOwner(ctx context.Context, admin access.User, name, email string) (access.User, error) {
	if !p.IsPlatformAdmin(admin) {
		return access.User{}, ErrAdminsOnly
	}
	var owner access.User
	err := p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		project, err := queries.HoldProject(ctx, name)
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read project %q: %w", name, err)
		}
		if owner, err = access.UserByEmail(ctx, queries, email); err != nil {
			return err
		}
		return access.MakeOwner(ctx, queries, project, owner)
	})
	if err != nil {
		return access.User{}, err
	}
	return owner, nil
}

func (p *Projects) Delete(ctx context.Context, admin access.User, name string) error {
	if !p.IsPlatformAdmin(admin) {
		return ErrAdminsOnly
	}
	return p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		storageUser, err := queries.DeleteProject(ctx, name)
		switch {
		case errors.Is(err, db.ErrNotFound):
			return ErrNotFound
		case db.IsInUse(err, "catalogs_project"):
			return ErrHoldsCatalogs
		}
		if err == nil && storageUser != nil {
			err = p.storages.RemoveUser(ctx, *storageUser)
		}
		if err != nil {
			return fmt.Errorf("delete project %q: %w", name, err)
		}
		return nil
	})
}
