package project

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/storage"
)

var (
	// Also the answer to a user who is not a member, who must not learn that the project exists.
	ErrNotFound       = errors.New("there is no such project")
	ErrOwnersOnly     = errors.New("only owners may do this")
	ErrBadName        = errors.New("a name has 1 to 40 lowercase letters, digits and _, and starts with a letter")
	ErrNameTaken      = errors.New("another project has this name")
	ErrBadDisplayName = errors.New("a display name has 1 to 80 characters, all on one line")
)

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

type Projects struct {
	database *db.DB
	storages *storage.Storages
	admins   []string
	// For the runs of all projects.
	totalMemory memory.Amount
}

// A project as one of its members sees it.
type Project struct {
	ID          uuid.UUID
	Name        string
	DisplayName string
	Role        access.Role
	// What its running runs may take together.
	MemoryQuota memory.Amount
}

func New(database *db.DB, storages *storage.Storages, platformAdmins []string, totalMemory memory.Amount) *Projects {
	return &Projects{database, storages, platformAdmins, totalMemory}
}

func (p *Projects) Get(ctx context.Context, user access.User, name string) (Project, error) {
	return get(ctx, p.database.Queries, user, name)
}

func get(ctx context.Context, queries *sqlc.Queries, user access.User, name string) (Project, error) {
	found, err := queries.GetProjectOfUser(ctx, sqlc.GetProjectOfUserParams{Name: name, UserID: user.ID})
	if errors.Is(err, db.ErrNotFound) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("read project %q: %w", name, err)
	}
	return Project{found.ID, found.Name, found.DisplayName, access.Role(found.Role), memory.Amount(found.MemoryQuotaMib)}, nil
}

func (p *Projects) Owned(ctx context.Context, user access.User, name string) (Project, error) {
	project, err := p.Get(ctx, user, name)
	if err == nil && project.Role != access.Owner {
		err = ErrOwnersOnly
	}
	return project, err
}

// The project, and what the user may do with what it holds.
func (p *Projects) Reach(ctx context.Context, user access.User, name string) (Project, access.Reach, error) {
	project, err := p.Get(ctx, user, name)
	if err != nil {
		return Project{}, access.Reach{}, err
	}
	principal := access.Principal{Kind: access.UserPrincipal, ID: user.ID}
	reach, err := access.ReachOf(ctx, p.database.Queries, project.ID, principal, project.Role)
	return project, reach, err
}

func (p *Projects) OfUser(ctx context.Context, user access.User) ([]Project, error) {
	rows, err := p.database.ListProjectsOfUser(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("list the projects of user %s: %w", user.ID, err)
	}
	projects := make([]Project, len(rows))
	for i, row := range rows {
		projects[i] = Project{row.ID, row.Name, row.DisplayName, access.Role(row.Role), memory.Amount(row.MemoryQuotaMib)}
	}
	return projects, nil
}

func (p *Projects) SetDisplayName(ctx context.Context, user access.User, name, displayName string) (Project, error) {
	project, err := p.Owned(ctx, user, name)
	if err != nil {
		return Project{}, err
	}
	if project.DisplayName, err = checkDisplayName(displayName); err != nil {
		return Project{}, err
	}
	err = p.database.SetDisplayName(ctx, sqlc.SetDisplayNameParams{ID: project.ID, DisplayName: project.DisplayName})
	if err != nil {
		return Project{}, fmt.Errorf("change the display name of project %q: %w", name, err)
	}
	return project, nil
}

// Runs an owner's change of the project, or of what it holds, in one transaction. Changes of one project wait for each
// other.
func (p *Projects) Change(ctx context.Context, user access.User, name string, change func(*sqlc.Queries, Project) error) error {
	return p.ChangeAsMember(ctx, user, name, func(queries *sqlc.Queries, project Project) error {
		if project.Role != access.Owner {
			return ErrOwnersOnly
		}
		return change(queries, project)
	})
}

func (p *Projects) ChangeAsMember(ctx context.Context, user access.User, name string, change func(*sqlc.Queries, Project) error) error {
	return p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		// Before the role is read: of two owners who remove each other at once, the second is no longer one.
		if err := queries.LockProject(ctx, name); err != nil {
			return fmt.Errorf("lock project %q: %w", name, err)
		}
		project, err := get(ctx, queries, user, name)
		if err != nil {
			return err
		}
		return change(queries, project)
	})
}

// The rule for the names of projects and of what they hold.
func CheckName(name string) error {
	if !validName.MatchString(name) {
		return ErrBadName
	}
	return nil
}

func checkDisplayName(displayName string) (string, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || utf8.RuneCountInString(displayName) > 80 || strings.ContainsFunc(displayName, unicode.IsControl) {
		return "", ErrBadDisplayName
	}
	return displayName, nil
}
