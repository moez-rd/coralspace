package project

import (
	"context"
	"fmt"
	"strings"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

// Why a connection or a service account is not deleted.
type UsedError struct {
	// Each with its kind, such as "ingestion shop".
	By []string
}

func (e *UsedError) Error() string {
	return "in use by " + strings.Join(e.By, ", ") + "; change or delete what uses it first"
}

// Call it inside Change, which keeps new uses out until the transaction ends.
func MustBeUnused(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID) error {
	targets, err := queries.ListTargetsUsing(ctx, sqlc.ListTargetsUsingParams{ProjectID: project, ID: id})
	if err != nil {
		return fmt.Errorf("list what uses %s: %w", id, err)
	}
	if len(targets) == 0 {
		return nil
	}
	used := &UsedError{}
	for _, target := range targets {
		used.By = append(used.By, target.Kind+" "+target.Name)
	}
	return used
}
