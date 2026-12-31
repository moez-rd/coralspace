package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestFileSetsKeys(t *testing.T) {
	cfg, err := config.Load(write(t, "coralspace.yaml", "serve:\n  public_url: https://lake.example.test\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Serve.PublicURL.String(); got != "https://lake.example.test" {
		t.Errorf("public URL = %q", got)
	}
}

func TestEnvironmentVariableOverridesKey(t *testing.T) {
	path := write(t, "coralspace.yaml", "serve:\n  public_url: https://file.example.test\n")
	for name, test := range map[string]struct{ variable, value, want string }{
		"one key":      {"CORALSPACE_SERVE_PUBLIC_URL", "https://env.example.test", "https://env.example.test"},
		"a whole part": {"CORALSPACE_SERVE", "{public_url: https://env.example.test}", "https://env.example.test"},
		"empty":        {"CORALSPACE_SERVE_PUBLIC_URL", "", "https://file.example.test"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(test.variable, test.value)
			cfg, err := config.Load(path)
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
	if _, err := config.Load(write(t, "coralspace.yaml", "")); err != nil {
		t.Fatal(err)
	}
}

func TestWrongConfigurationIsRefusedNamingItsCause(t *testing.T) {
	const valid = "serve: {public_url: https://lake.example.test}\n"
	for name, test := range map[string]struct{ file, variable, want string }{
		"unknown key":      {file: valid + "sevre: {}\n", want: "sevre"},
		"secret in file":   {file: valid + "database_url: postgres://db\n", want: "database_url"},
		"missing key":      {file: "serve: {}\n", want: "serve.public_url"},
		"relative URL":     {file: "serve: {public_url: lake.example.test}\n", want: "lake.example.test"},
		"wrong variable":   {file: valid, variable: "ftp://lake.example.test", want: "CORALSPACE_SERVE_PUBLIC_URL"},
		"not YAML at all":  {file: "serve: [", want: "coralspace.yaml"},
		"part of one kind": {file: "serve: 8080\n", want: "8080"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CORALSPACE_SERVE_PUBLIC_URL", test.variable)
			_, err := config.Load(write(t, "coralspace.yaml", test.file))
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %q does not name %q", err, test.want)
			}
		})
	}
}

func TestMissingFileIsRefused(t *testing.T) {
	if _, err := config.Load(filepath.Join(t.TempDir(), "coralspace.yaml")); err == nil {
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
