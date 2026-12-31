package config

import (
	"fmt"
	"os"
	"strings"
)

func Secret(name string) (string, error) {
	value, path := os.Getenv(name), os.Getenv(name+"_FILE")
	switch {
	case value != "" && path != "":
		return "", fmt.Errorf("both %s and %s_FILE are set: set one", name, name)
	case value != "":
		return value, nil
	case path == "":
		return "", fmt.Errorf("%s is not set: set it, or %s_FILE", name, name)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s_FILE: %w", name, err)
	}
	// Editors and `echo` end a file with a line break that is not part of the secret.
	value = strings.TrimRight(string(file), "\r\n")
	if value == "" {
		return "", fmt.Errorf("read %s_FILE: %s is empty", name, path)
	}
	return value, nil
}
