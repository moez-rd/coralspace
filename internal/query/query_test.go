//go:build cgo && duckdb_arrow

package query_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/moez-rd/coralspace/internal/query"
)

func TestQueryReadsTheTablesOfItsProject(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT, status VARCHAR)",
		"INSERT INTO lake.raw.orders VALUES (1, 'paid'), (2, NULL), (3, 'open')")
	q := startQueries(t, p.settings())
	q.mustGive(sales, "SELECT status, id FROM lake.raw.orders ORDER BY id", "paid|1", "(null)|2", "open|3")
	q.mustGive(sales, "SELECT count(*) FROM lake.raw.orders WHERE id > 5", "0")
	q.mustGive(sales, "SELECT id FROM lake.raw.orders WHERE id > 5")

	archive := sales
	archive.catalog = sales.create("archive")
	archive.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.old (id BIGINT)", "INSERT INTO lake.raw.old VALUES (3)")
	both := sales.request("SELECT o.status FROM lake.raw.orders o JOIN archive.raw.old USING (id)")
	both.Catalogs = append(both.Catalogs, archive.catalog)
	if got := q.askAs(sales.token(time.Minute), both); strings.Join(got.rows, " ") != "open" {
		t.Errorf("a join of two catalogs = %s", got)
	}
}

func TestTableWithLargeRowGroupsIsReadInTheMemoryOfOneQuery(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders AS SELECT range AS id, md5(range::VARCHAR) AS note FROM range(5000000)")
	q := startQueries(t, p.settings())
	q.mustGive(sales, "SELECT count(*), max(note) FROM lake.raw.orders", "5000000|fffffe98d0963d27015c198262d97221")
}

func TestOneSelectIsAllThatRuns(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	sales.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.orders (id BIGINT)", "INSERT INTO lake.raw.orders VALUES (1)")
	q := startQueries(t, p.settings())
	for _, allowed := range []string{
		"SELECT 1;",
		"-- a comment\nSELECT 1",
		"WITH orders AS (SELECT 1 AS id) SELECT * FROM orders",
		"FROM lake.raw.orders",
		"SELECT 1 UNION ALL SELECT 2",
		"DESCRIBE lake.raw.orders",
		"DESCRIBE SELECT 1",
		"SHOW ALL TABLES",
		"SHOW TABLES FROM lake.raw",
		"SUMMARIZE lake.raw.orders",
		"VALUES (1), (2)",
		"SELECT 'DROP TABLE lake.raw.orders; SELECT 1'",
	} {
		if got := q.ask(sales, allowed); got.status != http.StatusOK || !got.whole || got.count == 0 {
			t.Errorf("%s = %s, want rows", allowed, got)
		}
	}
	for _, refused := range []string{
		"SELECT 1; SELECT 2",
		"CREATE TABLE memory.main.made (id INT); SELECT 1",
		"",
		"-- nothing",
		"EXPLAIN SELECT 1",
		"EXPLAIN ANALYZE SELECT 1",
		"PIVOT (SELECT 1 AS id, 'a' AS name) ON name",
		"SET threads = 1",
		"RESET threads",
		"PRAGMA version",
		"CALL duckdb_settings()",
		"ATTACH ':memory:' AS other",
		"DETACH lake",
		"USE lake.raw",
		"CREATE SECRET other (TYPE s3)",
		"COPY (SELECT 1) TO '/tmp/rows.csv'",
		"EXPORT DATABASE '/tmp/all'",
		"INSTALL spatial",
		"LOAD spatial",
		"CREATE TABLE lake.raw.made (id INT)",
		"CREATE TABLE made AS SELECT 1",
		"INSERT INTO lake.raw.orders VALUES (2)",
		"INSERT INTO lake.raw.orders VALUES (2) RETURNING id",
		"UPDATE lake.raw.orders SET id = 2",
		"DELETE FROM lake.raw.orders",
		"DROP TABLE lake.raw.orders",
		"PREPARE one AS SELECT 1",
		"EXECUTE one",
		"BEGIN",
		"CHECKPOINT",
		"VACUUM",
	} {
		if got := q.ask(sales, refused); got.status != http.StatusForbidden || !strings.Contains(got.reason, "only one SELECT is allowed") {
			t.Errorf("%s = %s, want it refused", refused, got)
		}
	}
	q.mustGive(sales, "FROM lake.raw.orders", "1")
}

func TestFaultOfTheSQLIsToldBeforeTheFirstRows(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	for sql, want := range map[string]string{
		"SELEC 1":                      "syntax error",
		"SELECT * FROM lake.raw.none":  "none",
		"SELECT none":                  "none",
		"SELECT 'x'::INTEGER":          "Could not convert",
		"SELECT error('said by hand')": "said by hand",
		"SELECT $1":                    "argument count",
	} {
		if got := q.ask(sales, sql); got.status != http.StatusBadRequest || !strings.Contains(got.reason, want) {
			t.Errorf("%s = %s, want %q", sql, got, want)
		}
	}
}

func TestFaultAfterTheFirstRowsIsATrailer(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	got := q.ask(sales, "SELECT CASE WHEN range = 9000000 THEN error('said late') ELSE range END FROM range(10000000)")
	if got.status != http.StatusOK || got.whole || got.count == 0 || got.count >= 10000000 || got.late != "400" || !strings.Contains(got.reason, "said late") {
		t.Errorf("answer = %d %q after %d rows", got.status, got.reason, got.count)
	}
}

func TestLongFaultAfterTheFirstRowsIsCut(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	got := q.ask(sales, "SELECT CASE WHEN range = 9000000 THEN error(repeat('é\n', 5000)) ELSE range END FROM range(10000000)")
	if got.late != "400" || !strings.Contains(got.reason, "é\né\n") || !strings.HasSuffix(got.reason, "…") {
		t.Errorf("answer = %d %q after %d rows", got.status, got.reason, got.count)
	}
}

func TestOnlyTheTokenOfAQueryOpens(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	valid := sales.token(time.Minute)
	parsed, err := jwt.ParseSigned(valid, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		t.Fatal(err)
	}
	var said map[string]any
	if err := parsed.UnsafeClaimsWithoutVerification(&said); err != nil {
		t.Fatal(err)
	}
	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(key any, algorithm jose.SignatureAlgorithm, id string) string {
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", id))
		if err != nil {
			t.Fatal(err)
		}
		token, err := jwt.Signed(signer).Claims(said).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	keyID := parsed.Headers[0].KeyID
	account, secret, err := p.projects.CreateServiceAccount(t.Context(), p.owner, "sales", "spark")
	if err != nil {
		t.Fatal(err)
	}
	ofAccount, err := p.tokens.IssueToServiceAccount(t.Context(), account.ID.String(), secret)
	if err != nil {
		t.Fatal(err)
	}
	ofRun, err := p.tokens.IssueToRun(t.Context(), sales.project, 1, account.ID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	header, rest, _ := strings.Cut(valid, ".")
	_, signature, _ := strings.Cut(rest, ".")
	for name, token := range map[string]string{
		"none":                         "",
		"no token":                     "secret",
		"another's signature":          sign(stranger, jose.RS256, keyID),
		"an unknown key":               sign(stranger, jose.RS256, uuid.New().String()),
		"no key's name":                sign(stranger, jose.RS256, ""),
		"a secret that is not one":     sign([]byte(strings.Repeat("k", 32)), jose.HS256, keyID),
		"other claims, same signature": header + "." + strings.Split(ofRun, ".")[1] + "." + signature,
		"expired":                      sales.token(-2 * time.Minute),
		"a service account's":          ofAccount,
		"a run's":                      ofRun,
	} {
		if got := q.askAs(token, sales.request("SELECT 1")); got.status != http.StatusUnauthorized || got.rows != nil {
			t.Errorf("%s = %s, want 401", name, got)
		}
	}
	if got := q.askAs(valid, sales.request("SELECT 1")); got.status != http.StatusOK {
		t.Errorf("the token of a query = %s", got)
	}
}

func TestTokenOfANewKeyIsTakenAtOnce(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	p.clock.Store(int64(-8 * 24 * time.Hour))
	sales.token(time.Minute)
	q := startQueries(t, p.settings())
	p.clock.Store(0)
	q.mustGive(sales, "SELECT 1", "1")
}

func TestQueryStartsWhileServeIsAway(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	away := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "away", http.StatusBadGateway) })
	}
	p.serve.Store(&away)
	q := startQueries(t, p.settings())
	token := sales.token(time.Minute)
	if got := q.askAs(token, sales.request("SELECT 1")); got.status != http.StatusInternalServerError {
		t.Errorf("without the keys = %s", got)
	}
	p.serve.Store(nil)
	q.mustGive(sales, "SELECT 1", "1")
}

func TestQueriesDoNotSeeEachOther(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales, finance := p.project("sales"), p.project("finance")
	finance.write("CREATE SCHEMA lake.raw", "CREATE TABLE lake.raw.salaries (id BIGINT)")
	q := startQueries(t, p.settings())
	q.mustGive(finance, "SELECT count(*) FROM lake.raw.salaries", "0")
	if got := q.ask(sales, "SELECT count(*) FROM lake.raw.salaries"); got.status != http.StatusBadRequest {
		t.Errorf("another project's table = %s", got)
	}
	stolen := sales.request("SELECT 1 FROM lake.raw.salaries")
	stolen.Catalogs = []query.Catalog{finance.catalog}
	if got := q.askAs(sales.token(time.Minute), stolen); got.status != http.StatusInternalServerError || strings.Contains(got.reason, "finance") {
		t.Errorf("another project's catalog = %s", got)
	}
	if line := waitForLog(stolen.ID); !strings.Contains(line, "attach the catalogs") {
		t.Errorf("the log does not say why: %q", line)
	}
}

func TestBusyAfterTenSeconds(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	settings := p.settings()
	settings.Memory = 640
	q := startQueries(t, settings)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	long, err := q.send(ctx, sales.token(time.Minute), sales.request("SELECT range FROM range(100000000000)"))
	if err != nil || long.StatusCode != http.StatusOK {
		t.Fatal(long, err)
	}
	defer func() { _ = long.Body.Close() }()

	started := time.Now()
	got := q.ask(sales, "SELECT 1")
	if waited := time.Since(started); got.status != http.StatusServiceUnavailable || !strings.Contains(got.reason, "every place for a query is taken") || waited < 9*time.Second || waited > 12*time.Second {
		t.Errorf("answer = %s after %s", got, waited)
	}

	waiting := make(chan result)
	go func() { waiting <- q.ask(sales, "SELECT 1") }()
	time.Sleep(200 * time.Millisecond)
	stop()
	started = time.Now()
	if got := <-waiting; got.status != http.StatusOK || time.Since(started) > 2*time.Second {
		t.Errorf("once there is a place = %s after %s", got, time.Since(started))
	}
}

func TestClosedConnectionEndsItsQueryWithinASecond(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	settings := p.settings()
	settings.Memory = 640
	q := startQueries(t, settings)
	for name, sql := range map[string]string{
		"while rows come":       "SELECT range FROM range(100000000000)",
		"before the first rows": "SELECT sum(a.range * b.range) FROM range(1000000) a, range(1000000) b WHERE (a.range + b.range) % 7 = 1",
	} {
		ctx, closeConnection := context.WithCancel(t.Context())
		wanted := sales.request(sql)
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			res, err := q.send(ctx, sales.token(time.Minute), wanted)
			if err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
			}
		}()
		time.Sleep(time.Second)
		closeConnection()
		closed := time.Now()
		<-gone
		line := waitForLog(wanted.ID)
		ended := time.Since(closed)
		if ended > time.Second || !strings.Contains(line, "outcome=cancelled") {
			t.Errorf("%s: ended after %s: %q", name, ended, line)
		}
		q.mustGive(sales, "SELECT 1", "1")
	}
}

func TestTimeLimitEndsAQuery(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	wanted := sales.request("SELECT sum(a.range * b.range) FROM range(1000000) a, range(1000000) b WHERE (a.range + b.range) % 7 = 1")
	wanted.TimeLimitSeconds = 1
	started := time.Now()
	if got := q.askAs(sales.token(time.Minute), wanted); got.status != http.StatusGatewayTimeout || !strings.Contains(got.reason, "time limit of 1s") || time.Since(started) > 3*time.Second {
		t.Errorf("before the first rows = %s after %s", got, time.Since(started))
	}
	wanted.SQL = "SELECT range FROM range(100000000000)"
	started = time.Now()
	got := q.askAs(sales.token(time.Minute), wanted)
	if got.status != http.StatusOK || got.whole || got.count == 0 || got.late != "504" || !strings.Contains(got.reason, "time limit of 1s") || time.Since(started) > 3*time.Second {
		t.Errorf("after the first rows = %d %q after %s", got.status, got.reason, time.Since(started))
	}
}

func TestLogTellsOfAQueryButNotItsSQL(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	for outcome, sql := range map[string]string{
		"succeeded": "SELECT 'Budi Santoso' FROM range(3)",
		"failed":    "SELECT 'Budi Santoso'::INTEGER",
		"refused":   "CREATE TABLE made AS SELECT 'Budi Santoso'",
	} {
		wanted := sales.request(sql)
		q.askAs(sales.token(time.Minute), wanted)
		line := waitForLog(wanted.ID)
		rows := "rows=0"
		if outcome == "succeeded" {
			rows = "rows=3"
		}
		for _, part := range []string{"principal=" + p.owner.ID.String(), "project=" + sales.project.String(), "duration=", rows, "outcome=" + outcome} {
			if !strings.Contains(line, part) {
				t.Errorf("the log lacks %s: %q", part, line)
			}
		}
	}
	if lines := logOf("Santoso"); len(lines) > 0 {
		t.Errorf("the log tells what was asked: %q", lines)
	}
}

func TestRequestThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	noTime := sales.request("SELECT 1")
	noTime.TimeLimitSeconds = 0
	for name, wanted := range map[string]struct {
		body   any
		status int
	}{
		"no object":     {"SELECT 1", http.StatusBadRequest},
		"no time limit": {noTime, http.StatusBadRequest},
		"too large":     {sales.request("SELECT '" + strings.Repeat("x", 1<<20) + "'"), http.StatusRequestEntityTooLarge},
	} {
		res, err := q.send(t.Context(), sales.token(time.Minute), wanted.body)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != wanted.status {
			t.Errorf("%s = %d, want %d", name, res.StatusCode, wanted.status)
		}
	}
}

func TestTemporaryFilesGoWithTheirQuery(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	settings := p.settings()
	settings.MemoryPerQuery, settings.TempSize = 256, 512
	left := settings.TempFolder + "/query-left"
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	q := startQueries(t, settings)
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file of an earlier start is still there: %v", err)
	}
	sorted := func(rows int) result {
		return q.ask(sales, fmt.Sprintf("SELECT count(*) FROM (SELECT md5(range::VARCHAR) AS a FROM range(%d) ORDER BY a OFFSET 1)", rows))
	}
	if got := sorted(8_000_000); got.status != http.StatusOK {
		t.Errorf("a sort larger than the memory = %s", got)
	}
	if got := sorted(60_000_000); got.status != http.StatusBadRequest || !strings.Contains(got.reason, "512.0 MiB") {
		t.Errorf("a sort larger than the temporary files = %s", got)
	}
	q.stop()
	if files, err := os.ReadDir(settings.TempFolder); err != nil || len(files) > 0 {
		t.Errorf("files are left: %v %v", files, err)
	}
}

func TestTooLittleMemoryForOneQueryIsRefusedAtTheStart(t *testing.T) {
	t.Parallel()
	settings := startPlatform(t).settings()
	settings.Memory = 600
	if _, err := query.New(t.Context(), settings); err == nil || !strings.Contains(err.Error(), "query.memory") {
		t.Errorf("error = %v", err)
	}
	settings = query.Settings{KeysURL: settings.KeysURL, ExtensionsFolder: t.TempDir(), TempFolder: t.TempDir(), Memory: 1280, MemoryPerQuery: 512, TempSize: 1024}
	if _, err := query.New(t.Context(), settings); err == nil || !strings.Contains(err.Error(), "httpfs") {
		t.Errorf("without DuckDB's extensions, error = %v", err)
	}
}
