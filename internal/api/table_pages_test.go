package api_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type snapshot struct {
	WrittenAt              string
	Operation              string
	AddedRows, Rows, Bytes *int64
}

type tableSummary struct {
	Name    string
	Current *snapshot
}

type tablePage struct {
	tableSummary
	UUID, CreatedAt, Level string
	Columns                []column
	Snapshots              []snapshot
}

type column struct {
	Name, Type string
	Required   bool
}

func tablePath(path string) string {
	parts := strings.Split(path, ".")
	return "/api/projects/sales/catalogs/" + parts[0] + "/namespaces/" + parts[1] + "/tables/" + strings.Join(parts[2:], "")
}

func (b *browser) tables(namespace string) []tableSummary {
	b.t.Helper()
	var tables []tableSummary
	if got := b.call("GET", strings.TrimSuffix(tablePath(namespace), "/"), nil, &tables); got.status != http.StatusOK || tables == nil {
		b.t.Fatalf("list the tables of %s = %d %s", namespace, got.status, got.body)
	}
	return tables
}

func (b *browser) table(path string) tablePage {
	b.t.Helper()
	var found tablePage
	if got := b.call("GET", tablePath(path), nil, &found); got.status != http.StatusOK {
		b.t.Fatalf("read table %s = %d %s", path, got.status, got.body)
	}
	return found
}

func written(id int, at time.Time, summary input) input {
	return input{"snapshot-id": id, "sequence-number": id, "timestamp-ms": at.UnixMilli(), "schema-id": 0,
		"manifest-list": "s3://bucket/snap.avro", "summary": summary}
}

func TestUserSeesATable(t *testing.T) {
	owner, loader := startWithNamespace(t)
	if got := owner.tables("lake.raw"); len(got) != 0 {
		t.Errorf("tables = %+v", got)
	}
	made := loader.createTable("raw", "customers")
	start := time.Date(2026, 12, 31, 6, 0, 0, 0, time.Local)
	on := func(day int) time.Time { return start.AddDate(0, 0, day) }
	metadata := loader.metadataFile(loader.place("raw/orders"),
		written(1, on(0), input{"operation": "append", "added-records": "100", "total-records": "100", "total-files-size": "2048"}),
		written(2, on(1), input{"operation": "delete", "total-records": "100", "total-files-size": "2148", "total-delete-files": "1"}),
		written(3, on(2), input{"operation": "overwrite", "added-records": "20", "total-records": "110", "total-files-size": "2400", "total-delete-files": "0"}),
	)
	loader.putJSON("raw/orders/metadata/3.metadata.json", metadata)
	loader.mustGiveTable(loader.tryRegister("raw", "orders", loader.place("raw/orders/metadata/3.metadata.json")))

	n := func(n int64) *int64 { return &n }
	snapshots := []snapshot{
		{on(2).Format(time.RFC3339), "overwrite", n(20), n(110), n(2400)},
		{on(1).Format(time.RFC3339), "delete", nil, nil, n(2148)},
		{on(0).Format(time.RFC3339), "append", n(100), n(100), n(2048)},
	}
	if got, want := owner.tables("lake.raw"), []tableSummary{{"customers", nil}, {"orders", &snapshots[0]}}; !reflect.DeepEqual(got, want) {
		t.Errorf("tables = %+v, want %+v", got, want)
	}
	orders := owner.table("lake.raw.orders")
	if !reflect.DeepEqual(orders.Snapshots, snapshots) || !reflect.DeepEqual(orders.Current, &snapshots[0]) {
		t.Errorf("snapshots = %+v, the current one %+v, want %+v", orders.Snapshots, orders.Current, snapshots)
	}
	if orders.UUID != metadata["table-uuid"] || orders.Name != "orders" || orders.Level != "write" || orders.CreatedAt == "" {
		t.Errorf("table = %+v", orders)
	}
	customers := owner.table("lake.raw.customers")
	if customers.UUID != made.Metadata.UUID || customers.Current != nil || customers.Snapshots == nil || len(customers.Snapshots) != 0 {
		t.Errorf("table = %+v", customers)
	}

	// Members see no storage.
	for _, target := range []string{strings.TrimSuffix(tablePath("lake.raw"), "/"), tablePath("lake.raw.orders"), tablePath("lake.raw.customers")} {
		body := owner.open(target).body
		for _, hidden := range []string{"s3:", loader.bucket(), "location", "metadata", "manifest", loader.storage.PublishedEndpoint.Host} {
			if strings.Contains(body, hidden) {
				t.Errorf("%s tells %q: %s", target, hidden, body)
			}
		}
	}
}

func TestColumnsShowTheirTypesAsInSQL(t *testing.T) {
	owner, loader := startWithNamespace(t)
	want := []column{}
	fields := []input{}
	id := 100
	for _, one := range []struct {
		iceberg any
		sql     string
	}{
		{"boolean", "BOOLEAN"}, {"int", "INTEGER"}, {"long", "BIGINT"}, {"float", "FLOAT"}, {"double", "DOUBLE"},
		{"decimal(12, 2)", "DECIMAL(12,2)"}, {"date", "DATE"}, {"time", "TIME"}, {"timestamp", "TIMESTAMP"},
		{"timestamptz", "TIMESTAMP WITH TIME ZONE"}, {"string", "VARCHAR"}, {"uuid", "UUID"}, {"binary", "BLOB"}, {"fixed[16]", "BLOB"},
		{input{"type": "list", "element-id": 51, "element": "long", "element-required": false}, "BIGINT[]"},
		{input{"type": "map", "key-id": 61, "key": "string", "value-id": 62, "value": "int", "value-required": false}, "MAP(VARCHAR, INTEGER)"},
		{input{"type": "struct", "fields": []input{{"id": 71, "name": "lat", "type": "double", "required": true},
			{"id": 72, "name": "tags", "type": input{"type": "list", "element-id": 73, "element": "string", "element-required": true}, "required": false}}},
			"STRUCT(lat DOUBLE, tags VARCHAR[])"},
	} {
		id++
		name := "c" + string(rune('a'+len(want)))
		required := len(want)%2 == 0
		fields = append(fields, input{"id": id, "name": name, "type": one.iceberg, "required": required})
		want = append(want, column{name, one.sql, required})
	}
	loader.mustGiveTable(loader.tryTable("raw", "types", input{"schema": input{"type": "struct", "fields": fields}}))
	if got := owner.table("lake.raw.types").Columns; !slices.Equal(got, want) {
		t.Errorf("columns = %+v, want %+v", got, want)
	}
}

func TestMemberSeesAndDropsTablesByTheirGrants(t *testing.T) {
	owner, loader := startWithNamespace(t)
	member := loader.platform.signIn(t, budi)
	budi := owner.addMember("sales", "budi@example.test", "member").ID
	for _, name := range []string{"customers", "orders", "revenue"} {
		loader.createTable("raw", name)
	}
	owner.give("sales", budi, "read", "lake.raw.orders")
	owner.give("sales", budi, "write", "lake.raw.revenue")
	names := func() []string {
		names := []string{}
		for _, one := range member.tables("lake.raw") {
			names = append(names, one.Name)
		}
		return names
	}
	if got := names(); !slices.Equal(got, []string{"orders", "revenue"}) {
		t.Errorf("the member lists %q", got)
	}
	if got := member.table("lake.raw.orders").Level; got != "read" {
		t.Errorf("level = %q", got)
	}
	if got := member.table("lake.raw.revenue").Level; got != "write" {
		t.Errorf("level = %q", got)
	}

	for _, path := range []string{"lake.raw.customers", "lake.raw.nothing", "lake.nothing.orders", "lake.raw.Orders"} {
		for _, method := range []string{"GET", "DELETE"} {
			mustBe(t, member.call(method, tablePath(path), nil, nil), 404, "there is no such table", "")
		}
	}
	mustBe(t, member.call("GET", tablePath("archive.raw.orders"), nil, nil), 404, "there is no such catalog", "")
	mustBe(t, member.open(strings.TrimSuffix(tablePath("lake.nothing"), "/")), 404, "there is no such namespace", "")
	mustBe(t, member.call("DELETE", tablePath("lake.raw.orders"), nil, nil), 403, "takes write", "")
	loader.mustHaveTables("raw", "customers", "orders", "revenue")

	if got := member.call("DELETE", tablePath("lake.raw.revenue"), nil, nil); got.status != http.StatusNoContent {
		t.Errorf("drop = %d %s", got.status, got.body)
	}
	loader.mustHaveTables("raw", "customers", "orders")
	if got := names(); !slices.Equal(got, []string{"orders"}) {
		t.Errorf("the member lists %q", got)
	}
}

func TestTableDroppedByAUserTakesItsGrants(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	for _, name := range []string{"orders", "orders_2"} {
		loader.createTable("raw", name)
	}
	reader := loader.another(owner, "reader", "read lake.raw.orders", "read lake.raw.orders_2", "read lake.marts.orders", "read archive.raw.orders")
	kept := []string{"loader write lake", "reader read archive.raw.orders waiting", "reader read lake.marts.orders waiting", "reader read lake.raw.orders_2"}

	isDelete := func(r *http.Request) bool { return r.Method == "POST" && r.URL.Query().Has("delete") }
	loader.storage.proxy.refuses = isDelete
	failed := owner.call("DELETE", tablePath("lake.raw.orders"), nil, nil)
	loader.storage.proxy.refuses = nil
	if failed.status != http.StatusInternalServerError {
		t.Errorf("drop = %d %s", failed.status, failed.body)
	}
	reader.load("raw.orders")

	if got := owner.call("DELETE", tablePath("lake.raw.orders"), nil, nil); got.status != http.StatusNoContent {
		t.Fatalf("drop = %d %s", got.status, got.body)
	}
	owner.mustHaveGrants("sales", kept...)
	if files := loader.storage.files(t, loader.bucket()); len(files) != 1 {
		t.Errorf("files = %q, want those of one table", files)
	}
	loader.createTable("raw", "orders")
	mustBeIcebergError(t, reader.tryLoad("raw.orders"), 404, "NoSuchTableException")
}
