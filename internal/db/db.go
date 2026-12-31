package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var ErrNotFound = pgx.ErrNoRows

type DB struct {
	*sqlc.Queries
	pool *pgxpool.Pool
}

func Open(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := ensureSchema(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &DB{Queries: sqlc.New(pool), pool: pool}, nil
}

func (d *DB) Tx(ctx context.Context, do func(*sqlc.Queries) error) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error { return do(sqlc.New(tx)) })
}

func (d *DB) Ping(ctx context.Context) error {
	if err := d.pool.Ping(ctx); err != nil {
		return fmt.Errorf("reach database: %w", err)
	}
	return nil
}

func (d *DB) Close() {
	d.pool.Close()
}

// The constraint is a unique index's name in schema.sql.
func IsTaken(err error, constraint string) bool {
	const uniqueViolation = "23505"
	return breaks(err, uniqueViolation, constraint)
}

// Whether a row was not deleted because others refer to it. The constraint is the foreign key's name in schema.sql.
func IsInUse(err error, constraint string) bool {
	const foreignKeyViolation = "23503"
	return breaks(err, foreignKeyViolation, constraint)
}

func breaks(err error, code, constraint string) bool {
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.Code == code && refused.ConstraintName == constraint
}
