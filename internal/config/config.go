package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

const prefix = "CORALSPACE"

type Config struct {
	Serve Serve `yaml:"serve"`
}

type Serve struct {
	PublicURL URL `yaml:"public_url"`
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

func Load(path string) (Config, error) {
	var cfg Config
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
	if cfg.Serve.PublicURL.URL == nil {
		return Config{}, errors.New("configuration: serve.public_url is not set")
	}
	return cfg, nil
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
