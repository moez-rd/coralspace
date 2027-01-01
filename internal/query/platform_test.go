//go:build cgo && duckdb_arrow

package query_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/duckdb/duckdb-go/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/api"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/dbtest"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/egress"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/query"
	"github.com/moez-rd/coralspace/internal/storage"
)

// What all tests log, as they run at once.
var logged struct {
	mu   sync.Mutex
	text bytes.Buffer
}

type logWriter struct{}

func (logWriter) Write(line []byte) (int, error) {
	logged.mu.Lock()
	defer logged.mu.Unlock()
	return logged.text.Write(line)
}

// A query is logged after its answer.
func waitForLog(query string) string {
	deadline := time.Now().Add(5 * time.Second)
	for len(logOf(query)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	return strings.Join(logOf(query), "")
}

func logOf(text string) []string {
	logged.mu.Lock()
	defer logged.mu.Unlock()
	var lines []string
	for line := range strings.Lines(logged.text.String()) {
		if strings.Contains(line, text) {
			lines = append(lines, line)
		}
	}
	return lines
}

// The catalog and the signing keys, as query reaches them in serve.
type platform struct {
	t        *testing.T
	database *db.DB
	tokens   *access.Tokens
	projects *project.Projects
	catalogs *catalog.Catalogs
	owner    access.User
	url      *url.URL
	// Changes what serve answers, and the storage.
	serve, storage atomic.Pointer[func(http.Handler) http.Handler]
	clock          atomic.Int64
	outside        *outside
	egressURL      *url.URL
	// Counts the requests.
	throughEgress atomic.Int64
}

func changed(t *testing.T, by *atomic.Pointer[func(http.Handler) http.Handler], handler http.Handler) *url.URL {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if change := by.Load(); change != nil {
			(*change)(handler).ServeHTTP(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

func startPlatform(t *testing.T) *platform {
	t.Helper()
	p := &platform{t: t}
	databaseURL := dbtest.New(t)
	endpoint, err := url.Parse(os.Getenv("CORALSPACE_TEST_S3_ENDPOINT"))
	if err != nil || endpoint.Host == "" {
		t.Skip("needs RustFS: run `just test-query`")
	}
	database, err := db.Open(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	sealer, err := db.NewSealer(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	p.outside = startOutside(t, endpoint)
	endpoint = changed(t, &p.storage, httputil.NewSingleHostReverseProxy(endpoint))
	guard := egress.NewGuard(nil, p.outside.resolve, p.outside.dial)
	storages, err := storage.Open(t.Context(), database, sealer, guard, storage.BuiltIn{
		Endpoint: endpoint, RunsEndpoint: endpoint, PublishedEndpoint: endpoint, Region: "us-east-1",
		AdminAccessKey: os.Getenv("CORALSPACE_TEST_S3_ACCESS_KEY"), AdminSecretKey: os.Getenv("CORALSPACE_TEST_S3_SECRET_KEY"),
	})
	if err != nil {
		t.Fatal(err)
	}
	ana := sqlc.SignInUserParams{Issuer: "https://login.example.test", Subject: "ana", Email: "ana@example.test", Name: "Ana"}
	id, err := database.SignInUser(t.Context(), ana)
	if err != nil {
		t.Fatal(err)
	}
	p.database, p.owner = database, access.User{ID: id, Email: ana.Email, Name: ana.Name}
	p.tokens = access.NewTokens(database, sealer, "https://coralspace.example.test", func() time.Time {
		return time.Now().Add(time.Duration(p.clock.Load()))
	})
	p.projects = project.New(database, storages, []string{ana.Email}, 1024*1024)
	p.catalogs = catalog.New(database, p.projects, storages)

	mux := http.NewServeMux()
	mux.Handle("/iceberg/", http.StripPrefix("/iceberg", p.catalogs.IcebergREST(p.tokens)))
	mux.Handle("/", api.Data(t.Context(), database, p.tokens, storages))
	p.url = changed(t, &p.serve, mux)
	p.startEgress(guard)
	return p
}

type lake struct {
	platform *platform
	name     string
	project  uuid.UUID
	catalog  query.Catalog
}

// Ana's project with one catalog, lake.
func (p *platform) project(name string) lake {
	p.t.Helper()
	if _, err := p.projects.Create(p.t.Context(), p.owner, project.NewProject{Name: name, OwnerEmail: p.owner.Email, MemoryQuota: "0"}); err != nil {
		p.t.Fatal(err)
	}
	created, err := p.database.GetProjectOfUser(p.t.Context(), sqlc.GetProjectOfUserParams{Name: name, UserID: p.owner.ID})
	if err != nil {
		p.t.Fatal(err)
	}
	l := lake{platform: p, name: name, project: created.ID}
	l.catalog = l.create("lake")
	return l
}

func (l lake) create(name string) query.Catalog {
	l.platform.t.Helper()
	return l.createOn(catalog.NewCatalog{Name: name})
}

func (l lake) createOn(wanted catalog.NewCatalog) query.Catalog {
	l.platform.t.Helper()
	if _, err := l.platform.catalogs.Create(l.platform.t.Context(), l.platform.owner, l.name, wanted); err != nil {
		l.platform.t.Fatal(err)
	}
	made, err := l.platform.database.GetCatalog(l.platform.t.Context(), sqlc.GetCatalogParams{ProjectID: l.project, Name: wanted.Name})
	if err != nil {
		l.platform.t.Fatal(err)
	}
	return query.Catalog{Name: wanted.Name, Warehouse: l.name + "/" + wanted.Name, Bucket: made.Bucket}
}

// Runs SQL that writes, as a service account does with a DuckDB of its own. The catalog is attached as lake.
func (l lake) write(statements ...string) {
	t := l.platform.t
	t.Helper()
	account, secret, err := l.platform.projects.CreateServiceAccount(t.Context(), l.platform.owner, l.name, "loader"+strings.ToLower(uuid.New().String()[:8]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := access.GiveGrant(t.Context(), l.platform.database.Queries, l.project, l.platform.owner,
		access.Principal{Kind: access.ServiceAccountPrincipal, ID: account.ID}, access.Object{Catalog: l.catalog.Name}, access.Write); err != nil {
		t.Fatal(err)
	}
	token, err := l.platform.tokens.IssueToServiceAccount(t.Context(), account.ID.String(), secret)
	if err != nil {
		t.Fatal(err)
	}
	connector, err := duckdb.NewConnector("?extension_directory="+url.QueryEscape(extensions(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	loader := sql.OpenDB(connector)
	defer func() { _ = loader.Close() }()
	for _, statement := range append([]string{
		"LOAD httpfs", "LOAD avro", "LOAD iceberg", "SET http_proxy = '" + l.platform.egressURL.Host + "'", "SET ca_cert_file = '" + caFile + "'",
		"CREATE SECRET catalog (TYPE iceberg, TOKEN '" + token + "')",
		"ATTACH '" + l.catalog.Warehouse + "' AS lake (TYPE iceberg, ENDPOINT '" + l.platform.url.JoinPath("iceberg").String() + "', SECRET catalog)",
	}, statements...) {
		if _, err := loader.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func extensions(t *testing.T) string {
	t.Helper()
	folder := os.Getenv("CORALSPACE_TEST_DUCKDB_EXTENSIONS")
	if folder == "" {
		t.Skip("needs DuckDB's extensions: run `just test-query`")
	}
	return folder
}

type queries struct {
	t    *testing.T
	url  string
	temp string
	stop func()
}

func (p *platform) settings() query.Settings {
	return query.Settings{
		CatalogURL: p.url.JoinPath("iceberg"), KeysURL: p.url.JoinPath(".well-known/jwks.json"),
		Egress: p.egressURL, CAFile: caFile, ExtensionsFolder: extensions(p.t), TempFolder: p.t.TempDir(),
		Memory: 1280, MemoryPerQuery: 512, TempSize: 1024,
	}
}

func startQueries(t *testing.T, settings query.Settings) queries {
	t.Helper()
	started, err := query.New(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(started.Handler())
	stop := sync.OnceFunc(func() {
		server.Close()
		started.Close()
	})
	t.Cleanup(stop)
	return queries{t, server.URL, settings.TempFolder, stop}
}

func (l lake) token(timeLimit time.Duration) string {
	l.platform.t.Helper()
	token, err := l.platform.tokens.IssueToQuery(l.platform.t.Context(), l.project, l.platform.owner.ID, timeLimit)
	if err != nil {
		l.platform.t.Fatal(err)
	}
	return token
}

type result struct {
	status int
	// The one in the trailer.
	late string
	// Why there are no rows, or not all.
	reason string
	rows   []string
	count  int64
	whole  bool
}

func (q queries) send(ctx context.Context, token string, body any) (*http.Response, error) {
	q.t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		q.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.url+"/query", bytes.NewReader(text))
	if err != nil {
		q.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}

func (l lake) request(sql string) query.Request {
	return query.Request{ID: uuid.New().String(), SQL: sql, TimeLimitSeconds: 60, Catalogs: []query.Catalog{l.catalog}}
}

func (q queries) ask(l lake, sql string) result {
	q.t.Helper()
	return q.askAs(l.token(time.Minute), l.request(sql))
}

const keptRows = 1000

func (q queries) askAs(token string, wanted query.Request) result {
	q.t.Helper()
	res, err := q.send(q.t.Context(), token, wanted)
	if err != nil {
		q.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		reason, err := io.ReadAll(res.Body)
		if err != nil {
			q.t.Fatal(err)
		}
		return result{status: res.StatusCode, reason: strings.TrimSpace(string(reason))}
	}
	got := result{status: res.StatusCode}
	reader, err := ipc.NewReader(res.Body)
	if err != nil {
		q.t.Fatal(err)
	}
	defer reader.Release()
	for reader.Next() {
		batch := reader.RecordBatch()
		for row := 0; row < int(batch.NumRows()) && len(got.rows) < keptRows; row++ {
			var values []string
			for _, column := range batch.Columns() {
				values = append(values, column.ValueStr(row))
			}
			got.rows = append(got.rows, strings.Join(values, "|"))
		}
		got.count += batch.NumRows()
	}
	if err := reader.Err(); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		q.t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		q.t.Fatal(err)
	}
	if got.reason, err = url.PathUnescape(res.Trailer.Get(query.ErrorTrailer)); err != nil {
		q.t.Fatal(err)
	}
	got.late = res.Trailer.Get(query.StatusTrailer)
	got.whole = got.reason == ""
	return got
}

func (r result) String() string {
	return fmt.Sprintf("%d %q, %d rows %q", r.status, r.reason, r.count, r.rows)
}

func (q queries) mustGive(l lake, sql string, want ...string) {
	q.t.Helper()
	if got := q.ask(l, sql); got.status != http.StatusOK || !got.whole || strings.Join(got.rows, "\n") != strings.Join(want, "\n") {
		q.t.Errorf("%s\n= %s\nwant %q", sql, got, want)
	}
}

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(logWriter{}, os.Stderr), nil)))
	var err error
	if caFile, err = trustedCA.save(); err != nil {
		panic(err)
	}
	for name, value := range map[string]string{"NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1", "SSL_CERT_FILE": caFile} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.Remove(caFile)
	os.Exit(code)
}
