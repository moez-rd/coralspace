package config_test

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/config"
)

func write(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	serve   = "serve: {public_url: https://lake.example.test, " + inside + "}\n"
	inside  = "internal_url: http://serve:8080, internal_subnets: [10.1.0.0/24], launch_subnet: 10.1.0.0/24, data_subnet: 10.1.0.0/24"
	oidc    = "oidc: {issuer: https://id.example.test, client_id: lake}\n"
	storage = "storage: {built_in: {endpoint: http://rustfs-data:9000, runs_endpoint: http://rustfs:9000, published_endpoint: https://s3.example.test}}\n"
	query   = "query: {url: http://query:8080}\n"
)

func TestFileSetsKeys(t *testing.T) {
	cfg, err := config.LoadServe(write(t, "coralspace.yaml", `
serve:
  public_url: https://lake.example.test
  internal_url: http://serve:8080
  session_lifetime: 30m
  internal_subnets: [10.1.0.0/24, 10.2.0.0/24]
  launch_subnet: 10.2.0.0/24
  data_subnet: 10.1.0.0/24
oidc:
  issuer: https://id.example.test/realms/lake
  internal_url: http://keycloak:8080/realms/lake
  client_id: lake
platform_admins: [ana@example.test]
storage:
  built_in:
    endpoint: http://rustfs-data:9000
    runs_endpoint: http://rustfs:9000
    published_endpoint: https://s3.example.test
    region: eu-west-1
query:
  url: http://query:8080
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Serve.PublicURL.String(); got != "https://lake.example.test" {
		t.Errorf("public URL = %q", got)
	}
	if got := cfg.Serve.InternalURL.String(); got != "http://serve:8080" {
		t.Errorf("internal URL = %q", got)
	}
	if got := cfg.Serve.SessionLifetime; got != 30*time.Minute {
		t.Errorf("session lifetime = %s", got)
	}
	if want := []netip.Prefix{netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.2.0.0/24")}; !slices.Equal(cfg.Serve.InternalSubnets, want) {
		t.Errorf("internal subnets = %s, want %s", cfg.Serve.InternalSubnets, want)
	}
	if got := cfg.Serve.LaunchSubnet; got != netip.MustParsePrefix("10.2.0.0/24") {
		t.Errorf("launch subnet = %s", got)
	}
	if got := cfg.Serve.DataSubnet; got != netip.MustParsePrefix("10.1.0.0/24") {
		t.Errorf("data subnet = %s", got)
	}
	if want := (config.OIDC{
		Issuer:      "https://id.example.test/realms/lake",
		InternalURL: "http://keycloak:8080/realms/lake",
		ClientID:    "lake",
	}); cfg.OIDC != want {
		t.Errorf("oidc = %+v, want %+v", cfg.OIDC, want)
	}
	if !slices.Equal(cfg.PlatformAdmins, []string{"ana@example.test"}) {
		t.Errorf("platform admins = %q", cfg.PlatformAdmins)
	}
	builtIn := cfg.Storage.BuiltIn
	if builtIn.Endpoint.String() != "http://rustfs-data:9000" || builtIn.RunsEndpoint.String() != "http://rustfs:9000" ||
		builtIn.PublishedEndpoint.String() != "https://s3.example.test" || builtIn.Region != "eu-west-1" {
		t.Errorf("built-in storage = %+v", builtIn)
	}
}

func TestSessionsLastTwelveHoursUnlessSet(t *testing.T) {
	cfg, err := config.LoadServe(write(t, "coralspace.yaml", serve+oidc+storage+query))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Serve.SessionLifetime; got != 12*time.Hour {
		t.Errorf("session lifetime = %s", got)
	}
}

func TestBuiltInStorageIsInUsEast1UnlessSet(t *testing.T) {
	cfg, err := config.LoadServe(write(t, "coralspace.yaml", serve+oidc+storage+query))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Storage.BuiltIn.Region; got != "us-east-1" {
		t.Errorf("region = %q", got)
	}
}

func TestEnvironmentVariableSetsAList(t *testing.T) {
	t.Setenv("CORALSPACE_PLATFORM_ADMINS", "[ana@example.test, budi@example.test]")
	cfg, err := config.LoadServe(write(t, "coralspace.yaml", serve+oidc+storage+query))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.PlatformAdmins, []string{"ana@example.test", "budi@example.test"}) {
		t.Errorf("platform admins = %q", cfg.PlatformAdmins)
	}
}

func TestEnvironmentVariableOverridesKey(t *testing.T) {
	path := write(t, "coralspace.yaml", "serve: {public_url: https://file.example.test, "+inside+"}\n"+oidc+storage+query)
	for name, test := range map[string]struct{ variable, value, want string }{
		"one key":      {"CORALSPACE_SERVE_PUBLIC_URL", "https://env.example.test", "https://env.example.test"},
		"a whole part": {"CORALSPACE_SERVE", "{public_url: https://env.example.test, " + inside + "}", "https://env.example.test"},
		"empty":        {"CORALSPACE_SERVE_PUBLIC_URL", "", "https://file.example.test"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(test.variable, test.value)
			cfg, err := config.LoadServe(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Serve.PublicURL.String(); got != test.want {
				t.Errorf("public URL = %q, want %q", got, test.want)
			}
		})
	}
}

func TestEnvironmentVariableSetsKeyTheFileLeavesOut(t *testing.T) {
	t.Setenv("CORALSPACE_SERVE_PUBLIC_URL", "https://env.example.test")
	if _, err := config.LoadServe(write(t, "coralspace.yaml", "serve: {"+inside+"}\n"+oidc+storage+query)); err != nil {
		t.Fatal(err)
	}
}

func TestWrongConfigurationIsRefusedNamingItsCause(t *testing.T) {
	const valid = serve + oidc + storage + query
	for name, test := range map[string]struct{ file, variable, want string }{
		"unknown key":      {file: valid + "sevre: {}\n", want: "sevre"},
		"secret in file":   {file: valid + "database_url: postgres://db\n", want: "database_url"},
		"client secret":    {file: serve + "oidc: {client_secret: hunter2}\n", want: "client_secret"},
		"no public URL":    {file: "serve: {}\n" + oidc, want: "serve.public_url"},
		"no issuer":        {file: serve + "oidc: {client_id: lake}\n", want: "oidc.issuer"},
		"no client id":     {file: serve + "oidc: {issuer: https://id.example.test}\n", want: "oidc.client_id"},
		"no internal URL":  {file: "serve: {public_url: https://lake.example.test}\n" + oidc + storage, want: "serve.internal_url"},
		"no subnets":       {file: strings.Replace(valid, "internal_subnets: [10.1.0.0/24], ", "", 1), want: "serve.internal_subnets"},
		"no launch subnet": {file: strings.Replace(valid, ", launch_subnet: 10.1.0.0/24", "", 1), want: "serve.launch_subnet"},
		"no data subnet":   {file: strings.Replace(valid, ", data_subnet: 10.1.0.0/24", "", 1), want: "serve.data_subnet"},
		"no query":         {file: serve + oidc + storage, want: "query.url"},
		"no query time":    {file: strings.Replace(valid, "query: {", "query: {time_limit: 0s, ", 1), want: "query.time_limit"},
		"a day's query":    {file: strings.Replace(valid, "query: {", "query: {time_limit: 24h, ", 1), want: "query.time_limit"},
		"no query at once": {file: strings.Replace(valid, "query: {", "query: {queries_per_principal: 0, ", 1), want: "query.queries_per_principal"},
		"none per project": {file: strings.Replace(valid, "query: {", "query: {queries_per_project: 0, ", 1), want: "query.queries_per_project"},
		"no subnet":        {file: "serve: {public_url: https://lake.example.test, internal_subnets: [10.1.0.0]}\n", want: "10.1.0.0"},
		"no lifetime":      {file: strings.Replace(valid, "serve: {", "serve: {session_lifetime: 0s, ", 1), want: "serve.session_lifetime"},
		"no storage":       {file: serve + oidc, want: "storage.built_in.endpoint"},
		"no URL for runs":  {file: strings.Replace(valid, "runs_endpoint: http://rustfs:9000, ", "", 1), want: "storage.built_in.runs_endpoint"},
		"no published URL": {file: strings.Replace(valid, ", published_endpoint: https://s3.example.test", "", 1), want: "storage.built_in.published_endpoint"},
		"no region":        {file: strings.Replace(valid, "built_in: {", "built_in: {region: '', ", 1), want: "storage.built_in.region"},
		"admin key":        {file: strings.Replace(valid, "built_in: {", "built_in: {admin_secret_key: hunter2, ", 1), want: "admin_secret_key"},
		"relative URL":     {file: "serve: {public_url: lake.example.test}\n", want: "lake.example.test"},
		"wrong variable":   {file: valid, variable: "ftp://lake.example.test", want: "CORALSPACE_SERVE_PUBLIC_URL"},
		"not YAML at all":  {file: "serve: [", want: "coralspace.yaml"},
		"part of one kind": {file: "serve: 8080\n", want: "8080"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CORALSPACE_SERVE_PUBLIC_URL", test.variable)
			_, err := config.LoadServe(write(t, "coralspace.yaml", test.file))
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %q does not name %q", err, test.want)
			}
		})
	}
}

const launcher = "launcher: {name: coralspace, serve_url: http://serve:8081, networks: [coralspace_runs], run_subnets: 10.3.0.0/20}\n"

func TestLauncherNeedsOnlyItsOwnPart(t *testing.T) {
	cfg, err := config.LoadLauncher(write(t, "coralspace.yaml", launcher))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Launcher; got.MaxMemory != "8 GiB" || got.TotalMemory != "8 GiB" || got.MaxCPUs != 2 || got.MaxProcesses != 512 || len(got.Images) != 0 {
		t.Errorf("unless set, launcher = %+v", got)
	}
}

func TestWrongLauncherIsRefusedNamingItsCause(t *testing.T) {
	for name, test := range map[string]struct{ old, new, want string }{
		"no name":      {"name: coralspace, ", "", "launcher.name"},
		"a wrong name": {"name: coralspace", "name: a/b", "launcher.name"},
		"no serve":     {"serve_url: http://serve:8081, ", "", "launcher.serve_url"},
		"no networks":  {"networks: [coralspace_runs], ", "", "launcher.networks"},
		"no subnets":   {", run_subnets: 10.3.0.0/20", "", "launcher.run_subnets"},
		"no CPU":       {"name:", "max_cpus: 0, name:", "launcher.max_cpus"},
		"no processes": {"name:", "max_processes: 0, name:", "launcher.max_processes"},
		"the token":    {"name:", "token: hunter2, name:", "token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.LoadLauncher(write(t, "coralspace.yaml", strings.Replace(launcher, test.old, test.new, 1)))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want one that names %s", err, test.want)
			}
		})
	}
}

func TestQueryNeedsOnlyItsOwnPart(t *testing.T) {
	const (
		serve   = "serve: {internal_url: http://serve:8080}\n"
		storage = "storage: {built_in: {endpoint: http://rustfs-data:9000}}\n"
		query   = serve + storage + "query: {serve_url: http://serve:8082, egress_url: http://egress:3128}\n"
	)
	cfg, err := config.LoadQuery(write(t, "coralspace.yaml", query))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Query{
		ServeURL: cfg.Query.ServeURL, EgressURL: cfg.Query.EgressURL, Memory: "4 GiB", MemoryPerQuery: "1 GiB", TempSize: "1 GiB",
		TimeLimit: 2 * time.Minute, QueriesPerPrincipal: 2, QueriesPerProject: 2,
	}
	if cfg.Query != want {
		t.Errorf("unless set, query = %+v", cfg.Query)
	}
	for key, file := range map[string]string{
		"serve.internal_url":        strings.Replace(query, serve, "", 1),
		"query.serve_url":           strings.Replace(query, "serve_url: http://serve:8082, ", "", 1),
		"query.egress_url":          strings.Replace(query, ", egress_url: http://egress:3128", "", 1),
		"storage.built_in.endpoint": strings.Replace(query, storage, "", 1),
	} {
		if _, err := config.LoadQuery(write(t, "coralspace.yaml", file)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("error = %v, want one that names %s", err, key)
		}
	}
}

func TestEgressNeedsOnlyItsOwnPart(t *testing.T) {
	const egress = "serve: {internal_subnets: [10.1.0.0/24], data_subnet: 10.1.0.0/24}\negress: {serve_url: http://serve:8082}\n"
	if _, err := config.LoadEgress(write(t, "coralspace.yaml", egress)); err != nil {
		t.Fatal(err)
	}
	for key, left := range map[string]string{
		"serve.internal_subnets": "internal_subnets: [10.1.0.0/24], ",
		"serve.data_subnet":      ", data_subnet: 10.1.0.0/24",
		"egress.serve_url":       "serve_url: http://serve:8082",
	} {
		if _, err := config.LoadEgress(write(t, "coralspace.yaml", strings.Replace(egress, left, "", 1))); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("error = %v, want one that names %s", err, key)
		}
	}
}

func TestMissingFileIsRefused(t *testing.T) {
	if _, err := config.LoadServe(filepath.Join(t.TempDir(), "coralspace.yaml")); err == nil {
		t.Fatal("accepted")
	}
}

func TestSecretComesFromTheEnvironmentOrAFile(t *testing.T) {
	const name = "CORALSPACE_DATABASE_URL"
	secretFile := write(t, "secret", "from-file\n")
	for test, c := range map[string]struct{ value, file, want string }{
		"environment": {value: "from-env", want: "from-env"},
		"file":        {file: secretFile, want: "from-file"},
	} {
		t.Run(test, func(t *testing.T) {
			t.Setenv(name, c.value)
			t.Setenv(name+"_FILE", c.file)
			got, err := config.Secret(name)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("secret = %q, want %q", got, c.want)
			}
		})
	}
	for test, c := range map[string]struct{ value, file string }{
		"neither":      {},
		"both":         {value: "from-env", file: secretFile},
		"empty file":   {file: write(t, "empty", "\n")},
		"missing file": {file: filepath.Join(t.TempDir(), "none")},
	} {
		t.Run(test+" is refused", func(t *testing.T) {
			t.Setenv(name, c.value)
			t.Setenv(name+"_FILE", c.file)
			if _, err := config.Secret(name); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("error = %v, want one that names %s", err, name)
			}
		})
	}
}
