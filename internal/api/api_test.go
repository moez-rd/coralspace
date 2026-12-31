package api_test

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/moez-rd/coralspace/internal/api"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/dbtest"
)

const page = "<!doctype html><title>Coralspace</title>"

var builtConsole = fstest.MapFS{
	"index.html":           {Data: []byte(page)},
	"icon.svg":             {Data: []byte("<svg/>")},
	"assets/index-1a2b.js": {Data: []byte("start()")},
}

func serve(t *testing.T, console fs.FS) (url string, database *db.DB) {
	t.Helper()
	database, err := db.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	server := httptest.NewServer(api.Public(database, console))
	t.Cleanup(server.Close)
	return server.URL, database
}

type answer struct {
	status int
	header http.Header
	body   string
}

func request(t *testing.T, method, url string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{res.StatusCode, res.Header, string(body)}
}

func TestConsole(t *testing.T) {
	url, _ := serve(t, builtConsole)
	for name, test := range map[string]struct {
		method, path      string
		status            int
		body, contentType string
		cache             string
	}{
		"the root is the page":             {"GET", "/", 200, page, "text/html", "no-cache"},
		"a route of the app is the page":   {"GET", "/alpha/catalogs/lake", 200, page, "text/html", "no-cache"},
		"a folder is not listed":           {"GET", "/assets", 200, page, "text/html", "no-cache"},
		"a file is itself":                 {"GET", "/icon.svg", 200, "<svg/>", "image/svg+xml", "no-cache"},
		"an asset is kept by the browser":  {"GET", "/assets/index-1a2b.js", 200, "start()", "text/javascript", "public, max-age=31536000, immutable"},
		"an asset that is gone is 404":     {"GET", "/assets/index-old.js", 404, "404 page not found\n", "text/plain", ""},
		"HEAD has no body":                 {"HEAD", "/", 200, "", "text/html", "no-cache"},
		"it takes no writes":               {"POST", "/", 405, "method not allowed\n", "text/plain", ""},
		"a wrong API path is not the page": {"GET", "/api/nothing", 404, "404 page not found\n", "text/plain", ""},
		"a wrong catalog path neither":     {"GET", "/iceberg/v1/nothing", 404, "404 page not found\n", "text/plain", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := request(t, test.method, url+test.path)
			if got.status != test.status || got.body != test.body {
				t.Errorf("answer = %d %q, want %d %q", got.status, got.body, test.status, test.body)
			}
			if got := got.header.Get("Content-Type"); !strings.HasPrefix(got, test.contentType) {
				t.Errorf("content type = %q, want %q", got, test.contentType)
			}
			if got := got.header.Get("Cache-Control"); got != test.cache {
				t.Errorf("cache control = %q, want %q", got, test.cache)
			}
		})
	}
}

func TestBuildWithoutConsoleSaysSo(t *testing.T) {
	url, _ := serve(t, fstest.MapFS{".gitkeep": {}})
	got := request(t, "GET", url)
	if got.status != http.StatusNotFound || !strings.Contains(got.body, "just console build") {
		t.Errorf("answer = %d %q", got.status, got.body)
	}
}

func TestHealthFollowsTheDatabase(t *testing.T) {
	url, database := serve(t, builtConsole)
	if got := request(t, "GET", url+"/healthz"); got.status != http.StatusOK {
		t.Errorf("status = %d, want 200", got.status)
	}
	database.Close()
	if got := request(t, "GET", url+"/healthz"); got.status != http.StatusServiceUnavailable {
		t.Errorf("status without the database = %d, want 503", got.status)
	}
}
