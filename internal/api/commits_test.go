package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type tableState struct {
	MetadataLocation string `json:"metadata-location"`
	Metadata         struct {
		Version    int    `json:"format-version"`
		UUID       string `json:"table-uuid"`
		Location   string
		Sequence   int64  `json:"last-sequence-number"`
		Current    *int64 `json:"current-snapshot-id"`
		Schema     int    `json:"current-schema-id"`
		Properties map[string]string
		Schemas    []struct {
			ID     int `json:"schema-id"`
			Fields []struct{ Name string }
		}
		Snapshots []struct {
			ID           int64  `json:"snapshot-id"`
			ManifestList string `json:"manifest-list"`
		}
		Replaced []struct {
			File string `json:"metadata-file"`
		} `json:"metadata-log"`
	}
}

func (s tableState) snapshots() []int64 {
	ids := []int64{}
	for _, one := range s.Metadata.Snapshots {
		ids = append(ids, one.ID)
	}
	return ids
}

func (s tableState) columns() []string {
	names := []string{}
	for _, schema := range s.Metadata.Schemas {
		if schema.ID == s.Metadata.Schema {
			for _, field := range schema.Fields {
				names = append(names, field.Name)
			}
		}
	}
	return names
}

type tableChange struct {
	path                  string
	requirements, updates []input
}

func (c tableChange) body() input {
	namespace, name, _ := strings.Cut(c.path, ".")
	return input{
		"identifier":   input{"namespace": []string{namespace}, "name": name},
		"requirements": append([]input{}, c.requirements...),
		"updates":      append([]input{}, c.updates...),
	}
}

func (c catalogClient) mustGiveState(got answer) tableState {
	c.t.Helper()
	var state tableState
	if err := json.Unmarshal([]byte(got.body), &state); err != nil || got.status != http.StatusOK {
		c.t.Fatalf("answer = %d %s, want a table", got.status, got.body)
	}
	return state
}

func (c catalogClient) state(path string) tableState {
	c.t.Helper()
	return c.mustGiveState(c.tryLoad(path))
}

func (c catalogClient) tryCommit(change tableChange) answer {
	c.t.Helper()
	namespace, name, _ := strings.Cut(change.path, ".")
	return c.send("POST", "/"+namespace+"/tables/"+name, change.body())
}

func (c catalogClient) commit(change tableChange) tableState {
	c.t.Helper()
	return c.mustGiveState(c.tryCommit(change))
}

func (c catalogClient) tryTransaction(changes ...tableChange) answer {
	c.t.Helper()
	bodies := []input{}
	for _, change := range changes {
		bodies = append(bodies, change.body())
	}
	return c.sendTransaction(input{"table-changes": bodies})
}

func (c catalogClient) sendTransaction(body any) answer {
	c.t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.platform.sendToCatalog(c.t, c.token, "POST", c.prefix+"/transactions/commit", string(text))
}

func (c catalogClient) mustCommitTransaction(changes ...tableChange) {
	c.t.Helper()
	if got := c.tryTransaction(changes...); got.status != http.StatusNoContent || got.body != "" {
		c.t.Fatalf("commit = %d %s", got.status, got.body)
	}
}

func (c catalogClient) waysToCommit() map[string]func(tableChange) answer {
	return map[string]func(tableChange) answer{
		"table":       c.tryCommit,
		"transaction": func(change tableChange) answer { return c.tryTransaction(change) },
	}
}

func setProperty(path, key, value string) tableChange {
	return tableChange{path, nil, []input{{"action": "set-properties", "updates": input{key: value}}}}
}

func (c catalogClient) appendTo(path string) tableChange {
	c.t.Helper()
	metadata := c.state(path).Metadata
	id := rand.Int64()
	return tableChange{path,
		[]input{
			{"type": "assert-table-uuid", "uuid": metadata.UUID},
			{"type": "assert-ref-snapshot-id", "ref": "main", "snapshot-id": metadata.Current},
		},
		addSnapshot(metadata.Location, id, metadata.Sequence+1, metadata.Current, "main"),
	}
}

func addSnapshot(location string, id, sequence int64, parent *int64, branch string) []input {
	snapshot := input{
		"snapshot-id": id, "sequence-number": sequence, "timestamp-ms": time.Now().UnixMilli(), "schema-id": 0,
		"manifest-list": fmt.Sprintf("%s/metadata/snap-%d.avro", location, id), "summary": input{"operation": "append"},
	}
	if parent != nil {
		snapshot["parent-snapshot-id"] = *parent
	}
	return []input{
		{"action": "add-snapshot", "snapshot": snapshot},
		{"action": "set-snapshot-ref", "ref-name": branch, "type": "branch", "snapshot-id": id},
	}
}

func (c tableChange) snapshot() int64 {
	for _, update := range c.updates {
		if snapshot, ok := update["snapshot"].(input); ok {
			return snapshot["snapshot-id"].(int64)
		}
	}
	return 0
}

func (c tableChange) with(updates ...input) tableChange {
	c.updates = append(slices.Clone(c.updates), updates...)
	return c
}

// Finishes a staged create as DuckDB does, which names the first schema by its number.
func finish(path, location, uuid string) tableChange {
	_, name, _ := strings.Cut(path, ".")
	return tableChange{path, []input{{"type": "assert-create"}}, []input{
		{"action": "assign-uuid", "uuid": uuid},
		{"action": "upgrade-format-version", "format-version": 2},
		{"action": "add-schema", "schema": orders(name, nil)["schema"], "last-column-id": 2},
		{"action": "set-current-schema", "schema-id": 0},
		{"action": "add-spec", "spec": input{"spec-id": 0, "fields": []input{}}},
		{"action": "set-default-spec", "spec-id": 0},
		{"action": "add-sort-order", "sort-order": input{"order-id": 0, "fields": []input{}}},
		{"action": "set-default-sort-order", "sort-order-id": 0},
		{"action": "set-location", "location": location},
	}}
}

func (c catalogClient) stage(path string) tableChange {
	c.t.Helper()
	namespace, name, _ := strings.Cut(path, ".")
	staged := c.mustGiveTable(c.tryTable(namespace, name, input{"stage-create": true}))
	return finish(path, staged.Metadata.Location, staged.Metadata.UUID)
}

func TestClientCommitsToATable(t *testing.T) {
	owner, loader := startWithNamespace(t)
	made := loader.createTable("raw", "orders")
	first := loader.appendTo("raw.orders")
	got := loader.tryCommit(first)
	committed := loader.mustGiveState(got)

	if !slices.Equal(committed.snapshots(), []int64{first.snapshot()}) || *committed.Metadata.Current != first.snapshot() {
		t.Errorf("snapshots = %v, the current one %v, want %d", committed.snapshots(), committed.Metadata.Current, first.snapshot())
	}
	if committed.Metadata.UUID != made.Metadata.UUID || committed.Metadata.Location != made.Metadata.Location {
		t.Errorf("the table is now %+v, it was %+v", committed.Metadata, made.Metadata)
	}
	if !strings.HasPrefix(committed.MetadataLocation, made.Metadata.Location+"/metadata/00001-") {
		t.Errorf("metadata-location = %q", committed.MetadataLocation)
	}
	if replaced := committed.Metadata.Replaced; len(replaced) != 1 || replaced[0].File != *made.MetadataLocation {
		t.Errorf("metadata-log = %+v, want %s", replaced, *made.MetadataLocation)
	}
	var answered struct{ Metadata json.RawMessage }
	if err := json.Unmarshal([]byte(got.body), &answered); err != nil {
		t.Fatal(err)
	}
	if saved := loader.content(committed.MetadataLocation); saved != string(answered.Metadata) {
		t.Errorf("the metadata file holds %s, the answer %s", saved, answered.Metadata)
	}
	if loaded := loader.state("raw.orders"); !reflect.DeepEqual(loaded, committed) {
		t.Errorf("loaded %+v, committed %+v", loaded, committed)
	}

	second := loader.appendTo("raw.orders")
	loader.commit(second)
	if got := loader.state("raw.orders").snapshots(); !slices.Equal(got, []int64{first.snapshot(), second.snapshot()}) {
		t.Errorf("snapshots = %v", got)
	}
	// Whoever reads the table as it was keeps its metadata.
	loader.content(*made.MetadataLocation)
	loader.content(committed.MetadataLocation)
	if page := owner.table("lake.raw.orders"); len(page.Snapshots) != 2 || page.Current == nil || page.Current.Operation != "append" {
		t.Errorf("the table's page shows %+v", page)
	}
}

func (c catalogClient) content(location string) string {
	c.t.Helper()
	return c.storage.content(c.t, c.bucket(), strings.TrimPrefix(location, c.place("")))
}

func TestTransactionCommitsToSeveralTables(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	paths := []string{"raw.orders", "marts.orders", "raw.customers"}
	var changes []tableChange
	for _, path := range paths {
		namespace, name, _ := strings.Cut(path, ".")
		loader.createTable(namespace, name)
		changes = append(changes, loader.appendTo(path))
	}
	loader.mustCommitTransaction(changes...)
	for i, path := range paths {
		state := loader.state(path)
		if !slices.Equal(state.snapshots(), []int64{changes[i].snapshot()}) {
			t.Errorf("snapshots of %s = %v, want %d", path, state.snapshots(), changes[i].snapshot())
		}
		loader.content(state.MetadataLocation)
	}
}

func TestCommitThatChangesNothingWritesNothing(t *testing.T) {
	_, loader := startWithNamespace(t)
	made := loader.createTable("raw", "orders")
	files := loader.storage.files(t, loader.bucket())
	for _, updates := range [][]input{nil, {{"action": "set-location", "location": made.Metadata.Location}}} {
		if got := loader.commit(tableChange{"raw.orders", nil, updates}); got.MetadataLocation != *made.MetadataLocation {
			t.Errorf("metadata-location = %q, it was %q", got.MetadataLocation, *made.MetadataLocation)
		}
	}
	loader.mustCommitTransaction()
	loader.mustHaveFiles(files...)
}

func TestFailedRequirementRefusesTheCommit(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	loader.createTable("raw", "customers")
	loader.commit(loader.appendTo("raw.orders"))
	before, neighbour := loader.state("raw.orders"), loader.state("raw.customers")
	files := loader.storage.files(t, loader.bucket())

	for name, requirement := range map[string]input{
		"a table to create":        {"type": "assert-create"},
		"another UUID":             {"type": "assert-table-uuid", "uuid": "9c12d441-03fe-4693-9a96-a0705ddf69c1"},
		"another snapshot":         {"type": "assert-ref-snapshot-id", "ref": "main", "snapshot-id": 1},
		"no snapshot":              {"type": "assert-ref-snapshot-id", "ref": "main", "snapshot-id": nil},
		"a branch that is not":     {"type": "assert-ref-snapshot-id", "ref": "audit", "snapshot-id": *before.Metadata.Current},
		"another schema":           {"type": "assert-current-schema-id", "current-schema-id": 1},
		"another last column":      {"type": "assert-last-assigned-field-id", "last-assigned-field-id": 9},
		"another last partition":   {"type": "assert-last-assigned-partition-id", "last-assigned-partition-id": 1009},
		"another partition spec":   {"type": "assert-default-spec-id", "default-spec-id": 1},
		"another order of sorting": {"type": "assert-default-sort-order-id", "default-sort-order-id": 1},
	} {
		t.Run(name, func(t *testing.T) {
			change := setProperty("raw.orders", "owner", "Ana")
			change.requirements = []input{{"type": "assert-table-uuid", "uuid": before.Metadata.UUID}, requirement}
			got := loader.tryCommit(change)
			mustBeIcebergError(t, got, 409, "CommitFailedException")
			if !strings.Contains(got.body, "lake.raw.orders") {
				t.Errorf("%s does not name the table", got.body)
			}
			// In the order of their names, customers comes first.
			mustBeIcebergError(t, loader.tryTransaction(loader.appendTo("raw.customers"), change), 409, "CommitFailedException")
		})
	}
	if got := loader.state("raw.orders"); !reflect.DeepEqual(got, before) {
		t.Errorf("the table is now %+v, it was %+v", got, before)
	}
	if got := loader.state("raw.customers"); !reflect.DeepEqual(got, neighbour) {
		t.Errorf("the other table is now %+v, it was %+v", got, neighbour)
	}
	loader.mustHaveFiles(files...)
}

func TestWriterBehindAnotherBranchMayTryAgain(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	loader.commit(loader.appendTo("raw.orders"))
	metadata := loader.state("raw.orders").Metadata
	audit := tableChange{"raw.orders",
		[]input{{"type": "assert-ref-snapshot-id", "ref": "audit", "snapshot-id": nil}},
		addSnapshot(metadata.Location, rand.Int64(), metadata.Sequence+1, metadata.Current, "audit"),
	}
	loader.commit(loader.appendTo("raw.orders"))
	for way, commit := range loader.waysToCommit() {
		t.Run(way, func(t *testing.T) {
			mustBeIcebergError(t, commit(audit), 409, "CommitFailedException")
		})
	}
}

func TestCommitThatCannotBeMadeIsRefused(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTableAt("raw", "orders", "raw/orders")
	loader.createTableAt("raw", "customers", "raw/customers")
	loader.commit(loader.appendTo("raw.orders"))
	loader.commit(loader.appendTo("raw.orders"))
	before := loader.state("raw.orders")
	files := loader.storage.files(t, loader.bucket())
	location := before.Metadata.Location
	current := *before.Metadata.Current

	for name, change := range map[string]tableChange{
		"an unknown update":               {updates: []input{{"action": "make-coffee"}}},
		"an update of nothing":            {updates: []input{{}}},
		"an unknown requirement":          {requirements: []input{{"type": "assert-coffee"}}},
		"a requirement without its value": {requirements: []input{{"type": "assert-table-uuid"}}},
		"another UUID":                    {updates: []input{{"action": "assign-uuid", "uuid": "9c12d441-03fe-4693-9a96-a0705ddf69c1"}}},
		"another table's place":           {updates: []input{{"action": "set-location", "location": loader.place("raw/customers")}}},
		"a place around all":              {updates: []input{{"action": "set-location", "location": loader.place("raw")}}},
		"a place of its own":              {updates: []input{{"action": "set-location", "location": loader.place("raw/elsewhere")}}},
		"a schema that is not":            {updates: []input{{"action": "set-current-schema", "schema-id": 9}}},
		"a snapshot that is not":          {updates: []input{{"action": "set-snapshot-ref", "ref-name": "main", "type": "branch", "snapshot-id": 9}}},
		"an older version":                {updates: []input{{"action": "upgrade-format-version", "format-version": 1}}},
		"a reserved property":             {updates: []input{{"action": "set-properties", "updates": input{"format-version": "3"}}}},
		"the current snapshot away":       {updates: []input{{"action": "remove-snapshots", "snapshot-ids": []int64{current}}}},
		// Its sequence number lies behind that of the others, and nobody could read the table any more.
		"a snapshot from the past": {updates: addSnapshot(location, rand.Int64(), 1, nil, "audit")},
	} {
		t.Run(name, func(t *testing.T) {
			change.path = "raw.orders"
			for way, commit := range loader.waysToCommit() {
				t.Run(way, func(t *testing.T) { mustBeIcebergError(t, commit(change), 400, "BadRequestException") })
			}
		})
	}
	twice := setProperty("raw.orders", "owner", "Ana")
	mustBeIcebergError(t, loader.tryTransaction(twice, setProperty("raw.customers", "owner", "Ana"), twice), 400, "BadRequestException")
	for name, body := range map[string]any{
		"a text":          "orders",
		"a list":          []input{},
		"changes of text": input{"table-changes": "orders"},
		"no table":        input{"table-changes": []input{{"requirements": []input{}, "updates": []input{}}}},
		"two levels": input{"table-changes": []input{{
			"identifier": input{"namespace": []string{"raw", "shop"}, "name": "orders"}, "requirements": []input{}, "updates": []input{}}}},
	} {
		t.Run(name, func(t *testing.T) { mustBeIcebergError(t, loader.sendTransaction(body), 400, "BadRequestException") })
	}
	if got := loader.state("raw.orders"); !reflect.DeepEqual(got, before) {
		t.Errorf("the table is now %+v, it was %+v", got, before)
	}
	loader.mustHaveFiles(files...)
}

func TestCommitMayBeLargerThanAMegabyte(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	description := strings.Repeat("x", 2<<20)
	if got := loader.commit(setProperty("raw.orders", "description", description)); got.Metadata.Properties["description"] != description {
		t.Error("the property is not saved")
	}
}

func TestCommitTakesWriteOnEachOfItsTables(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	for _, name := range []string{"customers", "orders", "revenue"} {
		loader.createTable("raw", name)
	}
	loader.createTable("marts", "revenue")
	writer := loader.another(owner, "writer", "write lake.raw.orders", "write lake.marts", "read lake.raw.customers", "write lake.raw.future")
	files := loader.storage.files(t, loader.bucket())

	for path, want := range map[string]struct {
		status int
		kind   string
	}{
		"raw.customers":  {403, "ForbiddenException"},
		"raw.revenue":    {404, "NoSuchTableException"},
		"raw.nothing":    {404, "NoSuchTableException"},
		"raw.future":     {404, "NoSuchTableException"},
		"raw.Orders":     {404, "NoSuchTableException"},
		"nothing.orders": {404, "NoSuchTableException"},
	} {
		t.Run(path, func(t *testing.T) {
			change := setProperty(path, "owner", "Ana")
			mustBeIcebergError(t, writer.tryCommit(change), want.status, want.kind)
			for _, changes := range [][]tableChange{
				{change}, {setProperty("raw.orders", "owner", "Ana"), change}, {change, setProperty("marts.revenue", "owner", "Ana")},
			} {
				mustBeIcebergError(t, writer.tryTransaction(changes...), want.status, want.kind)
			}
		})
	}
	if refused := writer.tryCommit(setProperty("raw.customers", "owner", "Ana")); !strings.Contains(refused.body, "lake.raw.customers takes write") {
		t.Errorf("%s does not say what is missing", refused.body)
	}
	hidden, missing := writer.tryCommit(setProperty("raw.revenue", "owner", "Ana")), writer.tryCommit(setProperty("raw.nothing", "owner", "Ana"))
	if hidden.body != missing.body {
		t.Errorf("a hidden table = %s, one that is not there = %s", hidden.body, missing.body)
	}
	loader.mustHaveFiles(files...)

	writer.mustCommitTransaction(setProperty("raw.orders", "owner", "Ana"), setProperty("marts.revenue", "owner", "Ana"))
	writer.commit(setProperty("raw.orders", "owner", "Budi"))
	stranger := loader.another(owner, "stranger", "write archive")
	mustBeIcebergError(t, stranger.tryCommit(setProperty("raw.orders", "owner", "Ana")), 404, "NoSuchWarehouseException")
	mustBeIcebergError(t, stranger.tryTransaction(setProperty("raw.orders", "owner", "Ana")), 404, "NoSuchWarehouseException")
}

func TestCommitThatLandedIsNotMadeAgain(t *testing.T) {
	_, loader := startWithNamespace(t)
	for _, name := range []string{"customers", "orders"} {
		loader.createTable("raw", name)
	}
	land := func(changes ...tableChange) {
		t.Helper()
		loader.mustCommitTransaction(changes...)
	}
	// As when its answer was lost.
	again := func(t *testing.T, changes ...tableChange) {
		t.Helper()
		before := []tableState{}
		for _, change := range changes {
			before = append(before, loader.state(change.path))
		}
		files := loader.storage.files(t, loader.bucket())
		loader.mustCommitTransaction(changes...)
		if len(changes) == 1 {
			if got := loader.commit(changes[0]); !reflect.DeepEqual(got, before[0]) {
				t.Errorf("answer = %+v, want the table as it is, %+v", got, before[0])
			}
		}
		for i, change := range changes {
			if got := loader.state(change.path); !reflect.DeepEqual(got, before[i]) {
				t.Errorf("%s is now %+v, it was %+v", change.path, got, before[i])
			}
		}
		loader.mustHaveFiles(files...)
	}

	t.Run("at once", func(t *testing.T) {
		change := loader.appendTo("raw.orders")
		land(change)
		again(t, change)
	})
	t.Run("after another commit", func(t *testing.T) {
		change := loader.appendTo("raw.orders")
		land(change)
		land(loader.appendTo("raw.orders"))
		again(t, change)
	})
	t.Run("without a requirement", func(t *testing.T) {
		change := loader.appendTo("raw.orders")
		change.requirements = nil
		land(change)
		again(t, change)
	})
	t.Run("to several tables", func(t *testing.T) {
		changes := []tableChange{loader.appendTo("raw.orders"), loader.appendTo("raw.customers")}
		land(changes...)
		land(loader.appendTo("raw.customers"))
		again(t, changes...)
	})
	t.Run("with a table that got no snapshot", func(t *testing.T) {
		changes := []tableChange{loader.appendTo("raw.orders"), setProperty("raw.customers", "owner", "Ana")}
		land(changes...)
		land(setProperty("raw.customers", "owner", "Budi"))
		again(t, changes...)
	})
	t.Run("that made its table", func(t *testing.T) {
		change := loader.stage("raw.made")
		change = change.with(addSnapshot(change.updates[len(change.updates)-1]["location"].(string), rand.Int64(), 1, nil, "main")...)
		land(change)
		again(t, change)
	})
}

func TestCommitThatDidNotLandIsRefused(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "customers")
	loader.createTable("raw", "orders")
	landed, stale := loader.appendTo("raw.orders"), loader.appendTo("raw.orders")
	loader.commit(landed)
	sameID := loader.appendTo("raw.orders")
	sameID.requirements = landed.requirements
	sameID.updates = addSnapshot(loader.place("raw/elsewhere"), landed.snapshot(), 1, nil, "main")
	schema := tableChange{"raw.orders", landed.requirements, []input{{"action": "set-properties", "updates": input{"owner": "Ana"}}}}
	staleToo := stale.with(landed.updates[0])

	for name, changes := range map[string][]tableChange{
		"another writer's snapshot":                 {stale},
		"a snapshot of the same id":                 {sameID},
		"no snapshot":                               {schema},
		"one of two snapshots":                      {staleToo},
		"a snapshot in one of two tables":           {landed, loader.appendTo("raw.customers")},
		"a snapshot, and a table that is not there": {landed, loader.stage("raw.made").with(addSnapshot(loader.place("raw/made"), 7, 1, nil, "main")...)},
	} {
		t.Run(name, func(t *testing.T) {
			mustBeIcebergError(t, loader.tryTransaction(changes...), 409, "CommitFailedException")
			if len(changes) == 1 {
				mustBeIcebergError(t, loader.tryCommit(changes[0]), 409, "CommitFailedException")
			}
		})
	}
	if got := loader.state("raw.orders").snapshots(); !slices.Equal(got, []int64{landed.snapshot()}) {
		t.Errorf("snapshots = %v, want %d", got, landed.snapshot())
	}
	if got := loader.state("raw.customers").snapshots(); len(got) != 0 {
		t.Errorf("the other table has the snapshots %v", got)
	}
	loader.mustHaveTables("raw", "customers", "orders")
}

func TestCommitFinishesAStagedCreate(t *testing.T) {
	_, loader := startWithNamespace(t)
	ways := loader.waysToCommit()
	for _, way := range slices.Sorted(maps.Keys(ways)) {
		t.Run(way, func(t *testing.T) {
			path := "raw.from_" + way
			change := loader.stage(path)
			location := change.updates[len(change.updates)-1]["location"].(string)
			snapshot := rand.Int64()
			got := ways[way](change.with(addSnapshot(location, snapshot, 1, nil, "main")...))
			if got.status >= 300 {
				t.Fatalf("finish = %d %s", got.status, got.body)
			}
			made := loader.state(path)
			if made.Metadata.UUID != change.updates[0]["uuid"] || made.Metadata.Location != location || made.Metadata.Version != 2 {
				t.Errorf("table = %+v, staged at %s", made.Metadata, location)
			}
			if !slices.Equal(made.columns(), []string{"order_id", "status"}) || !slices.Equal(made.snapshots(), []int64{snapshot}) {
				t.Errorf("columns = %q, snapshots = %v", made.columns(), made.snapshots())
			}
			if !strings.HasPrefix(made.MetadataLocation, location+"/metadata/00000-") {
				t.Errorf("metadata-location = %q", made.MetadataLocation)
			}
			loader.content(made.MetadataLocation)
			loader.commit(loader.appendTo(path))
		})
	}

	// As Java's clients do.
	last := loader.stage("raw.of_the_last")
	last.updates[3] = input{"action": "set-current-schema", "schema-id": -1}
	if got := loader.commit(last).columns(); !slices.Equal(got, []string{"order_id", "status"}) {
		t.Errorf("columns = %q", got)
	}
}

func TestStagedCreateThatCannotBeFinishedIsRefused(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	taken := loader.stage("raw.taken")
	loader.createTableAt("raw", "taken", "raw/taken")
	files := loader.storage.files(t, loader.bucket())
	const uuid = "9c12d441-03fe-4693-9a96-a0705ddf69c1"
	at := func(path string) tableChange { return finish("raw.orders", loader.place(path), uuid) }
	without := func(action string) tableChange {
		change := at("raw/orders")
		change.updates = slices.DeleteFunc(change.updates, func(one input) bool { return one["action"] == action })
		return change
	}
	unasserted := at("raw/orders")
	unasserted.requirements = nil
	contrary := at("raw/orders")
	contrary.requirements = append(contrary.requirements, input{"type": "assert-table-uuid", "uuid": uuid})
	noVersion := without("upgrade-format-version")
	noVersion.updates = slices.DeleteFunc(noVersion.updates, func(one input) bool { return one["action"] == "assign-uuid" })

	for name, test := range map[string]struct {
		change tableChange
		status int
		kind   string
	}{
		"when the name was taken since":    {taken, 409, "CommitFailedException"},
		"without asserting that it is new": {unasserted, 404, "NoSuchTableException"},
		"with a requirement on a table":    {contrary, 409, "CommitFailedException"},
		"in a namespace that is not there": {finish("nothing.orders", loader.place("nothing/orders"), uuid), 404, "NoSuchNamespaceException"},
		"by a bad name":                    {finish("raw.Orders", loader.place("raw/orders"), uuid), 400, "BadRequestException"},
		"in another table's place":         {at("raw/taken"), 400, "BadRequestException"},
		"inside another table's place":     {at("raw/taken/data"), 400, "BadRequestException"},
		"in another namespace's place":     {at("marts/orders"), 400, "BadRequestException"},
		"around all tables":                {at("raw"), 400, "BadRequestException"},
		"in a place for many keys":         {at("raw/*"), 400, "BadRequestException"},
		"without a place":                  {without("set-location"), 400, "BadRequestException"},
		"without a schema":                 {without("add-schema"), 400, "BadRequestException"},
		"without a partition spec":         {without("add-spec"), 400, "BadRequestException"},
		"without a UUID":                   {noVersion, 400, "BadRequestException"},
	} {
		t.Run(name, func(t *testing.T) {
			for way, commit := range loader.waysToCommit() {
				t.Run(way, func(t *testing.T) { mustBeIcebergError(t, commit(test.change), test.status, test.kind) })
			}
		})
	}
	t.Run("two in one place", func(t *testing.T) {
		got := loader.tryTransaction(at("raw/orders"), finish("raw.orders_2", loader.place("raw/orders/2"), "9c12d441-03fe-4693-9a96-a0705ddf69c2"))
		mustBeIcebergError(t, got, 400, "BadRequestException")
	})
	loader.mustHaveTables("raw", "taken")
	loader.mustHaveFiles(files...)
}

func TestFinishingAStagedCreateTakesWriteOnTheNamespace(t *testing.T) {
	owner, loader := startWithNamespace(t)
	i := 0
	for grant, want := range map[string]struct {
		status int
		kind   string
	}{
		"write lake.raw": {200, ""}, "write lake": {200, ""},
		"read lake.raw": {403, "ForbiddenException"}, "write lake.raw.orders": {403, "ForbiddenException"},
		"write lake.raw.customers": {404, "NoSuchTableException"}, "write lake.marts": {404, "NoSuchTableException"},
	} {
		i++
		client := loader.another(owner, fmt.Sprintf("client_%d", i), grant)
		t.Run(grant, func(t *testing.T) {
			got := client.tryCommit(loader.stage("raw.orders"))
			if want.status != http.StatusOK {
				mustBeIcebergError(t, got, want.status, want.kind)
				loader.mustHaveTables("raw")
				return
			}
			loader.mustGiveState(got)
			loader.dropTable("raw.orders")
		})
	}
}

func TestEveryAcknowledgedCommitOfManyWritersStays(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	loader.createTable("raw", "customers")
	const writers, each = 8, 5
	acknowledged := make([][]int64, writers)
	var refused atomic.Int64
	var running sync.WaitGroup
	for writer := range writers {
		running.Go(func() {
			for len(acknowledged[writer]) < each {
				change := loader.appendTo("raw.orders")
				var got answer
				switch writer % 4 {
				case 0, 1:
					got = loader.tryCommit(change)
				// Two that name their tables in opposite orders must not wait for each other.
				case 2:
					got = loader.tryTransaction(change, setProperty("raw.customers", "writer", fmt.Sprint(writer)))
				case 3:
					got = loader.tryTransaction(setProperty("raw.customers", "writer", fmt.Sprint(writer)), change)
				}
				switch got.status {
				case http.StatusOK, http.StatusNoContent:
					acknowledged[writer] = append(acknowledged[writer], change.snapshot())
				case http.StatusConflict:
					refused.Add(1)
				default:
					t.Errorf("commit = %d %s", got.status, got.body)
					return
				}
			}
		})
	}
	running.Wait()
	want := slices.Sorted(slices.Values(slices.Concat(acknowledged...)))
	state := loader.state("raw.orders")
	if got := slices.Sorted(slices.Values(state.snapshots())); !slices.Equal(got, want) || len(got) != writers*each {
		t.Errorf("the table has %d snapshots, %d were acknowledged", len(got), len(want))
	}
	if state.Metadata.Sequence != writers*each {
		t.Errorf("last-sequence-number = %d", state.Metadata.Sequence)
	}
	if refused.Load() == 0 {
		t.Error("no two writers met")
	}
}

func TestTableDroppedWhileItIsCommittedToLeavesNoFiles(t *testing.T) {
	_, loader := startWithNamespace(t)
	// One try can pass by luck.
	for range 8 {
		loader.createTable("raw", "orders")
		change := loader.appendTo("raw.orders")
		var committed, dropped answer
		var requests sync.WaitGroup
		requests.Go(func() { committed = loader.tryCommit(change) })
		requests.Go(func() { dropped = loader.tryDrop("raw.orders") })
		requests.Wait()
		if dropped.status != http.StatusNoContent || committed.status != http.StatusOK && committed.status != http.StatusNotFound {
			t.Fatalf("commit = %d %s, drop = %d %s", committed.status, committed.body, dropped.status, dropped.body)
		}
		loader.mustHaveFiles()
	}
}

func TestNamespaceDroppedWhileAStagedCreateIsFinishedKeepsNoTable(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	loader.createTable("marts", "revenue")
	// One try can pass by luck.
	for range 8 {
		create, other := loader.stage("raw.orders"), setProperty("marts.revenue", "owner", "Ana")
		var created, dropped answer
		var requests sync.WaitGroup
		requests.Go(func() { created = loader.tryTransaction(create, other) })
		requests.Go(func() { dropped = loader.send("DELETE", "/raw", nil) })
		requests.Wait()
		switch {
		case created.status == http.StatusNoContent && dropped.status == http.StatusConflict:
			loader.dropTable("raw.orders")
		case created.status == http.StatusNotFound && dropped.status == http.StatusNoContent:
			loader.createNamespace("raw")
			loader.mustHaveTables("raw")
		default:
			t.Fatalf("commit = %d %s, drop = %d %s", created.status, created.body, dropped.status, dropped.body)
		}
	}
}

func TestCommitThatMakesATableAndARenameDoNotBlockEachOther(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	// One try can pass by luck.
	for range 8 {
		create, other := loader.stage("raw.made"), setProperty("raw.orders", "owner", "Ana")
		var committed, renamed answer
		var requests sync.WaitGroup
		requests.Go(func() { committed = loader.tryTransaction(create, other) })
		requests.Go(func() { renamed = loader.tryRename("raw.orders", "raw.renamed") })
		requests.Wait()
		if renamed.status != http.StatusNoContent || committed.status != http.StatusNoContent && committed.status != http.StatusNotFound {
			t.Fatalf("commit = %d %s, rename = %d %s", committed.status, committed.body, renamed.status, renamed.body)
		}
		if committed.status == http.StatusNoContent {
			loader.dropTable("raw.made")
		}
		loader.tryRename("raw.renamed", "raw.orders")
	}
}

func TestCommitThatCannotStoreItsMetadataChangesNothing(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "customers")
	loader.createTable("raw", "orders")
	changes := []tableChange{loader.appendTo("raw.customers"), loader.appendTo("raw.orders")}
	before := []tableState{loader.state("raw.customers"), loader.state("raw.orders")}
	for refused := range 2 {
		var written atomic.Int64
		loader.storage.proxy.refuses = func(r *http.Request) bool {
			return isObjectCall("PUT")(r) && written.Add(1) > int64(refused)
		}
		got := loader.tryTransaction(changes...)
		loader.storage.proxy.refuses = nil
		mustBeIcebergError(t, got, 500, "InternalServerError")
		for i, change := range changes {
			if state := loader.state(change.path); !reflect.DeepEqual(state, before[i]) {
				t.Errorf("%s is now %+v, it was %+v", change.path, state, before[i])
			}
		}
	}
	loader.mustCommitTransaction(changes...)
}

func TestCommitGoesOnWhenTheClientGoesAway(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	change := loader.appendTo("raw.orders")
	body, err := json.Marshal(change.body())
	if err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	loader.storage.proxy.refuses = func(r *http.Request) bool {
		if isObjectCall("PUT")(r) {
			leave()
			// The time in which serve learns that the client is gone.
			time.Sleep(200 * time.Millisecond)
		}
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", loader.platform.url+"/iceberg/v1/"+loader.prefix+"/namespaces/raw/tables/orders", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+loader.token)
	req.Header.Set("Content-Type", "application/json")
	if res, err := http.DefaultClient.Do(req); err == nil {
		_ = res.Body.Close()
		t.Fatalf("the client got %d", res.StatusCode)
	}
	for deadline := time.Now().Add(5 * time.Second); len(loader.state("raw.orders").snapshots()) != 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the commit did not land")
		}
	}
	loader.commit(change)
}

type databaseProxy struct {
	url string
	// Loses the next COMMIT, before or after PostgreSQL gets it.
	loses atomic.Pointer[string]
}

const beforeIt, afterIt = "before", "after"

func startDatabaseProxy(t *testing.T, databaseURL string) *databaseProxy {
	t.Helper()
	database, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	server := database.Host
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	database.Host = listener.Addr().String()
	proxy := &databaseProxy{url: database.String()}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go proxy.pass(client, server)
		}
	}()
	return proxy
}

func (p *databaseProxy) pass(client net.Conn, address string) {
	defer func() { _ = client.Close() }()
	server, err := net.Dial("tcp", address)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	var cut atomic.Bool
	go func() {
		defer func() { _ = client.Close() }()
		answer := make([]byte, 32<<10)
		for {
			n, err := server.Read(answer)
			if err != nil || cut.Load() {
				return
			}
			if _, err := client.Write(answer[:n]); err != nil {
				return
			}
		}
	}()
	sent := make([]byte, 32<<10)
	for {
		n, err := client.Read(sent)
		if err != nil {
			return
		}
		if bytes.HasSuffix(sent[:n], []byte("commit\x00")) {
			if when := p.loses.Swap(nil); when != nil {
				if *when == beforeIt {
					return
				}
				cut.Store(true)
			}
		}
		if _, err := io.Copy(server, bytes.NewReader(sent[:n])); err != nil {
			return
		}
	}
}

func TestCommitThatTheDatabaseDoesNotConfirmIsOfUnknownEnd(t *testing.T) {
	_, loader := startWithNamespace(t)
	proxy := startDatabaseProxy(t, loader.platform.databaseURL)
	// Another serve on the same database.
	loader.platform = start(t, settings{databaseURL: proxy.url, publicURL: loader.platform.url, storage: loader.storage.forServe(t)})
	loader.createTable("raw", "orders")
	for when, landed := range map[string]bool{beforeIt: false, afterIt: true} {
		for way, commit := range loader.waysToCommit() {
			t.Run(when+" "+way, func(t *testing.T) {
				before := loader.state("raw.orders").snapshots()
				change := loader.appendTo("raw.orders")
				proxy.loses.Store(&when)
				mustBeIcebergError(t, commit(change), 503, "CommitStateUnknownException")
				if got := loader.state("raw.orders").snapshots(); slices.Contains(got, change.snapshot()) != landed {
					t.Errorf("snapshots = %v, the commit's is %d, landed: %t", got, change.snapshot(), landed)
				}
				if got := commit(change); got.status >= 300 {
					t.Errorf("commit again = %d %s", got.status, got.body)
				}
				if got := loader.state("raw.orders").snapshots(); !slices.Equal(got, append(before, change.snapshot())) {
					t.Errorf("snapshots = %v, want %v and %d", got, before, change.snapshot())
				}
			})
		}
	}
}

func TestCommitToARegisteredTableNumbersItsMetadataOn(t *testing.T) {
	_, loader := startWithNamespace(t)
	for file, want := range map[string]string{"00004-x.metadata.json": "00005-", "v3.metadata.json": "00000-", "metadata.json": "00000-"} {
		location := loader.place("raw/orders")
		loader.putJSON("raw/orders/metadata/"+file, loader.metadataFile(location))
		loader.mustGiveTable(loader.tryRegister("raw", "orders", location+"/metadata/"+file))
		if got := loader.commit(loader.appendTo("raw.orders")).MetadataLocation; !strings.HasPrefix(got, location+"/metadata/"+want) {
			t.Errorf("after %s comes %s, want %s", file, got, want)
		}
		loader.dropTable("raw.orders")
	}
}

func TestChangeOfColumnsAndProperties(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	got := loader.commit(tableChange{"raw.orders", []input{{"type": "assert-current-schema-id", "current-schema-id": 0}}, []input{
		{"action": "add-schema", "schema": input{"type": "struct", "schema-id": 1, "fields": []input{
			{"id": 1, "name": "order_id", "type": "long", "required": true},
			{"id": 2, "name": "state", "type": "string", "required": false},
			{"id": 3, "name": "amount", "type": "double", "required": false},
		}}, "last-column-id": 3},
		{"action": "set-current-schema", "schema-id": -1},
		{"action": "set-properties", "updates": input{"owner": "Ana", "team": "sales"}},
		{"action": "remove-properties", "removals": []string{"team"}},
		{"action": "upgrade-format-version", "format-version": 3},
	}})
	if !slices.Equal(got.columns(), []string{"order_id", "state", "amount"}) || !maps.Equal(got.Metadata.Properties, map[string]string{"owner": "Ana"}) || got.Metadata.Version != 3 {
		t.Errorf("the table is now %+v", got.Metadata)
	}
}
