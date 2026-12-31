package dbtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func New(t *testing.T) string {
	t.Helper()
	server := os.Getenv("CORALSPACE_TEST_DATABASE_URL")
	if server == "" {
		t.Skip("needs PostgreSQL: run `just test`, or set CORALSPACE_TEST_DATABASE_URL")
	}
	database, err := url.Parse(server)
	if err != nil {
		t.Fatalf("read CORALSPACE_TEST_DATABASE_URL: %v", err)
	}
	name := "test_" + strings.ToLower(rand.Text())
	database.Path = "/" + name

	Exec(t, server, "CREATE DATABASE "+name)
	t.Cleanup(func() { Exec(t, server, "DROP DATABASE "+name+" WITH (FORCE)") })
	return database.String()
}

func Exec(t *testing.T, url, sql string) {
	t.Helper()
	// Not the test's context, which has ended when cleanups run.
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("run %q: %v", sql, err)
	}
}
