package access

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrUnknownEmail = errors.New("no user has this email; they must sign in once first")
	ErrAlreadyOwner = errors.New("this user is already an owner")
)

type Role string

const (
	Owner  Role = "owner"
	Member Role = "member"
)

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
