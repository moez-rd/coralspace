package api_test

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// The image of runners/dbt, and a repository for it to clone.
type dbtBuilding struct {
	targeting
	image  string
	git    gitHost
	gitURL string
	one    launcher
	reader catalogClient
	// Held while a run is queued, so that each test claims its own.
	claiming *sync.Mutex
}

func startDbt(t *testing.T) dbtBuilding {
	t.Helper()
	image := os.Getenv("CORALSPACE_TEST_DBT_IMAGE")
	if image == "" {
		t.Skip("needs Docker and the image of runners/dbt: run `just test`")
	}
	// Most of its time it waits for containers.
	t.Parallel()
	rust := startRustFS(t)
	// Without the proxy, which containers do not reach.
	c := startTargetingOn(t, testTools(t), rust, rust.BuiltIn)
	return dbtOn(t, image, c, c.launcher(t, "one"), &sync.Mutex{})
}

func dbtOn(t *testing.T, image string, c targeting, one launcher, claiming *sync.Mutex) dbtBuilding {
	t.Helper()
	git := startGitHost(t, c.outside, "code.example.test", "203.0.113.21")
	// Without TLS, since the container does not know the authority of the tests.
	plain := httptest.NewServer(git.server.Config.Handler)
	t.Cleanup(plain.Close)
	c.owner.giveAccount("sales", c.loader.ID, "write", "lake.marts")
	reader := catalogClient{t: t, platform: c.platform}.another(c.owner, "analyst", "read lake")
	return dbtBuilding{c, image, git, inContainer(t, plain.URL) + "/shop/private.git", one, reader, claiming}
}

// Runs a transformation with the code under this tag. What the change does to the run spec comes last.
func (d dbtBuilding) run(t *testing.T, tag string, parameters input, changes ...func(spec map[string]any)) toolRun {
	t.Helper()
	d.claiming.Lock()
	if !slices.Contains(d.owner.targets(transformations), tag) {
		d.owner.saveTarget("POST", transformations, aTransformation(input{"name": tag, "namespace": "marts"}))
	}
	d.owner.getRun("POST", transformations+"/"+tag+"/runs")
	claimed := d.one.claim()
	d.claiming.Unlock()

	spec := claimed.Spec
	d.leadToServe(spec)
	spec["parameters"] = input{"command": "build"}
	maps.Copy(spec["parameters"].(input), parameters)
	spec["connection"] = map[string]any{
		"kind": "git", "secret": gitToken, "ref": tag, "path": "", "fields": map[string]any{"url": d.gitURL, "username": "x-access-token"},
	}
	for _, change := range changes {
		change(spec)
	}
	made := runImage(t, d.image, spec, gitToken, claimed.token())
	d.one.finish(claimed.ID, made.exitCode, "")
	return made
}

func files(texts map[string]string) fstest.MapFS {
	made := fstest.MapFS{"dbt_project.yml": {Data: []byte("name: shop\nmodels: {+materialized: table}\n")}}
	for name, text := range texts {
		made[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return made
}

func TestDbtBuildsEachKindOfModel(t *testing.T) {
	d := startDbt(t)
	const again = "{% if is_incremental() %} 'second' {% else %} 'first' {% endif %} as run"
	commit := d.git.commit(t, "private.git", "kinds", files(map[string]string{
		"packages.yml":             "packages: [{local: helpers}]",
		"helpers/dbt_project.yml":  "name: helpers",
		"helpers/macros/known.sql": "{% macro known() %} where id < 3 {% endmacro %}",
		"seeds/cities.csv":         "id,name\n1,Jakarta\n2,Medan\n3,\n",
		"models/inlined.sql":       "{{ config(materialized='ephemeral') }} select id::bigint as id, name from {{ ref('cities') }}",
		"models/plain.sql":         "select * from {{ ref('inlined') }} {{ helpers.known() }}",
		"models/appended.sql":      "{{ config(materialized='incremental', incremental_strategy='append') }} select 1 as id",
		"models/merged.sql": "{{ config(materialized='incremental', unique_key='id', incremental_strategy='merge') }} select 1 as id, " + again +
			" union all select {% if is_incremental() %} 3 {% else %} 2 {% endif %}, 'once'",
		"models/replaced.sql": "{{ config(materialized='incremental', unique_key='id', incremental_strategy='delete+insert') }} select 1 as id, " + again,
		"models/checks.yml":   "models: [{name: merged, columns: [{name: id, data_tests: [unique]}]}]",
		"snapshots/kept.yml":  "snapshots: [{name: kept, relation: ref('replaced'), config: {unique_key: id, strategy: check, check_cols: all}}]",
	}))
	want := map[string]any{"commit": commit, "nodes": map[string]any{"success": 6.0, "pass": 1.0}}
	first := d.run(t, "kinds", nil)
	first.mustSucceed(t, want)
	if want := (map[string]any{"event": "checked_out", "ref": "kinds", "commit": commit}); !reflect.DeepEqual(first.events[0], want) {
		t.Errorf("first event = %v, want %v", first.events[0], want)
	}
	var finished []string
	for _, event := range first.events[1 : len(first.events)-1] {
		finished = append(finished, fmt.Sprintf("%s %s %s %s", event["event"], event["type"], event["node"], event["status"]))
	}
	slices.Sort(finished)
	if want := []string{
		"finished model appended success", "finished model merged success", "finished model plain success", "finished model replaced success",
		"finished seed cities success", "finished snapshot kept success", "finished test unique_merged_id pass",
	}; !slices.Equal(finished, want) {
		t.Errorf("events = %q", finished)
	}
	d.reader.mustHold(t, "marts.merged", `{"id":1,"run":"first"}`, `{"id":2,"run":"once"}`)

	d.run(t, "kinds", nil).mustSucceed(t, want)
	d.reader.mustHold(t, "marts.cities", `{"id":1,"name":"Jakarta"}`, `{"id":2,"name":"Medan"}`, `{"id":3,"name":null}`)
	d.reader.mustHold(t, "marts.plain", `{"id":1,"name":"Jakarta"}`, `{"id":2,"name":"Medan"}`)
	d.reader.mustHold(t, "marts.appended", `{"id":1}`, `{"id":1}`)
	d.reader.mustHold(t, "marts.merged", `{"id":1,"run":"second"}`, `{"id":2,"run":"once"}`, `{"id":3,"run":"once"}`)
	d.reader.mustHold(t, "marts.replaced", `{"id":1,"run":"second"}`)
	if got := d.reader.rowsOf(t, "marts.kept"); len(got) != 2 || strings.Count(strings.Join(got, ""), `"dbt_valid_to":null`) != 1 {
		t.Errorf("snapshot = %q, want the old row and the new one", got)
	}
}

func TestDbtTakesItsCommandAndSelection(t *testing.T) {
	d := startDbt(t)
	commit := d.git.commit(t, "private.git", "chosen", files(map[string]string{
		"models/one.sql": "select 1 as id", "models/two.sql": "select 2 as id", "models/three.sql": "select 3 as id",
		"models/checks.yml": "models: [{name: one, columns: [{name: id, data_tests: [unique]}]}]",
	}))
	for _, test := range []struct {
		parameters input
		nodes      map[string]any
	}{
		{input{"command": "run", "select": "one two"}, map[string]any{"success": 2.0}},
		{input{"command": "test"}, map[string]any{"pass": 1.0}},
		{input{"select": "one"}, map[string]any{"success": 1.0, "pass": 1.0}},
	} {
		d.run(t, "chosen", test.parameters).mustSucceed(t, map[string]any{"commit": commit, "nodes": test.nodes})
	}
	if _, err := d.reader.inGo().LoadTable(t.Context(), []string{"marts", "three"}); err == nil {
		t.Error("a model that was not selected was built")
	}
}

func TestDbtSaysWhyItFails(t *testing.T) {
	d := startDbt(t)
	one := map[string]string{"models/one.sql": "select 1 as id"}
	connection := func(field string, value any) func(map[string]any) {
		return func(spec map[string]any) { spec["connection"].(map[string]any)[field] = value }
	}
	t.Run("with write", func(t *testing.T) {
		for name, test := range map[string]struct {
			files  map[string]string
			change func(spec map[string]any)
			want   string
			// Nil if it failed before dbt ran one.
			nodes map[string]any
		}{
			"wrong_token": {one, connection("secret", "not the token"), "the server refused the username or the token", nil},
			"no_token":    {one, connection("secret", ""), "the server asks for a token", nil},
			"no_ref":      {one, connection("ref", "none"), "at none: Remote branch none not found", nil},
			"no_project":  {one, connection("path", "dbt/shop"), "dbt/shop has no dbt_project.yml", nil},
			"no_model":    {map[string]string{"models/one.sql": "select * from {{ ref('none') }}"}, nil, "depends on a node named 'none' which was not found", nil},
			"view": {
				map[string]string{"models/one.sql": "{{ config(materialized='view') }} select 1 as id"}, nil,
				"1 of 1 nodes failed, one first: Runtime Error in model one (models/one.sql) Not implemented Error: This Iceberg REST catalog server does not support creating views",
				map[string]any{"error": 1.0},
			},
			"broken": {
				map[string]string{"models/one.sql": "select nothing", "models/two.sql": "select * from {{ ref('one') }}", "models/three.sql": "select 1 as id"}, nil,
				`1 of 3 nodes failed, one first: Runtime Error in model one (models/one.sql) Binder Error: Referenced column "nothing" was not found`,
				map[string]any{"error": 1.0, "skipped": 1.0, "success": 1.0},
			},
			"failed_test": {
				map[string]string{
					"models/four.sql":  "select 1 as id union all select 1",
					"models/check.yml": "models: [{name: four, columns: [{name: id, data_tests: [unique]}]}]",
				}, nil,
				"1 of 2 nodes failed, unique_four_id first: Got 1 result", map[string]any{"fail": 1.0, "success": 1.0},
			},
			"hook": {
				map[string]string{"models/one.sql": "select 1 as id", "dbt_project.yml": "name: shop\nmodels: {+materialized: table}\non-run-start: select nothing\n"}, nil,
				"nodes failed, shop-on-run-start-0 first: ", map[string]any{"error": 1.0, "skipped": 1.0},
			},
			"catalog_token": {one, func(spec map[string]any) { spec["catalog"].(map[string]any)["token"] = "e30.e30.e30" }, "Unauthorized", nil},
		} {
			commit := d.git.commit(t, "private.git", name, files(test.files))
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var changes []func(map[string]any)
				if test.change != nil {
					changes = append(changes, test.change)
				}
				got := d.run(t, name, nil, changes...)
				got.mustFail(t, test.want)
				if test.nodes == nil {
					return
				}
				if want := (map[string]any{"commit": commit, "nodes": test.nodes}); !reflect.DeepEqual(got.result()["result"], want) {
					t.Errorf("result = %v, want %v", got.result()["result"], want)
				}
			})
		}
	})

	d.git.commit(t, "private.git", "late", files(one))
	takeWrite := func(map[string]any) { d.owner.giveAccount("sales", d.loader.ID, "read", "lake.marts") }
	d.run(t, "late", nil, takeWrite).mustFail(t, "takes write on its namespace")
}

func TestDbtBuildsTheExampleShop(t *testing.T) {
	image := os.Getenv("CORALSPACE_TEST_DBT_IMAGE")
	if image == "" {
		t.Skip("needs Docker and the image of runners/dbt: run `just test`")
	}
	text, err := os.ReadFile("../../examples/source-postgres/shop.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Without its first statement: the user that it makes is there for the whole server.
	_, tables, _ := strings.Cut(string(text), ";\n")
	loading := startDlt(t, tables)
	loading.run(t, "orders", "append", []string{"customers", "products", "orders", "order_items"}).
		mustLoad(t, map[string]any{"raw.customers": 100.0, "raw.products": 8.0, "raw.orders": 1000.0, "raw.order_items": 3000.0})

	d := dbtOn(t, image, loading.targeting, loading.one, loading.claiming)
	commit := d.git.commit(t, "private.git", "shop", os.DirFS("../../examples/dbt-shop"))
	// By name, before there is a table.
	reader := d.reader.another(d.owner, "cashier", "read lake.marts.daily_sales")
	want := map[string]any{"commit": commit, "nodes": map[string]any{"success": 3.0, "pass": 8.0}}
	var identities []string
	for range 2 {
		d.run(t, "shop", nil).mustSucceed(t, want)
		totals, days, customers := d.reader.rowsOf(t, "marts.order_totals"), reader.rowsOf(t, "marts.daily_sales"), d.reader.rowsOf(t, "marts.customer_sales")
		if len(totals) != 1000 || len(days) != 209 || len(customers) != 100 {
			t.Errorf("rows = %d, %d, %d", len(totals), len(days), len(customers))
		}
		for _, one := range []struct {
			rows []string
			want string
		}{
			{totals, `{"customer_id":8,"items":9,"order_id":1,"ordered_at":"2026-06-01T06:00:00Z","status":"paid","total":"18"}`},
			{days, `{"day":"2026-06-01","orders":3,"total":"113.6"}`},
			{customers, `{"city":"Bandung","customer_id":1,"name":"Customer 1","orders":10,"total":"313.5"}`},
			{customers, `{"city":"Surabaya","customer_id":2,"name":"Customer 2","orders":0,"total":"0"}`},
		} {
			if !slices.Contains(one.rows, one.want) {
				t.Errorf("no row %s in %s, …", one.want, one.rows[0])
			}
		}
		loaded, err := reader.inGo().LoadTable(t.Context(), []string{"marts", "daily_sales"})
		if err != nil {
			t.Fatal(err)
		}
		identities = append(identities, loaded.Metadata().TableUUID().String())
	}
	if identities[0] == identities[1] {
		t.Error("the second run kept the table, so this does not show that the grant outlives one")
	}
}

func TestDbtRunsWithTheProfileOfItsGuide(t *testing.T) {
	d := startDbt(t)
	guide, err := os.ReadFile("../../docs/integrations/transformation/dbt.md")
	if err != nil {
		t.Fatal(err)
	}
	_, profile, _ := strings.Cut(string(guide), "`~/.dbt/profiles.yml`")
	_, profile, _ = strings.Cut(profile, "```yaml\n")
	profile, _, found := strings.Cut(profile, "```")
	if !found {
		t.Fatal("the guide has no profile")
	}
	profile = strings.ReplaceAll(profile, "http://127.0.0.1:8080", inContainer(t, d.url))

	project := files(map[string]string{"models/one.sql": "select 1 as id", "models/two.sql": "select id + 1 as id from {{ ref('one') }}"})
	project["dbt_project.yml"].Data = append(project["dbt_project.yml"].Data, "profile: shop\n"...)
	d.git.commit(t, "public.git", "local", project)
	account := d.owner.createAccount("sales", "ana")
	d.owner.giveAccount("sales", account.Account.ID, "write", "lake.dev_ana")
	const script = "mkdir /tmp/.dbt && cat > /tmp/.dbt/profiles.yml && git clone --quiet --branch local $0 /tmp/code && cd /tmp/code && dbt build"
	code, output, log := inImage(t, profile, "--env", "CORALSPACE_CLIENT_ID="+account.Account.ID, "--env", "DBT_ENV_SECRET_CORALSPACE="+account.Secret,
		"--entrypoint", "sh", d.image, "-c", script, strings.Replace(d.gitURL, "private", "public", 1))
	if code != 0 {
		t.Fatalf("exit code %d\n%s%s", code, output, log)
	}
	d.reader.mustHold(t, "dev_ana.two", `{"id":2}`)
}
