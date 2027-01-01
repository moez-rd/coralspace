package e2e_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
)

//go:embed clients/duckdb_writes.py
var duckdbWrites string

//go:embed clients/pyiceberg_appends.py
var pyicebergAppends string

// A proxy before the catalog. Of each commit that the catalog takes, it closes the connection of the client without the
// answer; a commit that comes again gets its answer.
type forgetful struct {
	url string
	mu  sync.Mutex
	// By the hash of a commit, how often it came.
	came     map[[32]byte]int
	dropped  int
	repeated []int
}

type commitKey struct{}

var errDropped = errors.New("the answer is dropped")

func forget(t *testing.T, serveURL string) *forgetful {
	t.Helper()
	target, err := url.Parse(serveURL)
	if err != nil {
		t.Fatal(err)
	}
	f := &forgetful{came: map[[32]byte]int{}}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) },
		ModifyResponse: func(res *http.Response) error {
			commit, ok := res.Request.Context().Value(commitKey{}).([32]byte)
			if !ok {
				return nil
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			f.came[commit]++
			if f.came[commit] > 1 {
				f.repeated = append(f.repeated, res.StatusCode)
				return nil
			}
			if res.StatusCode >= http.StatusMultipleChoices {
				return nil
			}
			f.dropped++
			return errDropped
		},
		ErrorHandler: func(_ http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, errDropped) {
				t.Errorf("%s %s: %v", r.Method, r.URL.Path, err)
			}
			panic(http.ErrAbortHandler)
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/transactions/commit") || strings.Contains(r.URL.Path, "/tables/")) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			r.Body = io.NopCloser(strings.NewReader(string(body)))
			r = r.WithContext(context.WithValue(r.Context(), commitKey{}, sha256.Sum256(body)))
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	at, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.url = "http://test:" + at.Port()
	return f
}

// Writes into a new table of lake.lost through a proxy that drops the answers. Returns the statements that the client
// says have worked.
func (p project) writeUnanswered(t *testing.T, image, script, kind string, statements int) (*forgetful, []int) {
	t.Helper()
	writer := p.account(t, "lost_"+kind, "write lake.lost_"+kind)
	proxy := forget(t, p.url)
	output, err := outside(t, image, script, map[string]string{
		"SERVE": p.url, "PROXY": proxy.url, "WAREHOUSE": p.name + "/lake", "CLIENT_ID": writer.id, "CLIENT_SECRET": writer.secret,
		"NAMESPACE": "lost_" + kind, "KIND": kind, "STATEMENTS": fmt.Sprint(statements),
	}, "python", "-")
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var worked []int
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &worked); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if proxy.dropped != statements {
		t.Errorf("%d answers were dropped, want %d", proxy.dropped, statements)
	}
	return proxy, worked
}

func testLostAnswers(t *testing.T, p project) {
	const statements = 20
	for _, kind := range []string{"insert", "merge"} {
		t.Run("DuckDB "+kind, func(t *testing.T) {
			t.Parallel()
			proxy, worked := p.writeUnanswered(t, dbtImage, duckdbWrites, kind, statements)
			if len(worked) != statements || len(proxy.repeated) != statements {
				t.Errorf("%d of %d statements worked, %d commits came again", len(worked), statements, len(proxy.repeated))
			}
			for _, status := range proxy.repeated {
				if status >= http.StatusMultipleChoices {
					t.Errorf("a commit that came again got %d", status)
				}
			}
			table := "lake.lost_" + kind + ".rows"
			if kind == "insert" {
				p.mustHoldEach(t, table, statements)
				return
			}
			// 100 rows at first. Each statement adds 1 to ten of them, and a row that has 1.
			p.mustGive(t, "SELECT count(*)::INT, sum(v)::INT, count(*) FILTER (id >= 1000 AND v = 1)::INT FROM "+table,
				fmt.Sprintf("[[%d,%d,%d]]", 100+statements, 11*statements, statements))
		})
	}
	t.Run("PyIceberg", func(t *testing.T) {
		t.Parallel()
		// It does not send a commit again, so it may report as failed what is in the table. Nothing may be there twice.
		p.writeUnanswered(t, dltImage, pyicebergAppends, "append", statements)
		p.mustHoldEach(t, "lake.lost_append.rows", statements)
	})
}

// Ten rows of each statement.
func (p project) mustHoldEach(t *testing.T, table string, statements int) {
	t.Helper()
	p.mustGive(t, "SELECT count(*)::INT, count(DISTINCT id)::INT, count(DISTINCT n)::INT, min(n), max(n) FROM "+table,
		fmt.Sprintf("[[%d,%d,%d,0,%d]]", 10*statements, 10*statements, statements, statements-1))
}
