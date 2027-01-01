package api_test

import (
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/moez-rd/coralspace/internal/storage"
	"github.com/moez-rd/coralspace/internal/tool"
)

const (
	ingestions      = "/api/projects/sales/ingestions"
	transformations = "/api/projects/sales/transformations"
)

func declaredParameters(t *testing.T, text string) yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(text), &node); err != nil {
		t.Fatal(err)
	}
	return *node.Content[0]
}

func testTools(t *testing.T) []tool.Declaration {
	t.Helper()
	return []tool.Declaration{
		{
			Name: "copier", Version: "1.2", Description: "Copies tables.", Image: "example.test/copier:1.2", Kind: "ingestion",
			ConnectionKinds: []string{"postgres"}, Memory: "2 GiB", TimeLimit: "1h",
			Parameters: declaredParameters(t, `
type: object
required: [tables]
properties:
  tables: {type: array, items: {type: string}, description: The tables to copy.}
  mode: {type: string, enum: [append, replace], default: append}
  batch: {type: integer, default: 1000}
  strict: {type: boolean}
  after: {type: string}
`),
		},
		{
			Name: "modeler", Version: "3", Description: "Builds models.", Image: "example.test/modeler:3", Kind: "transformation",
			ConnectionKinds: []string{"git"}, Memory: "512 MiB", TimeLimit: "1h30m",
		},
		{
			Name: "retired", Version: "1", Description: "Copied tables.", Image: "example.test/retired:1", Kind: "ingestion",
			ConnectionKinds: []string{"postgres"}, Memory: "1 GiB", TimeLimit: "1h", Enabled: new(false),
		},
	}
}

type targeting struct {
	connecting
	loader  account
	storage storage.BuiltIn
	rust    rustFS
}

// As startConnecting, with the connections shop and models, the catalog lake and the service account loader, which has
// write on lake.raw.
func startTargeting(t *testing.T) targeting {
	t.Helper()
	return startTargetingWith(t, testTools(t))
}

func startTargetingWith(t *testing.T, tools []tool.Declaration) targeting {
	t.Helper()
	rust := startRustFS(t)
	return startTargetingOn(t, tools, rust, rust.forServe(t))
}

func startTargetingOn(t *testing.T, tools []tool.Declaration, rust rustFS, builtIn storage.BuiltIn) targeting {
	t.Helper()
	postgres, outside := testPostgres(t), &outside{}
	outside.name(databaseHost, databaseAddress)
	outside.serve(databaseAddress+":5432", withTLS(t, postgres.server, companyCA.serverOf(t, databaseHost)))
	startGitHost(t, outside, gitHostName, gitAddress)
	platform := start(t, settings{
		platformAdmins: []string{"citra@example.test"}, outside: outside, storage: builtIn, tools: tools,
	})
	owner, member := platform.signIn(t, ana), platform.signIn(t, budi)
	platform.signIn(t, citra).create("sales", "ana@example.test")
	owner.addMember("sales", "budi@example.test", "member")
	c := connecting{platform, outside, owner, member, postgres}
	owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": postgres.password})
	owner.createConnection(input{"name": "models", "git": input{"url": "https://" + gitHostName + "/shop/public.git"}})
	owner.createCatalog("sales", "lake")
	loader := owner.createAccount("sales", "loader").Account
	owner.giveAccount("sales", loader.ID, "write", "lake.raw")
	return targeting{c, loader, builtIn, rust}
}

func anIngestion(changes input) input {
	fields := input{
		"name": "orders", "tool": "copier", "connection": "shop", "catalog": "lake", "namespace": "raw", "runAs": "loader",
		"parameters": input{"tables": []string{"public.orders"}},
	}
	maps.Copy(fields, changes)
	return fields
}

func aTransformation(changes input) input {
	fields := input{
		"name": "marts", "tool": "modeler", "connection": "models", "ref": "main", "path": "dbt/shop",
		"catalog": "lake", "namespace": "raw", "runAs": "loader", "parameters": input{},
	}
	maps.Copy(fields, changes)
	return fields
}

type target struct {
	Name, Tool, Connection, Ref, Path, Catalog, Namespace, RunAs string
	Memory, TimeLimit                                            string
	Parameters                                                   map[string]any
	CanWrite                                                     bool
	CreatedAt, ChangedAt                                         time.Time
}

func (b *browser) saveTarget(method, path string, body input) target {
	b.t.Helper()
	var saved target
	if got := b.call(method, path, body, &saved); got.status >= 300 {
		b.t.Fatalf("%s %s = %d %s", method, path, got.status, got.body)
	}
	return saved
}

func (b *browser) targets(path string) []string {
	b.t.Helper()
	var listed []target
	if got := b.call("GET", path, nil, &listed); got.status != http.StatusOK {
		b.t.Fatalf("list %s = %d %s", path, got.status, got.body)
	}
	names := []string{}
	for _, one := range listed {
		names = append(names, one.Name)
	}
	return names
}

func TestMembersSeeTheToolsThatAreOn(t *testing.T) {
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, tools: testTools(t)})
	owner := platform.signIn(t, ana)
	platform.signIn(t, citra).create("sales", "ana@example.test")

	var tools []struct {
		Name, Version, Level, Kind                 string
		ConnectionKinds                            []string
		Memory, TimeLimit, MaxMemory, MaxTimeLimit string
	}
	got := owner.call("GET", "/api/projects/sales/tools", nil, &tools)
	if got.status != http.StatusOK || len(tools) != 2 || tools[0].Name != "copier" || tools[1].Name != "modeler" {
		t.Fatalf("tools = %d %s", got.status, got.body)
	}
	copier := tools[0]
	if copier.Version != "1.2" || copier.Level != "run" || copier.Kind != "ingestion" || !slices.Equal(copier.ConnectionKinds, []string{"postgres"}) {
		t.Errorf("tool = %+v", copier)
	}
	if copier.Memory != "2 GiB" || copier.TimeLimit != "1h" || copier.MaxMemory != "8 GiB" || copier.MaxTimeLimit != "12h" {
		t.Errorf("limits = %+v", copier)
	}
	if tools[1].Memory != "512 MiB" || tools[1].TimeLimit != "1h30m" {
		t.Errorf("limits = %+v", tools[1])
	}
	const inOrder = `"properties":{"tables":{"type":"array","description":"The tables to copy.","items":{"type":"string"}},` +
		`"mode":{"type":"string","enum":["append","replace"],"default":"append"},` +
		`"batch":{"type":"integer","default":1000},"strict":{"type":"boolean"},"after":{"type":"string"}},"required":["tables"]`
	if !strings.Contains(got.body, inOrder) {
		t.Errorf("parameters = %s", got.body)
	}
	if strings.Contains(got.body, "example.test/copier") {
		t.Error("the answer names an image")
	}
	mustBe(t, platform.signIn(t, budi).open("/api/projects/sales/tools"), 404, "no such project", "")
}

func TestOwnerCreatesAnIngestion(t *testing.T) {
	c := startTargeting(t)
	created := c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	want := target{
		Name: "orders", Tool: "copier", Connection: "shop", Catalog: "lake", Namespace: "raw", RunAs: "loader", CanWrite: true,
		Parameters: map[string]any{"tables": []any{"public.orders"}, "mode": "append", "batch": 1000.0},
		CreatedAt:  created.CreatedAt, ChangedAt: created.ChangedAt,
	}
	if !reflect.DeepEqual(created, want) {
		t.Errorf("ingestion = %+v, want %+v", created, want)
	}
	if read := c.member.saveTarget("GET", ingestions+"/orders", nil); !reflect.DeepEqual(read, created) {
		t.Errorf("read = %+v, want %+v", read, created)
	}
	if got := c.member.targets(ingestions); !slices.Equal(got, []string{"orders"}) {
		t.Errorf("ingestions = %q", got)
	}
	mustBe(t, c.owner.open(transformations+"/orders"), 404, "no such ingestion or transformation", "")
}

func TestOwnerCreatesATransformation(t *testing.T) {
	c := startTargeting(t)
	created := c.owner.saveTarget("POST", transformations, aTransformation(input{"path": "/dbt//shop/"}))
	if created.Ref != "main" || created.Path != "dbt/shop" || created.Connection != "models" || len(created.Parameters) != 0 {
		t.Errorf("transformation = %+v", created)
	}
	for name, settings := range map[string]input{"tagged": {"ref": "v2.0"}, "nested": {"ref": "feature/orders", "path": ""}} {
		settings["name"] = name
		if created := c.owner.saveTarget("POST", transformations, aTransformation(settings)); created.Ref != settings["ref"] {
			t.Errorf("transformation = %+v", created)
		}
	}
	for name, test := range map[string]struct {
		changes       input
		reason, field string
	}{
		"a ref that is not there":  {input{"ref": "gone"}, `no branch or tag "gone"`, "ref"},
		"no ref":                   {input{"ref": ""}, "needs a branch or tag", "ref"},
		"a commit":                 {input{"ref": "refs/heads/main"}, "no branch or tag", "ref"},
		"a path above its root":    {input{"path": "dbt/../../etc"}, "names a folder in the repository", "path"},
		"a connection to Postgres": {input{"connection": "shop"}, "from a Git connection", "connection"},
		"a connection of no one":   {input{"connection": "gone"}, "no such connection", "connection"},
	} {
		t.Run(name, func(t *testing.T) {
			test.changes["name"] = "other"
			mustBe(t, c.owner.call("POST", transformations, aTransformation(test.changes), nil), 422, test.reason, test.field)
		})
	}
}

func TestWrongSettingsAreRefusedNamingTheirField(t *testing.T) {
	c := startTargeting(t)
	tables := []string{"public.orders"}
	for name, test := range map[string]struct {
		changes       input
		reason, field string
	}{
		"a name in capitals":      {input{"name": "Orders"}, "lowercase", "name"},
		"a tool of no one":        {input{"tool": "gone"}, `no tool "gone"`, "tool"},
		"a tool of another kind":  {input{"tool": "modeler"}, `no tool "modeler"`, "tool"},
		"a tool that is off":      {input{"tool": "retired"}, `no tool "retired"`, "tool"},
		"a connection to Git":     {input{"connection": "models"}, "copier reads no connection of the kind git", "connection"},
		"no such connection":      {input{"connection": "gone"}, "no such connection", "connection"},
		"no such catalog":         {input{"catalog": "gone"}, "no such catalog", "catalog"},
		"no such account":         {input{"runAs": "gone"}, "no such service account", "runAs"},
		"a namespace in capitals": {input{"namespace": "Raw"}, "lowercase", "namespace"},
		"no tables":               {input{"parameters": input{}}, "needs a value", "parameters.tables"},
		"an empty list of tables": {input{"parameters": input{"tables": []string{}}}, "needs a value", "parameters.tables"},
		"an empty table":          {input{"parameters": input{"tables": []string{""}}}, "none of them empty", "parameters.tables"},
		"a text for a list":       {input{"parameters": input{"tables": "public.orders"}}, "a list of texts", "parameters.tables"},
		"a mode of no one":        {input{"parameters": input{"tables": tables, "mode": "merge"}}, "one of append, replace", "parameters.mode"},
		"a part of a number":      {input{"parameters": input{"tables": tables, "batch": 1.5}}, "a whole number", "parameters.batch"},
		"a text for a number":     {input{"parameters": input{"tables": tables, "batch": "10"}}, "a whole number", "parameters.batch"},
		"a text for a boolean":    {input{"parameters": input{"tables": tables, "strict": "yes"}}, "true or false", "parameters.strict"},
		"a text with U+0000":      {input{"parameters": input{"tables": tables, "after": "a\x00b"}}, "U+0000", "parameters.after"},
		"an unknown parameter":    {input{"parameters": input{"tables": tables, "speed": 1}}, `no parameter "speed"`, "parameters.speed"},
		"memory without a unit":   {input{"memory": "2"}, "such as 512 MiB", "memory"},
		"too much memory":         {input{"memory": "9 GiB"}, "8 GiB", "memory"},
		"a time in words":         {input{"timeLimit": "an hour"}, "such as 45m", "timeLimit"},
		"too long a time":         {input{"timeLimit": "13h"}, "12h", "timeLimit"},
	} {
		t.Run(name, func(t *testing.T) {
			mustBe(t, c.owner.call("POST", ingestions, anIngestion(test.changes), nil), 422, test.reason, test.field)
		})
	}
	if got := c.owner.targets(ingestions); len(got) != 0 {
		t.Errorf("ingestions = %q", got)
	}
}

func TestTargetNameIsUniqueAmongBothKinds(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	mustBe(t, c.owner.call("POST", ingestions, anIngestion(nil), nil), 409, "has this name", "name")
	mustBe(t, c.owner.call("POST", transformations, aTransformation(input{"name": "orders"}), nil), 409, "has this name", "name")
	mustBe(t, c.owner.call("PUT", ingestions+"/orders", anIngestion(input{"name": "marts"}), nil), 409, "has this name", "name")
}

func TestSavingSaysWhetherTheAccountMayWrite(t *testing.T) {
	c := startTargeting(t)
	if created := c.owner.saveTarget("POST", ingestions, anIngestion(input{"namespace": "crm"})); created.CanWrite {
		t.Error("loader can write to lake.crm without a grant")
	}
	c.owner.giveAccount("sales", c.loader.ID, "read", "lake")
	if read := c.owner.saveTarget("GET", ingestions+"/orders", nil); read.CanWrite {
		t.Error("loader can write to lake.crm with read")
	}
	c.owner.giveAccount("sales", c.loader.ID, "write", "lake")
	if read := c.owner.saveTarget("GET", ingestions+"/orders", nil); !read.CanWrite {
		t.Error("loader cannot write to lake.crm with write on lake")
	}
}

func TestChangingATargetReplacesItsSettings(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(input{"memory": "1024 MiB", "timeLimit": "90m", "parameters": input{"tables": []string{"a"}, "strict": true}}))
	if read := c.owner.saveTarget("GET", ingestions+"/orders", nil); read.Memory != "1 GiB" || read.TimeLimit != "1h30m" {
		t.Errorf("limits = %s, %s", read.Memory, read.TimeLimit)
	}
	changed := c.owner.saveTarget("PUT", ingestions+"/orders", anIngestion(input{"name": "sales_orders", "namespace": "crm"}))
	if changed.Memory != "" || changed.TimeLimit != "" || changed.Namespace != "crm" || changed.Parameters["strict"] != nil || !changed.ChangedAt.After(changed.CreatedAt) {
		t.Errorf("ingestion = %+v", changed)
	}
	if got := c.owner.targets(ingestions); !slices.Equal(got, []string{"sales_orders"}) {
		t.Errorf("ingestions = %q", got)
	}
	mustBe(t, c.owner.call("PUT", ingestions+"/orders", anIngestion(nil), nil), 404, "no such ingestion", "")
}

func TestTransformationChangesWhileItsGitServerIsDown(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	c.outside.serve(gitAddress+":443", "127.0.0.1:1")
	if changed := c.owner.saveTarget("PUT", transformations+"/marts", aTransformation(input{"namespace": "crm"})); changed.Namespace != "crm" {
		t.Errorf("transformation = %+v", changed)
	}
	mustBe(t, c.owner.call("PUT", transformations+"/marts", aTransformation(input{"ref": "v1.0"}), nil), 422, "cannot be read", "ref")
}

func TestTargetFollowsItsRenamedConnection(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	mustPass(t, c.owner.changeConnection("shop", input{"name": "store"}))
	if read := c.owner.saveTarget("GET", ingestions+"/orders", nil); read.Connection != "store" {
		t.Errorf("connection = %q", read.Connection)
	}
}

func TestWhatATargetUsesIsNotDeleted(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	c.owner.saveTarget("POST", ingestions, anIngestion(input{"name": "customers"}))
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	shop := func() page { return c.owner.call("DELETE", "/api/projects/sales/connections/shop", nil, nil) }
	loader := func() page {
		return c.owner.call("DELETE", "/api/projects/sales/service-accounts/"+c.loader.ID, nil, nil)
	}
	mustBe(t, shop(), 409, "in use by ingestion customers, ingestion orders;", "")
	mustBe(t, loader(), 409, "in use by ingestion customers, ingestion orders, transformation marts;", "")
	c.owner.mustHaveGrants("sales", "loader write lake.raw waiting")

	for _, path := range []string{ingestions + "/orders", ingestions + "/customers"} {
		mustPass(t, c.owner.call("DELETE", path, nil, nil))
	}
	mustBe(t, c.owner.call("DELETE", ingestions+"/orders", nil, nil), 404, "no such ingestion", "")
	mustPass(t, shop())
	mustBe(t, loader(), 409, "in use by transformation marts;", "")
	mustPass(t, c.owner.call("DELETE", transformations+"/marts", nil, nil))
	mustPass(t, loader())
}

func TestDeletedProjectTakesItsTargets(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	mustPass(t, c.owner.deleteCatalog("sales", "lake"))
	if read := c.owner.saveTarget("GET", ingestions+"/orders", nil); read.Catalog != "lake" || read.CanWrite {
		t.Errorf("ingestion = %+v", read)
	}
	admin := c.signIn(t, citra)
	mustPass(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil))
	admin.create("sales", "ana@example.test")
	if got := append(c.owner.targets(ingestions), c.owner.targets(transformations)...); len(got) != 0 {
		t.Errorf("targets = %q", got)
	}
}

func TestOnlyOwnersManageTargets(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	requests := func(b *browser) (reads, changes []page) {
		for _, path := range []string{ingestions, ingestions + "/orders", transformations, transformations + "/marts"} {
			reads = append(reads, b.open(path))
		}
		return reads, []page{
			b.call("POST", ingestions, anIngestion(input{"name": "other"}), nil),
			b.call("PUT", ingestions+"/orders", anIngestion(nil), nil),
			b.call("DELETE", ingestions+"/orders", nil, nil),
			b.call("POST", transformations, aTransformation(input{"name": "other"}), nil),
			b.call("PUT", transformations+"/marts", aTransformation(nil), nil),
			b.call("DELETE", transformations+"/marts", nil, nil),
		}
	}
	before := c.outside.dials()
	reads, changes := requests(c.member)
	for _, got := range reads {
		mustPass(t, got)
	}
	for _, got := range changes {
		mustBe(t, got, 403, "only owners", "")
	}
	for _, other := range []*browser{c.signIn(t, citra), c.signIn(t, eko)} {
		reads, changes := requests(other)
		for _, got := range append(reads, changes...) {
			mustBe(t, got, 404, "no such project", "")
		}
	}
	if c.outside.dials() != before {
		t.Error("serve dialed for who may change nothing")
	}
}

func TestTargetsUseOnlyWhatTheirProjectHolds(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	c.signIn(t, citra).create("marketing", "ana@example.test")
	const path = "/api/projects/marketing/ingestions"
	mustBe(t, c.owner.open(path+"/orders"), 404, "no such ingestion", "")
	mustBe(t, c.owner.call("DELETE", path+"/orders", nil, nil), 404, "no such ingestion", "")
	mustBe(t, c.owner.call("POST", path, anIngestion(nil), nil), 422, "no such connection", "connection")
}

func TestTargetOutlivesItsTool(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	without := start(t, settings{databaseURL: c.databaseURL, tools: testTools(t)[1:]})
	owner := without.signIn(t, ana)
	if read := owner.saveTarget("GET", ingestions+"/orders", nil); read.Tool != "copier" {
		t.Errorf("ingestion = %+v", read)
	}
	mustBe(t, owner.call("PUT", ingestions+"/orders", anIngestion(nil), nil), 422, `no tool "copier"`, "tool")
	mustPass(t, owner.call("DELETE", ingestions+"/orders", nil, nil))
}
