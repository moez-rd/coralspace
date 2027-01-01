package tool_test

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/moez-rd/coralspace/internal/tool"
)

func declaration(t *testing.T, parameters string, change func(*tool.Declaration)) tool.Declaration {
	t.Helper()
	declared := tool.Declaration{
		Name: "copier", Version: "1", Description: "Copies tables.", Image: "copier:1", Kind: "ingestion",
		ConnectionKinds: []string{"postgres"}, Memory: "2 GiB", TimeLimit: "1h",
	}
	if parameters != "" {
		var node yaml.Node
		if err := yaml.Unmarshal([]byte(parameters), &node); err != nil {
			t.Fatal(err)
		}
		declared.Parameters = *node.Content[0]
	}
	if change != nil {
		change(&declared)
	}
	return declared
}

func bounds(t *testing.T) tool.Bounds {
	t.Helper()
	bounds, err := tool.ParseBounds("8 GiB", "12h")
	if err != nil {
		t.Fatal(err)
	}
	return bounds
}

func mustRefuse(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatal("accepted")
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not say %q", err, want)
	}
}

func TestParametersOutsideTheSubsetAreRefused(t *testing.T) {
	property := func(schema string) string { return "{type: object, properties: {batch: " + schema + "}}" }
	for name, test := range map[string]struct{ parameters, want string }{
		"no object":                  {"{type: string}", "its type is object"},
		"a list":                     {"[batch]", "no mapping"},
		"another keyword":            {"{type: object, additionalProperties: true}", "additionalProperties"},
		"an unknown required":        {"{type: object, required: [batch]}", `"batch"`},
		"a name in capitals":         {"{type: object, properties: {Batch: {type: string}}}", `"Batch"`},
		"a name twice":               {"{type: object, properties: {batch: {type: string}, batch: {type: string}}}", "twice"},
		"no type":                    {property("{description: How many.}"), "batch: its type"},
		"a number":                   {property("{type: number}"), `"number"`},
		"an object in it":            {property("{type: object}"), `"object"`},
		"a keyword of a property":    {property("{type: integer, minimum: 1}"), "minimum"},
		"a reference":                {property("{$ref: other}"), "$ref"},
		"an array without items":     {property("{type: array}"), "needs items"},
		"an array of integers":       {property("{type: array, items: {type: integer}}"), "of type string"},
		"items of a string":          {property("{type: string, items: {type: string}}"), "only an array"},
		"an enum of integers":        {property("{type: integer, enum: [1, 2]}"), "only a string"},
		"an empty enum":              {property("{type: string, enum: []}"), "one value or more"},
		"an enum that repeats":       {property("{type: string, enum: [a, a]}"), "once"},
		"a default of another type":  {property("{type: integer, default: many}"), "default: it takes a whole number"},
		"a default outside the enum": {property("{type: string, enum: [a, b], default: c}"), "default: it takes one of a, b"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := tool.New([]tool.Declaration{declaration(t, test.parameters, nil)}, bounds(t))
			mustRefuse(t, err, "tools: copier: parameters: ")
			mustRefuse(t, err, test.want)
		})
	}
}

func TestWrongDeclarationIsRefusedNamingItsCause(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*tool.Declaration)
		want   string
	}{
		"no name":             {func(d *tool.Declaration) { d.Name = "" }, "the name of number 1"},
		"a name for a path":   {func(d *tool.Declaration) { d.Name = "a/b" }, `"a/b"`},
		"no version":          {func(d *tool.Declaration) { d.Version = "" }, "version is not set"},
		"no description":      {func(d *tool.Declaration) { d.Description = "" }, "description is not set"},
		"no image":            {func(d *tool.Declaration) { d.Image = "" }, "image is not set"},
		"another kind":        {func(d *tool.Declaration) { d.Kind = "query" }, `kind is "query"`},
		"no connection kind":  {func(d *tool.Declaration) { d.ConnectionKinds = nil }, "connection_kinds is not set"},
		"an unknown one":      {func(d *tool.Declaration) { d.ConnectionKinds = []string{"mysql"} }, `"mysql"`},
		"code from Postgres":  {func(d *tool.Declaration) { d.Kind = "transformation" }, "from git only"},
		"no memory":           {func(d *tool.Declaration) { d.Memory = "" }, "memory: "},
		"too much memory":     {func(d *tool.Declaration) { d.Memory = "16 GiB" }, "memory: 16 GiB"},
		"no time limit":       {func(d *tool.Declaration) { d.TimeLimit = "" }, "time_limit: "},
		"too long a limit":    {func(d *tool.Declaration) { d.TimeLimit = "13h" }, "time_limit: 13h"},
		"wrong, though off":   {func(d *tool.Declaration) { d.Image, d.Enabled = "", new(false) }, "image is not set"},
		"less than a second":  {func(d *tool.Declaration) { d.TimeLimit = "10ms" }, "time_limit: "},
		"memory in megabytes": {func(d *tool.Declaration) { d.Memory = "512 MB" }, "512 MiB"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := tool.New([]tool.Declaration{declaration(t, "", test.change)}, bounds(t))
			mustRefuse(t, err, test.want)
		})
	}
	twice := []tool.Declaration{declaration(t, "", nil), declaration(t, "", nil)}
	_, err := tool.New(twice, bounds(t))
	mustRefuse(t, err, "copier is there twice")
}

func TestWrongBoundsAreRefusedNamingTheirKey(t *testing.T) {
	_, err := tool.ParseBounds("much", "12h")
	mustRefuse(t, err, "launcher.max_memory")
	_, err = tool.ParseBounds("8 GiB", "long")
	mustRefuse(t, err, "runs.max_time_limit")
	_, err = tool.ParseBounds("8 GiB", "13h")
	mustRefuse(t, err, "runs.max_time_limit")
}

func TestMemoryOfAllRunsIsEnoughForTheLargest(t *testing.T) {
	for total, want := range map[string]string{
		"": "such as 512 MiB", "much": "such as 512 MiB", "0": "such as 512 MiB", "8191 MiB": "less than launcher.max_memory, which is 8 GiB",
	} {
		_, err := bounds(t).ParseTotalMemory(total)
		mustRefuse(t, err, "launcher.total_memory: ")
		mustRefuse(t, err, want)
	}
	if total, err := bounds(t).ParseTotalMemory("8 GiB"); err != nil || total.String() != "8 GiB" {
		t.Errorf("as much as one run may have = %s, %v", total, err)
	}
}
