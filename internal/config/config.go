package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	prefix = "CORALSPACE"
	// A token's key stays published for little more than this.
	longestQuery = 12 * time.Hour
)

var validName = regexp.MustCompile(`^[a-z0-9_-]+$`)

type Config struct {
	Serve          Serve    `yaml:"serve"`
	OIDC           OIDC     `yaml:"oidc"`
	PlatformAdmins []string `yaml:"platform_admins"`
	Storage        Storage  `yaml:"storage"`
	Query          Query    `yaml:"query"`
	Egress         Egress   `yaml:"egress"`
	Runs           Runs     `yaml:"runs"`
	Launcher       Launcher `yaml:"launcher"`
	Tools          []Tool   `yaml:"tools"`
}

type Serve struct {
	PublicURL       URL            `yaml:"public_url"`
	InternalURL     URL            `yaml:"internal_url"`
	SessionLifetime time.Duration  `yaml:"session_lifetime"`
	InternalSubnets []netip.Prefix `yaml:"internal_subnets"`
	LaunchSubnet    netip.Prefix   `yaml:"launch_subnet"`
	DataSubnet      netip.Prefix   `yaml:"data_subnet"`
}

type OIDC struct {
	// Text, not a URL: it must equal the issuer in the provider's tokens to the letter.
	Issuer      string `yaml:"issuer"`
	InternalURL string `yaml:"internal_url"`
	ClientID    string `yaml:"client_id"`
}

type Storage struct {
	BuiltIn BuiltInStorage `yaml:"built_in"`
}

type BuiltInStorage struct {
	Endpoint          URL    `yaml:"endpoint"`
	RunsEndpoint      URL    `yaml:"runs_endpoint"`
	PublishedEndpoint URL    `yaml:"published_endpoint"`
	Region            string `yaml:"region"`
}

type Query struct {
	URL                 URL           `yaml:"url"`
	ServeURL            URL           `yaml:"serve_url"`
	EgressURL           URL           `yaml:"egress_url"`
	Memory              string        `yaml:"memory"`
	MemoryPerQuery      string        `yaml:"memory_per_query"`
	TempSize            string        `yaml:"temp_size"`
	TimeLimit           time.Duration `yaml:"time_limit"`
	QueriesPerPrincipal int           `yaml:"queries_per_principal"`
	QueriesPerProject   int           `yaml:"queries_per_project"`
}

type Egress struct {
	ServeURL URL `yaml:"serve_url"`
}

type Runs struct {
	MaxTimeLimit string `yaml:"max_time_limit"`
}

type Launcher struct {
	Name         string       `yaml:"name"`
	ServeURL     URL          `yaml:"serve_url"`
	Images       []string     `yaml:"images"`
	Networks     []string     `yaml:"networks"`
	RunSubnets   netip.Prefix `yaml:"run_subnets"`
	MaxMemory    string       `yaml:"max_memory"`
	MaxCPUs      float64      `yaml:"max_cpus"`
	MaxProcesses int64        `yaml:"max_processes"`
	TotalMemory  string       `yaml:"total_memory"`
}

type Tool struct {
	Name            string    `yaml:"name"`
	Version         string    `yaml:"version"`
	Description     string    `yaml:"description"`
	Image           string    `yaml:"image"`
	Kind            string    `yaml:"kind"`
	ConnectionKinds []string  `yaml:"connection_kinds"`
	Parameters      yaml.Node `yaml:"parameters"`
	Memory          string    `yaml:"memory"`
	TimeLimit       string    `yaml:"time_limit"`
	// Nil if left out, which is on.
	Enabled *bool `yaml:"enabled"`
}

type URL struct {
	*url.URL
}

func (u *URL) UnmarshalText(text []byte) error {
	parsed, err := url.Parse(string(text))
	if err != nil {
		return err
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%q is not an absolute http or https URL", text)
	}
	u.URL = parsed
	return nil
}

func LoadServe(path string) (Config, error) { return load(path, Config.checkServe) }

// The launcher reads the same file, but must not need what only serve has.
func LoadLauncher(path string) (Config, error) { return load(path, Config.checkLauncher) }

// As the launcher, query needs only what it uses.
func LoadQuery(path string) (Config, error) { return load(path, Config.checkQuery) }

// As the launcher, egress needs only what it uses.
func LoadEgress(path string) (Config, error) { return load(path, Config.checkEgress) }

func load(path string, check func(Config) error) (Config, error) {
	cfg := Config{
		Serve:   Serve{SessionLifetime: 12 * time.Hour},
		Storage: Storage{BuiltIn: BuiltInStorage{Region: "us-east-1"}},
		Query: Query{
			Memory: "4 GiB", MemoryPerQuery: "1 GiB", TempSize: "1 GiB",
			TimeLimit: 2 * time.Minute, QueriesPerPrincipal: 2, QueriesPerProject: 2,
		},
		Runs:     Runs{MaxTimeLimit: "12h"},
		Launcher: Launcher{MaxMemory: "8 GiB", MaxCPUs: 2, MaxProcesses: 512, TotalMemory: "8 GiB"},
	}
	file, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration: %w", err)
	}
	if err := decode(file, &cfg); err != nil {
		return Config{}, fmt.Errorf("read configuration %s: %w", path, err)
	}
	if err := override(reflect.ValueOf(&cfg).Elem(), prefix); err != nil {
		return Config{}, err
	}
	if err := check(cfg); err != nil {
		return Config{}, fmt.Errorf("configuration: %w", err)
	}
	return cfg, nil
}

func (c Config) checkServe() error {
	switch {
	case c.Serve.PublicURL.URL == nil:
		return errors.New("serve.public_url is not set")
	case c.Serve.InternalURL.URL == nil:
		return errors.New("serve.internal_url is not set")
	case c.Serve.SessionLifetime < time.Second:
		return fmt.Errorf("serve.session_lifetime is %s: it must be at least 1s", c.Serve.SessionLifetime)
	case len(c.Serve.InternalSubnets) == 0:
		return errors.New("serve.internal_subnets is not set")
	case !c.Serve.LaunchSubnet.IsValid():
		return errors.New("serve.launch_subnet is not set")
	case !c.Serve.DataSubnet.IsValid():
		return errors.New("serve.data_subnet is not set")
	case c.OIDC.Issuer == "":
		return errors.New("oidc.issuer is not set")
	case c.OIDC.ClientID == "":
		return errors.New("oidc.client_id is not set")
	case c.Storage.BuiltIn.Endpoint.URL == nil:
		return errors.New("storage.built_in.endpoint is not set")
	case c.Storage.BuiltIn.RunsEndpoint.URL == nil:
		return errors.New("storage.built_in.runs_endpoint is not set")
	case c.Storage.BuiltIn.PublishedEndpoint.URL == nil:
		return errors.New("storage.built_in.published_endpoint is not set")
	case c.Storage.BuiltIn.Region == "":
		return errors.New("storage.built_in.region is not set")
	case c.Query.URL.URL == nil:
		return errors.New("query.url is not set")
	case c.Query.TimeLimit < time.Second || c.Query.TimeLimit > longestQuery:
		return fmt.Errorf("query.time_limit is %s: it must be from 1s to %s", c.Query.TimeLimit, longestQuery)
	case c.Query.QueriesPerPrincipal < 1:
		return fmt.Errorf("query.queries_per_principal is %d: it must be at least 1", c.Query.QueriesPerPrincipal)
	case c.Query.QueriesPerProject < 1:
		return fmt.Errorf("query.queries_per_project is %d: it must be at least 1", c.Query.QueriesPerProject)
	}
	return nil
}

func (c Config) checkQuery() error {
	switch {
	case c.Serve.InternalURL.URL == nil:
		return errors.New("serve.internal_url is not set")
	case c.Query.ServeURL.URL == nil:
		return errors.New("query.serve_url is not set")
	case c.Query.EgressURL.URL == nil:
		return errors.New("query.egress_url is not set")
	case c.Storage.BuiltIn.Endpoint.URL == nil:
		return errors.New("storage.built_in.endpoint is not set")
	}
	return nil
}

func (c Config) checkEgress() error {
	switch {
	case len(c.Serve.InternalSubnets) == 0:
		return errors.New("serve.internal_subnets is not set")
	case !c.Serve.DataSubnet.IsValid():
		return errors.New("serve.data_subnet is not set")
	case c.Egress.ServeURL.URL == nil:
		return errors.New("egress.serve_url is not set")
	}
	return nil
}

func (c Config) checkLauncher() error {
	l := c.Launcher
	switch {
	case !validName.MatchString(l.Name):
		return fmt.Errorf("launcher.name is %q: it takes lowercase letters, digits, _ and -", l.Name)
	case l.ServeURL.URL == nil:
		return errors.New("launcher.serve_url is not set")
	case len(l.Networks) == 0:
		return errors.New("launcher.networks is not set")
	case !l.RunSubnets.IsValid():
		return errors.New("launcher.run_subnets is not set")
	case l.MaxCPUs < 0.01:
		return fmt.Errorf("launcher.max_cpus is %v: it must be at least 0.01", l.MaxCPUs)
	case l.MaxProcesses < 1:
		return fmt.Errorf("launcher.max_processes is %d: it must be at least 1", l.MaxProcesses)
	}
	return nil
}

func override(v reflect.Value, name string) error {
	if v.Kind() != reflect.Struct {
		return nil
	}
	for i := range v.NumField() {
		key, ok := v.Type().Field(i).Tag.Lookup("yaml")
		if !ok {
			continue
		}
		field, variable := v.Field(i), name+"_"+strings.ToUpper(key)
		// Compose passes a variable that .env leaves empty as an empty one, not as one that is not set.
		if value := os.Getenv(variable); value != "" {
			if err := decode([]byte(value), field.Addr().Interface()); err != nil {
				return fmt.Errorf("read %s: %w", variable, err)
			}
		}
		if err := override(field, variable); err != nil {
			return err
		}
	}
	return nil
}

func decode(text []byte, into any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	// A typo, or a secret written into the file, must not go unnoticed.
	decoder.KnownFields(true)
	// An empty file is io.EOF. It is valid, since variables can set every key.
	if err := decoder.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
