package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/tool"
)

func TestHealthExitsZeroOnlyOn200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthy":
		case "/moved":
			http.Redirect(w, r, "/healthy", http.StatusFound)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(server.Close)

	for url, want := range map[string]int{
		server.URL + "/healthy":     0,
		server.URL + "/moved":       1,
		server.URL + "/empty":       1,
		server.URL + "/unhealthy":   1,
		"http://127.0.0.1:1/closed": 1,
		"not a url":                 1,
	} {
		if got := run([]string{"health", url}, t.Output()); got != want {
			t.Errorf("health %s = %d, want %d", url, got, want)
		}
	}
}

func TestWrongUseExitsTwo(t *testing.T) {
	for _, args := range [][]string{{}, {"unknown"}, {"health"}, {"serve", "extra"}, {"serve", "-unknown"}, {"openapi"}} {
		if got := run(args, t.Output()); got != 2 {
			t.Errorf("coralspace %v = %d, want 2", args, got)
		}
	}
}

func TestServeSaysWhyItDoesNotStart(t *testing.T) {
	var stderr strings.Builder
	missing := filepath.Join(t.TempDir(), "coralspace.yaml")
	if got := run([]string{"serve", "-config", missing}, &stderr); got != 1 {
		t.Errorf("exit code = %d, want 1", got)
	}
	if !strings.Contains(stderr.String(), "read configuration") {
		t.Errorf("log = %q", stderr.String())
	}
}

func TestDltAndDbtAreOnInTheShippedConfiguration(t *testing.T) {
	t.Setenv("CORALSPACE_OIDC_ISSUER", "https://id.example.test")
	t.Setenv("CORALSPACE_OIDC_CLIENT_ID", "lake")
	t.Setenv("CORALSPACE_SERVE_INTERNAL_SUBNETS", "[10.1.0.0/24]")
	cfg, err := config.Load("../../deploy/compose/coralspace.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := readTools(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, kind := range map[string]tool.Kind{"dlt": tool.Ingestion, "dbt": tool.Transformation} {
		if _, ok := tools.Get(kind, name); !ok {
			t.Errorf("no %s", name)
		}
	}
	for i := range cfg.Tools {
		cfg.Tools[i].Enabled = new(false)
	}
	tools, err = readTools(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if left := tools.List(); len(left) != 0 {
		t.Errorf("tools that are off = %+v", left)
	}
}
