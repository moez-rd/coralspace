package api_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/catalog"
	"github.com/apache/iceberg-go/catalog/rest"
	_ "github.com/apache/iceberg-go/io/gocloud/s3"
	"github.com/apache/iceberg-go/table"
)

func (c catalogClient) inGo() *rest.Catalog {
	c.t.Helper()
	client, err := rest.NewCatalog(c.t.Context(), "lake", c.platform.url+"/iceberg", rest.WithOAuthToken(c.token), rest.WithWarehouseLocation("sales/lake"))
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = client.Close() })
	return client
}

func rows(t *testing.T, of *table.Table, ids ...int) arrow.Table {
	t.Helper()
	schema, err := table.SchemaToArrowSchema(of.Schema(), nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(ids))
	for i, id := range ids {
		texts[i] = fmt.Sprintf(`{"order_id": %d, "status": "status of %d"}`, id, id)
	}
	made, err := array.TableFromJSON(memory.DefaultAllocator, schema, []string{"[" + strings.Join(texts, ",") + "]"})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func mustHoldRows(t *testing.T, client *rest.Catalog, path string, want ...string) {
	t.Helper()
	loaded, err := client.LoadTable(t.Context(), strings.Split(path, "."))
	if err != nil {
		t.Fatal(err)
	}
	found, err := loaded.Scan().ToArrowTable(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer found.Release()
	got := []string{}
	for reader := array.NewTableReader(found, 0); reader.Next(); {
		batch := reader.RecordBatch()
		for row := range int(batch.NumRows()) {
			got = append(got, batch.Column(0).ValueStr(row)+" "+batch.Column(1).ValueStr(row))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("rows of %s = %q, want %q", path, got, want)
	}
}

func TestClientInGoWritesRowsAndReadsThem(t *testing.T) {
	owner, loader := startWithNamespace(t)
	reader := loader.another(owner, "reader", "read lake.raw").inGo()
	client, ctx := loader.inGo(), t.Context()
	schema := iceberg.NewSchema(0,
		iceberg.NestedField{ID: 1, Name: "order_id", Type: iceberg.PrimitiveTypes.Int64, Required: true},
		iceberg.NestedField{ID: 2, Name: "status", Type: iceberg.PrimitiveTypes.String},
	)
	write := func(to *table.Table, ids ...int) *table.Table {
		t.Helper()
		written, err := to.AppendTable(ctx, rows(t, to, ids...), 100, nil)
		if err != nil {
			t.Fatal(err)
		}
		return written
	}

	orders, err := client.CreateTable(ctx, table.Identifier{"raw", "orders"}, schema)
	if err != nil {
		t.Fatal(err)
	}
	mustHoldRows(t, reader, "raw.orders")
	first := write(orders, 1, 2)
	mustHoldRows(t, reader, "raw.orders", "1 status of 1", "2 status of 2")
	write(first, 3)
	mustHoldRows(t, reader, "raw.orders", "1 status of 1", "2 status of 2", "3 status of 3")
	// It loaded the table before the last commit, so its own is refused at first.
	write(first, 4)
	mustHoldRows(t, reader, "raw.orders", "1 status of 1", "2 status of 2", "3 status of 3", "4 status of 4")

	staged, err := client.CreateTable(ctx, table.Identifier{"raw", "staged"}, schema,
		catalog.WithStagedUpdates(table.NewSetPropertiesUpdate(iceberg.Properties{"owner": "Ana"})))
	if err != nil {
		t.Fatal(err)
	}
	if staged.Properties()["owner"] != "Ana" {
		t.Errorf("properties = %v", staged.Properties())
	}
	write(staged, 5)
	mustHoldRows(t, reader, "raw.staged", "5 status of 5")

	toReader, err := reader.LoadTable(ctx, table.Identifier{"raw", "orders"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := toReader.AppendTable(ctx, rows(t, toReader, 6), 100, nil); err == nil {
		t.Error("an account that may only read wrote rows")
	}
	mustHoldRows(t, client, "raw.orders", "1 status of 1", "2 status of 2", "3 status of 3", "4 status of 4")
}
