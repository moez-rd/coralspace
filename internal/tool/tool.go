package tool

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/memory"
)

type Kind string

const (
	Ingestion      Kind = "ingestion"
	Transformation Kind = "transformation"
)

// A tool as the operator writes it in the configuration.
type Declaration struct {
	Name            string
	Version         string
	Description     string
	Image           string
	Kind            string
	ConnectionKinds []string
	Parameters      yaml.Node
	Memory          string
	TimeLimit       string
	// Nil is on.
	Enabled *bool
}

type Tool struct {
	Name            string
	Version         string
	Description     string
	Image           string
	Kind            Kind
	ConnectionKinds []connection.Kind
	Parameters      []Parameter
	Memory          memory.Amount
	TimeLimit       TimeLimit
}

type Tools struct {
	enabled []Tool
	bounds  Bounds
}

var (
	// In the address of a page of the console.
	validName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
	knownKind = []connection.Kind{connection.PostgresKind, connection.GitKind}
)

// Checks the tools that are turned off too: turning one on must not stop serve.
func New(declared []Declaration, bounds Bounds) (*Tools, error) {
	tools := &Tools{bounds: bounds}
	var names []string
	for i, one := range declared {
		if !validName.MatchString(one.Name) {
			return nil, fmt.Errorf("tools: the name of number %d is %q: a name has 1 to 40 lowercase letters, digits, _ and -, and starts with a letter", i+1, one.Name)
		}
		if slices.Contains(names, one.Name) {
			return nil, fmt.Errorf("tools: %s is there twice", one.Name)
		}
		names = append(names, one.Name)
		read, err := parse(one, bounds)
		if err != nil {
			return nil, fmt.Errorf("tools: %s: %w", one.Name, err)
		}
		if one.Enabled == nil || *one.Enabled {
			tools.enabled = append(tools.enabled, read)
		}
	}
	return tools, nil
}

func parse(declared Declaration, bounds Bounds) (Tool, error) {
	tool := Tool{
		Name: declared.Name, Version: declared.Version, Description: declared.Description, Image: declared.Image,
		Kind: Kind(declared.Kind),
	}
	for _, text := range []struct{ key, value string }{
		{"version", tool.Version}, {"description", tool.Description}, {"image", tool.Image},
	} {
		if text.value == "" {
			return Tool{}, fmt.Errorf("%s is not set", text.key)
		}
	}
	if tool.Kind != Ingestion && tool.Kind != Transformation {
		return Tool{}, fmt.Errorf("kind is %q: take ingestion or transformation", declared.Kind)
	}
	if len(declared.ConnectionKinds) == 0 {
		return Tool{}, errors.New("connection_kinds is not set")
	}
	for _, text := range declared.ConnectionKinds {
		kind := connection.Kind(text)
		if !slices.Contains(knownKind, kind) {
			return Tool{}, fmt.Errorf("connection_kinds: there is no kind %q", text)
		}
		// A transformation names a branch or tag, and a path.
		if tool.Kind == Transformation && kind != connection.GitKind {
			return Tool{}, errors.New("connection_kinds: a transformation takes its code from git only")
		}
		tool.ConnectionKinds = append(tool.ConnectionKinds, kind)
	}
	var err error
	if tool.Parameters, err = parseParameters(&declared.Parameters); err != nil {
		return Tool{}, fmt.Errorf("parameters: %w", err)
	}
	if tool.Memory, err = memory.Parse(declared.Memory); err == nil {
		err = bounds.checkMemory(tool.Memory)
	}
	if err != nil {
		return Tool{}, fmt.Errorf("memory: %w", err)
	}
	if tool.TimeLimit, err = ParseTimeLimit(declared.TimeLimit); err == nil {
		err = bounds.checkTimeLimit(tool.TimeLimit)
	}
	if err != nil {
		return Tool{}, fmt.Errorf("time_limit: %w", err)
	}
	return tool, nil
}

func (t *Tools) List() []Tool { return t.enabled }

func (t *Tools) Bounds() Bounds { return t.bounds }

func (t *Tools) Get(kind Kind, name string) (Tool, bool) {
	at := slices.IndexFunc(t.enabled, func(tool Tool) bool { return tool.Kind == kind && tool.Name == name })
	if at < 0 {
		return Tool{}, false
	}
	return t.enabled[at], true
}

// Reads what a target sets for itself. An empty text leaves it to the tool.
func (t *Tools) Limits(ownMemory, timeLimit string) (Limits, error) {
	var limits Limits
	if ownMemory = strings.TrimSpace(ownMemory); ownMemory != "" {
		wanted, err := memory.Parse(ownMemory)
		if err == nil {
			err = t.bounds.checkMemory(wanted)
		}
		if err != nil {
			return Limits{}, &RefusedError{"memory", err.Error()}
		}
		limits.Memory = &wanted
	}
	if timeLimit = strings.TrimSpace(timeLimit); timeLimit != "" {
		wanted, err := ParseTimeLimit(timeLimit)
		if err == nil {
			err = t.bounds.checkTimeLimit(wanted)
		}
		if err != nil {
			return Limits{}, &RefusedError{"timeLimit", err.Error()}
		}
		limits.TimeLimit = &wanted
	}
	return limits, nil
}
