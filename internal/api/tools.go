package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/tool"
)

type Tool struct {
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Description     string            `json:"description"`
	Level           string            `json:"level" enum:"run" doc:"How it works with the platform. run: the platform starts it."`
	Kind            tool.Kind         `json:"kind" enum:"ingestion,transformation" doc:"What it is for."`
	ConnectionKinds []connection.Kind `json:"connectionKinds" enum:"postgres,git" doc:"The kinds of connection it reads."`
	Parameters      ToolParameters    `json:"parameters" doc:"What it takes, as a JSON Schema."`
	Memory          string            `json:"memory" doc:"What a run gets, unless its ingestion or transformation sets another."`
	TimeLimit       string            `json:"timeLimit" doc:"After this a run is stopped, unless its ingestion or transformation sets another."`
	MaxMemory       string            `json:"maxMemory" doc:"The most that one can set."`
	MaxTimeLimit    string            `json:"maxTimeLimit" doc:"The longest that one can set."`
}

type ToolParameters struct {
	Type       string               `json:"type" enum:"object"`
	Properties ToolParametersByName `json:"properties"`
	Required   []string             `json:"required" doc:"Those that take a value that is not empty."`
}

type ToolParameter struct {
	Type        tool.ParameterType  `json:"type" enum:"string,integer,boolean,array"`
	Description string              `json:"description,omitempty"`
	Enum        []string            `json:"enum,omitempty"`
	Items       *ToolParameterItems `json:"items,omitempty" doc:"Of an array."`
	Default     any                 `json:"default,omitempty" doc:"Taken when the parameter is left out."`
}

type ToolParameterItems struct {
	Type string `json:"type" enum:"string"`
}

// An object in JSON that keeps the order, which a map would lose: a form follows it.
type ToolParametersByName []namedParameter

type namedParameter struct {
	name string
	ToolParameter
}

func (p ToolParametersByName) MarshalJSON() ([]byte, error) {
	var object bytes.Buffer
	object.WriteByte('{')
	for i, one := range p {
		if i > 0 {
			object.WriteByte(',')
		}
		for _, part := range []struct {
			value any
			after string
		}{{one.name, ":"}, {one.ToolParameter, ""}} {
			text, err := json.Marshal(part.value)
			if err != nil {
				return nil, err
			}
			object.Write(text)
			object.WriteString(part.after)
		}
	}
	object.WriteByte('}')
	return object.Bytes(), nil
}

func (ToolParametersByName) Schema(registry huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Description:          "In the order that a form shows them.",
		AdditionalProperties: registry.Schema(reflect.TypeFor[ToolParameter](), true, ""),
	}
}

func toolRoutes(api huma.API, targets *run.Targets) {
	register(api, huma.Operation{
		OperationID: "list-tools",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/tools",
		Summary:     "List the tools for ingestions and transformations",
		Description: "For the project's members. The operator chooses the tools, the same for every project.",
		Tags:        []string{"Tools"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Tool], error) {
		tools, bounds, err := targets.Tools(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Tool, len(tools))
		for i, one := range tools {
			answer[i] = projectTool(one, bounds)
		}
		return &body[[]Tool]{answer}, nil
	})
}

func projectTool(t tool.Tool, bounds tool.Bounds) Tool {
	parameters := ToolParameters{Type: "object", Properties: make(ToolParametersByName, len(t.Parameters)), Required: []string{}}
	for i, one := range t.Parameters {
		parameter := ToolParameter{Type: one.Type, Description: one.Description, Enum: one.Enum, Default: one.Default}
		if one.Type == tool.List {
			parameter.Items = &ToolParameterItems{string(tool.Text)}
		}
		parameters.Properties[i] = namedParameter{one.Name, parameter}
		if one.Required {
			parameters.Required = append(parameters.Required, one.Name)
		}
	}
	return Tool{
		Name: t.Name, Version: t.Version, Description: t.Description, Level: "run", Kind: t.Kind,
		ConnectionKinds: t.ConnectionKinds, Parameters: parameters,
		Memory: t.Memory.String(), TimeLimit: t.TimeLimit.String(),
		MaxMemory: bounds.Memory.String(), MaxTimeLimit: bounds.TimeLimit.String(),
	}
}
