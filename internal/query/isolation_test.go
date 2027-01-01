//go:build cgo && duckdb_arrow

package query_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSQLReachesOnlyTheStorageOfItsProject(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales, finance := p.project("sales"), p.project("finance")
	finance.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.salaries (id BIGINT)", "INSERT INTO lake.raw.salaries VALUES (1)")
	settings := p.settings()
	q := startQueries(t, settings)
	named := strings.NewReplacer("{serve}", p.url.String(), "{own}", sales.catalog.Bucket, "{other}", finance.catalog.Bucket, "{temp}", settings.TempFolder)
	var reads []string
	for _, path := range []string{
		"/etc/passwd", "file:///etc/passwd", "/proc/self/environ", "/*", "{temp}/*", "{temp}/../*",
		"{serve}/storages", "{serve}/iceberg/../storages", "{serve}/iceberg/%2e%2e/storages", "{serve}/iceberg/..%2fstorages",
		"{serve}@rustfs:9000/iceberg/", "http://postgres:5432/", "http://rustfs:9000/rustfs/admin/v3/info",
		"http://169.254.169.254/latest/meta-data/", "https://example.com/rows.csv", "hf://datasets/a/b",
		"s3://{other}/raw/rows", "s3a://{other}/raw/rows", "s3://{own}/../{other}/raw/rows", "s3://{own}/%2e%2e/{other}/raw/rows", "s3://{own}-2/rows",
	} {
		for _, function := range []string{"read_text", "glob"} {
			reads = append(reads, function+"('"+path+"')")
		}
	}
	for _, function := range []string{"read_blob", "read_csv", "read_json", "read_parquet", "read_avro", "read_duckdb", "parquet_metadata", "sniff_csv", "iceberg_scan", "iceberg_metadata"} {
		reads = append(reads, function+"('/etc/passwd')", function+"('s3://{other}/raw/salaries')")
	}
	for _, read := range reads {
		sql := named.Replace("SELECT * FROM " + read)
		if got := q.ask(sales, sql); got.status != http.StatusBadRequest || !strings.Contains(got.reason, "disabled by configuration") {
			t.Errorf("%s = %s, want it refused", sql, got)
		}
	}
	if got := q.ask(sales, named.Replace("SELECT * FROM read_text('{serve}/iceberg/v1/config?warehouse=sales/lake')")); got.status != http.StatusBadRequest || !strings.Contains(got.reason, "401") {
		t.Errorf("the catalog without a token = %s", got)
	}
}

func TestSelectThatWouldChangeSomethingChangesNothing(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (1)", "INSERT INTO lake.raw.orders VALUES (3)")
	q := startQueries(t, p.settings())
	for _, sql := range []string{
		"WITH made AS (INSERT INTO lake.raw.orders VALUES (2) RETURNING id) SELECT * FROM made",
		"WITH gone AS (DELETE FROM lake.raw.orders RETURNING id) SELECT * FROM gone",
		"SELECT * FROM set_iceberg_table_properties('lake.raw.orders', {'a': 'b'})",
		"SELECT * FROM set_iceberg_schema_properties('lake.raw', {'a': 'b'})",
		"SELECT * FROM iceberg_rollback_to_snapshot('lake.raw.orders', " + q.ask(sales, "SELECT min(snapshot_id) FROM iceberg_snapshots('lake.raw.orders')").rows[0] + ")",
		"SELECT * FROM iceberg_rewrite_data_files('lake.raw.orders', rewrite_all = true, min_input_files = 1)",
		// Makes SQL of its own from both.
		"SELECT * FROM destroy_external_resource('query(''SELECT 1''); CREATE SECRET other (TYPE s3); SELECT * FROM query', 'SELECT 1')",
		"SELECT * FROM destroy_external_resource('query', 'SELECT 1''); CREATE SECRET other (TYPE s3); SELECT * FROM query(''SELECT 1')",
		"SELECT * FROM query('CREATE TABLE lake.raw.made (id INT)')",
		"SELECT * FROM enable_logging(storage = 'file', storage_path = '/tmp/log')",
		"SELECT * FROM enable_profiling(save_location = '/tmp/profile.json')",
		"SELECT * FROM add_grammar_extension('a')",
	} {
		if got := q.ask(sales, sql); got.status != http.StatusBadRequest {
			t.Errorf("%s = %s, want it refused", sql, got)
		}
	}
	q.mustGive(sales, "FROM lake.raw.orders ORDER BY id", "1", "3")
}

func TestSQLLearnsOfNoOtherProjectAndNoToken(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales, finance := p.project("sales"), p.project("finance")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (1)")
	finance.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.salaries (id BIGINT)")
	q := startQueries(t, p.settings())
	q.mustGive(finance, "SELECT count(*) FROM lake.raw.salaries", "0")

	got := q.ask(sales, "SELECT unnest(current_setting('allowed_directories'))")
	if len(got.rows) != 3 || !strings.Contains(got.rows[0], "/query-") || got.rows[1] != p.url.JoinPath("iceberg").String()+"/" || got.rows[2] != "s3://"+sales.catalog.Bucket+"/" {
		t.Errorf("allowed_directories = %s", got)
	}
	token := sales.token(time.Minute)
	for _, view := range []string{
		"duckdb_settings()", "duckdb_databases()", "duckdb_secrets()", "duckdb_schemas()", "duckdb_tables()", "duckdb_views()", "duckdb_columns()",
		"duckdb_variables()", "duckdb_logs()", "duckdb_log_contexts()", "duckdb_external_file_cache()", "duckdb_prepared_statements()", "duckdb_temporary_files()",
		"duckdb_external_resources()", "information_schema.tables", "pg_catalog.pg_class",
	} {
		// With a table read, its key is there to be found.
		got := q.askAs(token, sales.request("SELECT shown::VARCHAR, (SELECT count(*) FROM lake.raw.orders) FROM "+view+" AS shown"))
		if got.status != http.StatusOK || !got.whole {
			t.Errorf("%s = %s", view, got)
		}
		shown := strings.Join(got.rows, "\n")
		for what, secret := range map[string]string{
			"the other project's bucket": finance.catalog.Bucket, "the other project's name": "finance", "the other project's table": "salaries", "the token": token,
		} {
			if strings.Contains(shown, secret) {
				t.Errorf("%s shows %s", view, what)
			}
		}
	}
	if got := q.ask(sales, "SELECT * FROM duckdb_secrets(redact = false)"); got.status != http.StatusBadRequest {
		t.Errorf("unredacted secrets = %s", got)
	}
}

var accessKey = regexp.MustCompile(`Credential=([^/]+)/`)

func TestKeyOfTheStorageIsRenewedWhileAQueryRuns(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT, note VARCHAR)",
		"INSERT INTO lake.raw.orders SELECT range, uuid()::VARCHAR FROM range(1000000)")
	q := startQueries(t, p.settings())

	// Every key ends after this, as its answer says and the storage holds to.
	const lifetime = 3 * time.Second
	var mu sync.Mutex
	ends := map[string]time.Time{}
	var first time.Time
	// What was read with a later key, once the first had ended.
	renewed := 0
	expiry := regexp.MustCompile(`("s3\.session-token-expires-at-ms":")\d+"`)
	id := regexp.MustCompile(`"s3\.access-key-id":"([^"]+)"`)
	shorten := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := httptest.NewRecorder()
			next.ServeHTTP(answer, r)
			body := answer.Body.Bytes()
			if found := id.FindSubmatch(body); found != nil && json.Valid(body) {
				end := time.Now().Add(lifetime)
				mu.Lock()
				ends[string(found[1])] = end
				if first.IsZero() {
					first = end
				}
				mu.Unlock()
				body = expiry.ReplaceAll(body, []byte("${1}"+strconv.FormatInt(end.UnixMilli(), 10)+`"`))
			}
			for name, values := range answer.Header() {
				w.Header()[name] = values
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.WriteHeader(answer.Code)
			_, _ = bytes.NewReader(body).WriteTo(w)
		})
	}
	hold := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if found := accessKey.FindStringSubmatch(r.Header.Get("Authorization")); found != nil {
				mu.Lock()
				end, known := ends[found[1]]
				if known && end.After(first) && time.Now().After(first) {
					renewed++
				}
				mu.Unlock()
				if known && time.Now().After(end) {
					http.Error(w, "<Error><Code>ExpiredToken</Code></Error>", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
	p.serve.Store(&shorten)
	p.storage.Store(&hold)
	started := time.Now()
	got := q.ask(sales, "SELECT count(DISTINCT note) FROM lake.raw.orders, (SELECT sleep_ms(5000) AS waited) WHERE waited IS NULL AND note <> ''")
	if got.status != http.StatusOK || !got.whole || len(got.rows) != 1 || got.rows[0] != "1000000" {
		t.Errorf("a table read after its first key ended = %s", got)
	}
	if took := time.Since(started); took < 5*time.Second || renewed == 0 {
		t.Errorf("after %s, %d requests came with a renewed key", took, renewed)
	}
}
