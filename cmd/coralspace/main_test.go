package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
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
