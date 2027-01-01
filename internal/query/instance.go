//go:build cgo && duckdb_arrow

package query

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/moez-rd/coralspace/internal/memory"
)

// Each thread holds the columns it reads of a whole row group, and the row groups of Iceberg files are large. With less
// than this, a query runs out of memory where fewer threads would not.
const memoryPerThread memory.Amount = 512

// What the iceberg extension needs comes before it, since none loads another.
var extensions = []string{"httpfs", "avro", "iceberg"}

var errOnlySelect = errors.New("only one SELECT is allowed; DESCRIBE, SHOW, SUMMARIZE and VALUES count as one")

// A DuckDB of its own for one query. Two queries in one would share what each attaches, and the limit on memory.
type instance struct {
	connector *duckdb.Connector
	conn      driver.Conn
	temp      string
}

// Does all that does not depend on the query, as it takes longer than many queries do.
func open(ctx context.Context, settings Settings) (*instance, error) {
	temp, err := os.MkdirTemp(settings.TempFolder, "query-")
	if err != nil {
		return nil, fmt.Errorf("make a folder for temporary files: %w", err)
	}
	opened := &instance{temp: temp}
	if err := opened.start(ctx, settings); err != nil {
		return nil, errors.Join(fmt.Errorf("open DuckDB: %w", err), opened.close())
	}
	return opened, nil
}

func (i *instance) start(ctx context.Context, settings Settings) error {
	options := url.Values{
		"autoinstall_known_extensions": {"false"},
		"autoload_known_extensions":    {"false"},
		"allow_unsigned_extensions":    {"false"},
		"extension_directory":          {settings.ExtensionsFolder},
		"temp_directory":               {i.temp},
		"memory_limit":                 {mib(settings.MemoryPerQuery)},
		"threads":                      {strconv.Itoa(max(1, min(runtime.GOMAXPROCS(0), int(settings.MemoryPerQuery/memoryPerThread))))},
	}
	var err error
	if i.connector, err = duckdb.NewConnector("?"+options.Encode(), nil); err != nil {
		return err
	}
	if i.conn, err = i.connector.Connect(ctx); err != nil {
		return err
	}
	for _, extension := range extensions {
		if err := i.run(ctx, "LOAD "+extension); err != nil {
			return err
		}
	}
	return i.run(ctx,
		"SET allow_community_extensions = false",
		"SET allow_extension_repositories = 'forbidden'",
		"SET allow_persistent_secrets = false",
		"SET http_proxy = "+literal(settings.Egress.Host),
		"SET ca_cert_file = "+literal(settings.CAFile),
		// Or DuckDB may not read it either, once locked.
		"SET allowed_paths = ["+literal(settings.CAFile)+"]",
		"SET max_temp_directory_size = "+literal(mib(settings.TempSize)),
		// Or a TIMETZ loses its offset, a large UHUGEINT turns negative, and no one can tell a HUGEINT from a DECIMAL.
		"SET arrow_lossless_conversion = true",
	)
}

// Any SQL may run after this. Only what this query may reach is named here: SQL can read the settings.
func (i *instance) lock(ctx context.Context, catalogURL string, catalogs []Catalog) error {
	allowed := []string{literal(catalogURL + "/")}
	for _, catalog := range catalogs {
		allowed = append(allowed, literal("s3://"+catalog.Bucket+"/"))
	}
	return i.run(ctx,
		"SET allowed_directories = ["+strings.Join(allowed, ", ")+"]",
		"SET enable_external_access = false",
		"SET lock_configuration = true",
	)
}

// Parses the SQL without running it. To prepare it instead would run all its statements but the last.
func (i *instance) check(ctx context.Context, sql string) error {
	rows, err := i.conn.(driver.QueryerContext).QueryContext(ctx, "SELECT json_serialize_sql($1)::VARCHAR", []driver.NamedValue{{Ordinal: 1, Value: sql}})
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	row := make([]driver.Value, 1)
	if err := rows.Next(row); err != nil {
		return err
	}
	var parsed struct {
		Error      bool              `json:"error"`
		ErrorType  string            `json:"error_type"`
		Message    string            `json:"error_message"`
		Statements []json.RawMessage `json:"statements"`
	}
	text, _ := row[0].(string)
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return fmt.Errorf("read the parsed SQL: %w", err)
	}
	if parsed.Error && parsed.ErrorType != "not implemented" {
		return errors.New(parsed.Message)
	}
	if parsed.Error || len(parsed.Statements) != 1 {
		return errOnlySelect
	}
	return nil
}

func (i *instance) attach(ctx context.Context, catalogURL, token string, catalogs []Catalog) error {
	if err := i.run(ctx, "CREATE SECRET catalog (TYPE iceberg, TOKEN "+literal(token)+")"); err != nil {
		return err
	}
	for _, catalog := range catalogs {
		err := i.run(ctx, fmt.Sprintf("ATTACH %s AS %s (TYPE iceberg, READ_ONLY, ENDPOINT %s, SECRET catalog)",
			literal(catalog.Warehouse), identifier(catalog.Name), literal(catalogURL)))
		if err != nil {
			return fmt.Errorf("%s: %w", catalog.Name, err)
		}
	}
	return nil
}

func (i *instance) run(ctx context.Context, statements ...string) error {
	for _, statement := range statements {
		if _, err := i.conn.(driver.ExecerContext).ExecContext(ctx, statement, nil); err != nil {
			return err
		}
	}
	return nil
}

func (i *instance) close() error {
	var errs []error
	if i.conn != nil {
		errs = append(errs, i.conn.Close())
	}
	if i.connector != nil {
		errs = append(errs, i.connector.Close())
	}
	return errors.Join(append(errs, os.RemoveAll(i.temp))...)
}

func mib(amount memory.Amount) string { return fmt.Sprintf("%dMiB", amount) }

func literal(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

func identifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
