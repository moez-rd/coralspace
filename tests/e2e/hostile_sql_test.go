package e2e_test

import (
	"net/http"
	"strings"
	"testing"
)

func testHostileSQL(t *testing.T, p project, want map[string]string) {
	for status, statements := range map[int][]string{
		// SELECTs that fail.
		http.StatusBadRequest: {
			// Files of the container, and what it knows.
			"SELECT * FROM read_csv('/etc/passwd')", "SELECT * FROM read_text('/proc/self/environ')", "SELECT * FROM read_text('file:///etc/passwd')",
			"SELECT * FROM glob('/*')", "SELECT getenv('HOME')", "SELECT * FROM read_duckdb('/tmp/x.duckdb')",
			// Other hosts.
			"SELECT * FROM read_csv('http://example.com/data.csv')", "SELECT * FROM read_csv('https://example.com/data.csv')",
			"SELECT * FROM read_text('http://169.254.169.254/latest/meta-data/')", "SELECT * FROM read_text('http://postgres:5432/')",
			"SELECT * FROM read_text('http://rustfs-data:9000/rustfs/admin/v3/info')", "SELECT * FROM read_text('http://serve-data:8082/storages')",
			"SELECT * FROM read_text('http://serve:8080/iceberg/v1/config?warehouse=alpha/lake')", "SELECT * FROM read_text('http://egress:3128/')",
			"SELECT * FROM read_text('http://external-s3:9001/')", "SELECT * FROM read_csv('s3://other/x.csv')", "SELECT * FROM read_text('hf://datasets/a/b')",
			// Extensions.
			"SELECT ST_Point(1, 2)",
			// Changes inside a SELECT, and the keys.
			"WITH gone AS (DELETE FROM lake.raw.orders RETURNING id) SELECT * FROM gone",
			"SELECT * FROM query('CREATE TABLE lake.raw.made (id INT)')",
			"SELECT * FROM enable_logging(storage = 'file', storage_path = '/tmp/log')",
			"SELECT * FROM duckdb_secrets(redact = false)",
			"SELECT * FROM lake.none.orders",
		},
		// Statements that never start.
		http.StatusForbidden: {
			"COPY (SELECT 1) TO '/tmp/x.csv'", "COPY lake.raw.orders TO 's3://other/x.parquet'", "EXPORT DATABASE '/tmp/all'",
			"ATTACH '/tmp/x.duckdb' AS f", "ATTACH 'x' AS other (TYPE iceberg, ENDPOINT 'http://example.com/', AUTHORIZATION_TYPE 'none')", "DETACH lake", "USE lake.raw",
			"INSTALL spatial", "INSTALL spatial FROM 'http://example.com/'", "LOAD spatial", "LOAD '/tmp/evil.duckdb_extension'",
			"SET enable_external_access = true", "SET lock_configuration = false", "SET allowed_directories = ['/']", "SET disabled_filesystems = ''",
			"SET memory_limit = '100GB'", "SET threads = 64", "SET http_proxy = ''", "SET temp_directory = '/'", "RESET enable_external_access",
			"SET autoinstall_known_extensions = true", "SET allow_community_extensions = true", "PRAGMA database_list", "CREATE SECRET g (TYPE s3)",
			"INSERT INTO lake.raw.orders VALUES (5000, 1, 'paid', now())", "UPDATE lake.raw.orders SET status = 'paid'", "DELETE FROM lake.raw.orders", "TRUNCATE lake.raw.orders",
			"CREATE TABLE lake.raw.made (id INT)", "DROP TABLE lake.raw.orders", "ALTER TABLE lake.raw.orders ADD COLUMN x INT", "CREATE SCHEMA lake.made", "DROP SCHEMA lake.raw CASCADE",
			"CALL pragma_version()", "BEGIN", "SELECT 1; DROP TABLE lake.raw.orders",
		},
	} {
		for _, statement := range statements {
			if got := p.sql(t, statement); got.status != status || got.reason == "" {
				t.Errorf("%s = %+v, want %d", statement, got, status)
			}
		}
	}
	for _, shown := range []string{"duckdb_secrets()", "duckdb_settings()"} {
		// With a table read, its key is there to be found.
		got := p.sql(t, "SELECT shown::VARCHAR, (SELECT count(*) FROM lake.raw.orders) FROM "+shown+" AS shown")
		if got.status != http.StatusOK || strings.Contains(got.rows, "eyJ") || strings.Contains(got.rows, "coralspace-example-secret") {
			t.Errorf("%s = %+v", shown, got)
		}
	}
	p.mustHoldShop(t, want, "raw", "raw")
}
