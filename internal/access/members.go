package access

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrUnknownEmail  = errors.New("no user has this email; they must sign in once first")
	ErrAlreadyOwner  = errors.New("this user is already an owner")
	ErrAlreadyMember = errors.New("this user is already a member of the project")
	ErrNotMember     = errors.New("this user is not a member of the project")
	ErrLastOwner     = errors.New("this is the project's last owner; make another member an owner first")
)

type Role string

const (
	Owner  Role = "owner"
	Member Role = "member"
)

type ProjectMember struct {
	User
	Role    Role
	AddedAt time.Time
}

func UserByEmail(ctx context.Context, queries *sqlc.Queries, email string) (User, error) {
	user, err := queries.GetUserByEmail(ctx, email)
	if errors.Is(err, db.ErrNotFound) {
		return User{}, ErrUnknownEmail
	}
	if err != nil {
		return User{}, fmt.Errorf("find the user: %w", err)
	}
	return User(user), nil
}

func MakeOwner(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, user User) error {
	changed, err := queries.MakeOwner(ctx, sqlc.MakeOwnerParams{ProjectID: project, UserID: user.ID})
	if err != nil {
		return fmt.Errorf("save the owner: %w", err)
	}
	if changed == 0 {
		return ErrAlreadyOwner
	}
	return nil
}

// Of every project, by the project's id.
func Owners(ctx context.Context, queries *sqlc.Queries) (map[uuid.UUID][]User, error) {
	rows, err := queries.ListOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("list owners: %w", err)
	}
	owners := map[uuid.UUID][]User{}
	for _, row := range rows {
		owners[row.ProjectID] = append(owners[row.ProjectID], User{row.ID, row.Email, row.Name})
	}
	return owners, nil
}

func Members(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) ([]ProjectMember, error) {
	rows, err := queries.ListMembers(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	members := make([]ProjectMember, len(rows))
	for i, row := range rows {
		members[i] = ProjectMember{User{row.ID, row.Email, row.Name}, Role(row.Role), row.AddedAt}
	}
	return members, nil
}

func AddMember(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, email string, role Role) (ProjectMember, error) {
	user, err := UserByEmail(ctx, queries, email)
	if err != nil {
		return ProjectMember{}, err
	}
	addedAt, err := queries.AddMember(ctx, sqlc.AddMemberParams{ProjectID: project, UserID: user.ID, Role: string(role)})
	if errors.Is(err, db.ErrNotFound) {
		return ProjectMember{}, ErrAlreadyMember
	}
	if err != nil {
		return ProjectMember{}, fmt.Errorf("save the member: %w", err)
	}
	return ProjectMember{user, role, addedAt}, nil
}

// On an error the caller must roll back, here and in RemoveMember: the last owner is found after the change.
func ChangeRole(ctx context.Context, queries *sqlc.Queries, project, user uuid.UUID, role Role) (ProjectMember, error) {
	row, err := queries.ChangeRole(ctx, sqlc.ChangeRoleParams{ProjectID: project, UserID: user, Role: string(role)})
	if errors.Is(err, db.ErrNotFound) {
		return ProjectMember{}, ErrNotMember
	}
	if err != nil {
		return ProjectMember{}, fmt.Errorf("change the role: %w", err)
	}
	return ProjectMember{User{row.ID, row.Email, row.Name}, Role(row.Role), row.AddedAt}, keepsAnOwner(ctx, queries, project)
}

func RemoveMember(ctx context.Context, queries *sqlc.Queries, project, user uuid.UUID) error {
	removed, err := queries.RemoveMember(ctx, sqlc.RemoveMemberParams{ProjectID: project, UserID: user})
	if err != nil {
		return fmt.Errorf("remove the member: %w", err)
	}
	if removed == 0 {
		return ErrNotMember
	}
	err = queries.TakeGrantsOfPrincipal(ctx, sqlc.TakeGrantsOfPrincipalParams{
		ProjectID: project, PrincipalKind: string(UserPrincipal), PrincipalID: user,
	})
	if err != nil {
		return fmt.Errorf("take the member's grants: %w", err)
	}
	return keepsAnOwner(ctx, queries, project)
}

func keepsAnOwner(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) error {
	owned, err := queries.HasOwner(ctx, project)
	if err != nil {
		return fmt.Errorf("look for an owner: %w", err)
	}
	if !owned {
		return ErrLastOwner
	}
	return nil
}
