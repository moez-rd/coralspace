package project

import (
	"context"
	"fmt"
	"strings"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

// Why something that the project holds is not deleted.
type UsedError struct {
	// Each with its kind, such as "ingestion shop" or "run 12".
	By []string
	// What to do before the delete.
	First string
}

func (e *UsedError) Error() string {
	return "in use by " + strings.Join(e.By, ", ") + "; " + e.First + " first"
}

// For a connection, a service account, or what runs run. Call it inside Change, which keeps new uses out until the
// transaction ends.
func MustBeUnused(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID) error {
	targets, err := queries.ListTargetsUsing(ctx, sqlc.ListTargetsUsingParams{ProjectID: project, ID: id})
	if err != nil {
		return fmt.Errorf("list what uses %s: %w", id, err)
	}
	if len(targets) > 0 {
		used := &UsedError{First: "change or delete what uses it"}
		for _, target := range targets {
			used.By = append(used.By, target.Kind+" "+target.Name)
		}
		return used
	}
	runs, err := queries.ListActiveRunsUsing(ctx, sqlc.ListActiveRunsUsingParams{ProjectID: project, ID: id})
	if err != nil {
		return fmt.Errorf("list the runs that use %s: %w", id, err)
	}
	if len(runs) > 0 {
		used := &UsedError{First: "cancel it or wait for its end"}
		for _, run := range runs {
			used.By = append(used.By, fmt.Sprintf("run %d", run))
		}
		return used
	}
	return nil
}
