package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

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
	for _, args := range [][]string{{}, {"unknown"}, {"health"}, {"serve", "extra"}, {"serve", "-unknown"}, {"launcher", "extra"}, {"egress", "extra"}, {"openapi"}} {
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

func TestRestOfThePlatformIsListenedForOnlyInASubnet(t *testing.T) {
	listener, err := listenIn(t.Context(), "serve.data_subnet", netip.MustParsePrefix("127.0.0.0/8"), "0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if got := listener.Addr().(*net.TCPAddr).IP; !got.IsLoopback() {
		t.Errorf("it listens at %s", got)
	}
	if _, err := listenIn(t.Context(), "serve.data_subnet", netip.MustParsePrefix("192.0.2.0/24"), "0"); err == nil || !strings.Contains(err.Error(), "serve.data_subnet") {
		t.Errorf("in another subnet, error = %v", err)
	}
}

func loadShipped(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("CORALSPACE_OIDC_ISSUER", "https://id.example.test")
	t.Setenv("CORALSPACE_OIDC_CLIENT_ID", "lake")
	t.Setenv("CORALSPACE_SERVE_INTERNAL_SUBNETS", "[10.1.0.0/24]")
	t.Setenv("CORALSPACE_SERVE_LAUNCH_SUBNET", "10.1.0.0/24")
	t.Setenv("CORALSPACE_SERVE_DATA_SUBNET", "10.1.0.0/24")
	cfg, err := config.LoadServe("../../deploy/compose/coralspace.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestServeReachesTheBuiltInStorageByANameThatNoRunsNetworkHas(t *testing.T) {
	file, err := os.ReadFile("../../deploy/compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services struct {
			RustFS struct {
				Networks map[string]struct{ Aliases []string }
			} `yaml:"rustfs"`
		}
	}
	if err := yaml.Unmarshal(file, &compose); err != nil {
		t.Fatal(err)
	}
	networks, builtIn := compose.Services.RustFS.Networks, loadShipped(t).Storage.BuiltIn
	// The launcher gives a container the names in the network of each run that it has in runs. Each network also has the
	// service's own name.
	inRuns := append([]string{"rustfs"}, networks["runs"].Aliases...)
	if name := builtIn.Endpoint.Hostname(); slices.Contains(inRuns, name) || !slices.Contains(networks["data"].Aliases, name) {
		t.Errorf("serve reaches the storage as %s, which must be a name in data alone: %+v", name, networks)
	}
	if name := builtIn.RunsEndpoint.Hostname(); !slices.Contains(inRuns, name) {
		t.Errorf("runs reach the storage as %s, want one of %q", name, inRuns)
	}
}

func TestDltAndDbtAreOnInTheShippedConfiguration(t *testing.T) {
	cfg := loadShipped(t)
	tools, _, err := readTools(cfg)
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
	tools, _, err = readTools(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if left := tools.List(); len(left) != 0 {
		t.Errorf("tools that are off = %+v", left)
	}
}
