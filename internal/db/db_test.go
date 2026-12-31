package db_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/dbtest"
)

func open(t *testing.T, url string) {
	t.Helper()
	database, err := db.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
}

func refused(t *testing.T, url, reason string) {
	t.Helper()
	database, err := db.Open(t.Context(), url)
	if err == nil {
		database.Close()
		t.Fatal("opened")
	}
	if !strings.Contains(err.Error(), reason) {
		t.Errorf("error %q does not say %q", err, reason)
	}
}

func TestEmptyDatabaseGetsTheSchemaAndOpensAgain(t *testing.T) {
	url := dbtest.New(t)
	open(t, url)
	open(t, url)
}

func TestDatabaseWithAnotherSchemaIsRefused(t *testing.T) {
	url := dbtest.New(t)
	open(t, url)
	dbtest.Exec(t, url, "UPDATE coralspace_schema SET hash = 'older'")
	refused(t, url, "another schema (older,")
}

func TestDatabaseOfAnotherProgramIsRefusedAndLeftAlone(t *testing.T) {
	url := dbtest.New(t)
	dbtest.Exec(t, url, "CREATE SCHEMA shop; CREATE TABLE shop.orders (id int)")
	refused(t, url, `holds "orders"`)

	// Once the table is gone, the database is empty again only if the refusal left nothing behind.
	dbtest.Exec(t, url, "DROP TABLE shop.orders")
	open(t, url)
}

func TestExtensionDoesNotMakeADatabaseNotEmpty(t *testing.T) {
	url := dbtest.New(t)
	dbtest.Exec(t, url, "CREATE EXTENSION pg_stat_statements")
	open(t, url)
}

func TestManyStartingAtOnceApplyTheSchemaOnce(t *testing.T) {
	url := dbtest.New(t)
	var starts sync.WaitGroup
	for range 5 {
		starts.Go(func() {
			database, err := db.Open(t.Context(), url)
			if err != nil {
				t.Error(err)
				return
			}
			database.Close()
		})
	}
	starts.Wait()
}

func TestUnreachableDatabaseIsRefusedWithoutShowingItsPassword(t *testing.T) {
	_, err := db.Open(t.Context(), "postgres://coralspace:hunter2@127.0.0.1:1/coralspace")
	if err == nil {
		t.Fatal("opened")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error shows the password: %v", err)
	}
}
