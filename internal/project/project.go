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
)

var (
	// Also the answer to a user who is not a member, who must not learn that the project exists.
	ErrNotFound         = errors.New("there is no such project")
	ErrOwnersOnly       = errors.New("only owners change a project")
	ErrBadName          = errors.New("a name has 1 to 40 lowercase letters, digits and _, and starts with a letter")
	ErrNameTaken        = errors.New("another project has this name")
	ErrBadDisplayName   = errors.New("a display name has 1 to 80 characters, all on one line")
	ErrDisplayNameTaken = errors.New("another project has this display name")
)

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

type Projects struct {
	database *db.DB
	admins   []string
}

// A project as one of its members sees it.
type Project struct {
	ID          uuid.UUID
	Name        string
	DisplayName string
	Role        access.Role
}

func New(database *db.DB, platformAdmins []string) *Projects {
	return &Projects{database: database, admins: platformAdmins}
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
	return Project{found.ID, found.Name, found.DisplayName, access.Role(found.Role)}, nil
}

func (p *Projects) OfUser(ctx context.Context, user access.User) ([]Project, error) {
	rows, err := p.database.ListProjectsOfUser(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("list the projects of user %s: %w", user.ID, err)
	}
	projects := make([]Project, len(rows))
	for i, row := range rows {
		projects[i] = Project{row.ID, row.Name, row.DisplayName, access.Role(row.Role)}
	}
	return projects, nil
}

func (p *Projects) SetDisplayName(ctx context.Context, user access.User, name, displayName string) (Project, error) {
	project, err := p.Get(ctx, user, name)
	if err != nil {
		return Project{}, err
	}
	if project.Role != access.Owner {
		return Project{}, ErrOwnersOnly
	}
	if project.DisplayName, err = checkDisplayName(displayName); err != nil {
		return Project{}, err
	}
	err = p.database.SetDisplayName(ctx, sqlc.SetDisplayNameParams{ID: project.ID, DisplayName: project.DisplayName})
	if db.IsTaken(err, "projects_display_name") {
		return Project{}, ErrDisplayNameTaken
	}
	if err != nil {
		return Project{}, fmt.Errorf("change the display name of project %q: %w", name, err)
	}
	return project, nil
}

func checkDisplayName(displayName string) (string, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || utf8.RuneCountInString(displayName) > 80 || strings.ContainsFunc(displayName, unicode.IsControl) {
		return "", ErrBadDisplayName
	}
	return displayName, nil
}
