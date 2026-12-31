package db

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

//go:embed schema.sql
var schema string

func ensureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	sum := sha256.Sum256([]byte(schema))
	want := hex.EncodeToString(sum[:])

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := sqlc.New(tx)
		if err := queries.LockSchema(ctx); err != nil {
			return fmt.Errorf("lock schema: %w", err)
		}
		relations, err := queries.ListRelations(ctx)
		if err != nil {
			return fmt.Errorf("list tables: %w", err)
		}

		if len(relations) == 0 {
			if _, err := tx.Exec(ctx, schema); err != nil {
				return fmt.Errorf("apply schema: %w", err)
			}
			if err := queries.SetSchemaHash(ctx, want); err != nil {
				return fmt.Errorf("record schema: %w", err)
			}
			return nil
		}

		if !slices.Contains(relations, "coralspace_schema") {
			return fmt.Errorf("the database is not Coralspace's: it holds %q; give Coralspace an empty database",
				relations[0])
		}
		got, err := queries.GetSchemaHash(ctx)
		if err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		if got != want {
			return fmt.Errorf("the database has another schema (%.12s, this build needs %.12s), and there is no "+
				"migration between them; start over with an empty database", got, want)
		}
		return nil
	})
}
