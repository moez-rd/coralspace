package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type loadedTable struct {
	MetadataLocation *string `json:"metadata-location"`
	Metadata         struct {
		UUID     string `json:"table-uuid"`
		Location string
	}
	Config             map[string]string
	StorageCredentials []storageCredential `json:"storage-credentials"`
}

type storageCredential struct {
	Prefix string
	Config map[string]string
}

func (l loadedTable) s3() *s3.Client {
	return s3Client(l.Config["s3.endpoint"], l.Config["s3.region"],
		l.Config["s3.access-key-id"], l.Config["s3.secret-access-key"], l.Config["s3.session-token"])
}

func (c catalogClient) bucket() string { return "cs-" + c.prefix }

func (c catalogClient) place(path string) string { return "s3://" + c.bucket() + "/" + path }

func orders(name string, more input) input {
	body := input{"name": name, "schema": input{"type": "struct", "schema-id": 0, "fields": []input{
		{"id": 1, "name": "order_id", "type": "long", "required": true},
		{"id": 2, "name": "status", "type": "string", "required": false},
	}}}
	maps.Copy(body, more)
	return body
}

func (c catalogClient) tryTable(namespace, name string, more input) answer {
	c.t.Helper()
	return c.send("POST", "/"+namespace+"/tables", orders(name, more))
}

func (c catalogClient) createTable(namespace, name string) loadedTable {
	c.t.Helper()
	return c.mustGiveTable(c.tryTable(namespace, name, nil))
}

func (c catalogClient) createTableAt(namespace, name, path string) loadedTable {
	c.t.Helper()
	return c.mustGiveTable(c.tryTable(namespace, name, input{"location": c.place(path)}))
}

func (c catalogClient) mustGiveTable(got answer) loadedTable {
	c.t.Helper()
	var loaded loadedTable
	if err := json.Unmarshal([]byte(got.body), &loaded); err != nil || got.status != http.StatusOK {
		c.t.Fatalf("answer = %d %s, want a table", got.status, got.body)
	}
	if loaded.Config == nil || len(loaded.StorageCredentials) != 1 {
		c.t.Fatalf("the table has no keys: %s", got.body)
	}
	return loaded
}

func (c catalogClient) tryLoad(path string) answer {
	c.t.Helper()
	namespace, name, _ := strings.Cut(path, ".")
	return c.send("GET", "/"+namespace+"/tables/"+name, nil)
}

func (c catalogClient) load(path string) loadedTable {
	c.t.Helper()
	return c.mustGiveTable(c.tryLoad(path))
}

func (c catalogClient) tryDrop(path string) answer {
	c.t.Helper()
	namespace, name, _ := strings.Cut(path, ".")
	return c.send("DELETE", "/"+namespace+"/tables/"+name, nil)
}

func (c catalogClient) dropTable(path string) {
	c.t.Helper()
	if got := c.tryDrop(path); got.status != http.StatusNoContent || got.body != "" {
		c.t.Fatalf("drop table %s = %d %s", path, got.status, got.body)
	}
}

func (c catalogClient) tryRename(from, to string) answer {
	c.t.Helper()
	named := func(path string) input {
		namespace, name, _ := strings.Cut(path, ".")
		return input{"namespace": []string{namespace}, "name": name}
	}
	body, err := json.Marshal(input{"source": named(from), "destination": named(to)})
	if err != nil {
		c.t.Fatal(err)
	}
	return c.platform.sendToCatalog(c.t, c.token, "POST", c.prefix+"/tables/rename", string(body))
}

func (c catalogClient) tryRegister(namespace, name, metadataLocation string) answer {
	c.t.Helper()
	return c.send("POST", "/"+namespace+"/register", input{"name": name, "metadata-location": metadataLocation})
}

func (c catalogClient) tables(namespace string) []string {
	c.t.Helper()
	got := c.send("GET", "/"+namespace+"/tables", nil)
	var listed struct {
		Identifiers []struct {
			Namespace []string
			Name      string
		}
	}
	if err := json.Unmarshal([]byte(got.body), &listed); err != nil || got.status != http.StatusOK || listed.Identifiers == nil {
		c.t.Fatalf("list the tables of %s = %d %s", namespace, got.status, got.body)
	}
	names := []string{}
	for _, one := range listed.Identifiers {
		if !slices.Equal(one.Namespace, []string{namespace}) {
			c.t.Errorf("%s is listed in %q", one.Name, one.Namespace)
		}
		names = append(names, one.Name)
	}
	return names
}

func (c catalogClient) mustHaveTables(namespace string, want ...string) {
	c.t.Helper()
	if got := c.tables(namespace); !slices.Equal(got, want) {
		c.t.Errorf("tables of %s = %q, want %q", namespace, got, want)
	}
}

func (c catalogClient) mustHaveFiles(want ...string) {
	c.t.Helper()
	if got := c.storage.files(c.t, c.bucket()); !slices.Equal(got, want) {
		c.t.Errorf("files = %q, want %q", got, want)
	}
}

func (c catalogClient) putFiles(names ...string) {
	c.t.Helper()
	for _, name := range names {
		if err := put(c.t.Context(), c.storage.admin(), c.bucket(), name); err != nil {
			c.t.Fatal(err)
		}
	}
}

func startWithNamespace(t *testing.T) (*browser, catalogClient) {
	t.Helper()
	_, owner, loader := startWithLoader(t)
	loader.createNamespace("raw")
	return owner, loader
}

func TestClientCreatesLoadsAndDropsATable(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.mustHaveTables("raw")
	created := loader.createTable("raw", "orders")

	place := regexp.MustCompile(`^` + regexp.QuoteMeta(loader.place("raw/orders-")) + `[0-9a-f]{8}$`)
	if !place.MatchString(created.Metadata.Location) {
		t.Errorf("location = %q, want %s", created.Metadata.Location, place)
	}
	file, inside := strings.CutPrefix(*created.MetadataLocation, loader.place(""))
	if !inside || !strings.HasPrefix(*created.MetadataLocation, created.Metadata.Location+"/metadata/") {
		t.Fatalf("metadata-location = %q", *created.MetadataLocation)
	}
	loader.mustHaveFiles(file)

	text := loader.tryLoad("raw.orders").body
	loaded := loader.load("raw.orders")
	if !reflect.DeepEqual(loaded.Metadata, created.Metadata) || *loaded.MetadataLocation != *created.MetadataLocation || created.Metadata.UUID == "" {
		t.Errorf("loaded %+v, created %+v", loaded, created)
	}
	var answered struct{ Metadata json.RawMessage }
	if err := json.Unmarshal([]byte(text), &answered); err != nil {
		t.Fatal(err)
	}
	if saved := loader.storage.content(t, loader.bucket(), file); saved != string(answered.Metadata) {
		t.Errorf("the metadata file holds %s, the answer %s", saved, answered.Metadata)
	}
	loader.mustHaveTables("raw", "orders")
	if got := loader.send("HEAD", "/raw/tables/orders", nil); got.status != http.StatusNoContent {
		t.Errorf("exists = %d %s", got.status, got.body)
	}

	loader.dropTable("raw.orders")
	loader.mustHaveTables("raw")
	loader.mustHaveFiles()
	mustBeIcebergError(t, loader.tryLoad("raw.orders"), 404, "NoSuchTableException")
	mustBeIcebergError(t, loader.tryDrop("raw.orders"), 404, "NoSuchTableException")
	if got := loader.send("HEAD", "/raw/tables/orders", nil); got.status != http.StatusNotFound {
		t.Errorf("exists = %d %s", got.status, got.body)
	}

	again := loader.createTable("raw", "orders")
	if again.Metadata.Location == created.Metadata.Location || again.Metadata.UUID == created.Metadata.UUID {
		t.Errorf("the table made again is at %q with UUID %s, as the dropped one", again.Metadata.Location, again.Metadata.UUID)
	}
}

func TestTableIsMadeOfWhatClientsSend(t *testing.T) {
	_, loader := startWithNamespace(t)
	got := loader.tryTable("raw", "orders", input{
		"location": nil, "write-order": nil, "stage-create": false,
		"partition-spec": input{"spec-id": 0, "fields": []input{{"source-id": 2, "field-id": 1000, "name": "status", "transform": "identity"}}},
		"properties":     input{"owner": "Ana", "format-version": "3"},
	})
	loader.mustGiveTable(got)
	var made struct {
		Metadata struct {
			Version    int `json:"format-version"`
			Properties map[string]string
			Specs      []struct {
				Fields []struct{ Name, Transform string }
			} `json:"partition-specs"`
		}
	}
	if err := json.Unmarshal([]byte(got.body), &made); err != nil {
		t.Fatal(err)
	}
	if made.Metadata.Version != 3 || !maps.Equal(made.Metadata.Properties, map[string]string{"owner": "Ana"}) ||
		len(made.Metadata.Specs) != 1 || len(made.Metadata.Specs[0].Fields) != 1 || made.Metadata.Specs[0].Fields[0].Name != "status" {
		t.Errorf("metadata = %+v", made.Metadata)
	}
	loader.mustGiveTable(loader.tryTable("raw", "customers", input{"partition-spec": nil, "properties": nil, "stage-create": nil}))
}

func TestTableThatCannotBeMadeIsRefused(t *testing.T) {
	_, loader := startWithNamespace(t)
	for name, body := range map[string]any{
		"nothing":                 nil,
		"a text":                  "orders",
		"no name":                 orders("", nil),
		"no schema":               input{"name": "orders"},
		"a schema of null":        orders("orders", input{"schema": nil}),
		"a schema without fields": orders("orders", input{"schema": input{"type": "struct"}}),
		"an unknown type": orders("orders", input{"schema": input{"type": "struct", "fields": []input{
			{"id": 1, "name": "order_id", "type": "number", "required": true}}}}),
		"two columns of one id": orders("orders", input{"schema": input{"type": "struct", "fields": []input{
			{"id": 1, "name": "a", "type": "long", "required": true}, {"id": 1, "name": "b", "type": "long", "required": true}}}}),
		"a partition of no column": orders("orders", input{"partition-spec": input{"fields": []input{
			{"source-id": 9, "name": "day", "transform": "day"}}}}),
		"an order of no column": orders("orders", input{"write-order": input{"order-id": 1, "fields": []input{
			{"source-id": 9, "transform": "identity", "direction": "asc", "null-order": "nulls-first"}}}}),
		"an unknown version": orders("orders", input{"properties": input{"format-version": "9"}}),
	} {
		t.Run(name, func(t *testing.T) {
			mustBeIcebergError(t, loader.send("POST", "/raw/tables", body), 400, "BadRequestException")
		})
	}
	loader.mustHaveTables("raw")
	loader.mustHaveFiles()
}

func TestTableNameFollowsItsRules(t *testing.T) {
	_, loader := startWithNamespace(t)
	orders := loader.createTable("raw", "orders")
	longest := strings.Repeat("x", 128)
	for _, name := range []string{"", "Orders", "or-ders", "or.ders", "or ders", "orders/2", "..", "pésanan", "orders\x00", longest + "x"} {
		mustBeIcebergError(t, loader.tryTable("raw", name, nil), 400, "BadRequestException")
		mustBeIcebergError(t, loader.tryRegister("raw", name, *orders.MetadataLocation), 400, "BadRequestException")
		mustBeIcebergError(t, loader.tryRename("raw.orders", "raw."+name), 400, "BadRequestException")
		// The other names make another path.
		if name != "" && name != ".." && name != "orders/2" {
			mustBeIcebergError(t, loader.tryLoad("raw."+url.PathEscape(name)), 404, "NoSuchTableException")
		}
	}
	for _, name := range []string{longest, "_", "2026"} {
		loader.createTable("raw", name)
		loader.load("raw." + name)
	}
	loader.mustHaveTables("raw", "_", "2026", "orders", longest)
}

func TestTableOfOneNameIsMadeOnce(t *testing.T) {
	_, loader := startWithNamespace(t)
	made := loader.createTableAt("raw", "orders", "raw/orders")
	for _, more := range []input{nil, {"location": loader.place("raw/orders")}, {"location": loader.place("raw/other")}, {"stage-create": true}} {
		mustBeIcebergError(t, loader.tryTable("raw", "orders", more), 409, "AlreadyExistsException")
	}
	if got := loader.load("raw.orders"); got.Metadata != made.Metadata {
		t.Errorf("the table is now %+v, it was %+v", got.Metadata, made.Metadata)
	}
	if files := loader.storage.files(t, loader.bucket()); len(files) != 1 {
		t.Errorf("files = %q", files)
	}
	loader.createNamespace("marts")
	loader.createTable("marts", "orders")
}

func TestOneOfManyClientsCreatesATable(t *testing.T) {
	_, loader := startWithNamespace(t)
	for name, test := range map[string]struct {
		send    func(client int) answer
		refused int
	}{
		"of one name": {func(int) answer { return loader.tryTable("raw", "orders", nil) }, 409},
		"in one place": {func(client int) answer {
			// Every second one lies inside the others.
			location := loader.place("raw/shared" + strings.Repeat("/inside", client%2))
			return loader.tryTable("raw", fmt.Sprintf("shared_%d", client), input{"location": location})
		}, 400},
	} {
		t.Run(name, func(t *testing.T) {
			statuses := make([]int, 8)
			var clients sync.WaitGroup
			for client := range statuses {
				clients.Go(func() { statuses[client] = test.send(client).status })
			}
			clients.Wait()
			slices.Sort(statuses)
			want := slices.Repeat([]int{test.refused}, len(statuses))
			want[0] = http.StatusOK
			slices.Sort(want)
			if !slices.Equal(statuses, want) {
				t.Errorf("statuses = %v, want %v", statuses, want)
			}
		})
	}
	if files := loader.storage.files(t, loader.bucket()); len(files) != 2 {
		t.Errorf("files = %q, want those of two tables", files)
	}
}

func TestLocationLiesInsideTheNamespacesPlace(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createNamespace("raw_2")
	own := loader.bucket()
	for _, location := range []string{
		loader.place("raw"), loader.place("raw/"), loader.place("raw//"), loader.place(""), loader.place("raw_2/orders"),
		loader.place("orders"), loader.place("raworders"), loader.place("Raw/orders"),
		loader.place("raw/../raw_2/orders"), loader.place("raw/orders/.."), loader.place("raw/./orders"), loader.place("raw//orders"),
		loader.place("raw/orders//"), loader.place("raw/*"), loader.place("raw/order?"), loader.place("raw/${aws:username}"),
		loader.place("raw/or ders"), loader.place("raw/or%2Fders"), loader.place(`raw/or"ders`), loader.place("raw/orders\x00"),
		"s3://" + own + "x/raw/orders", "s3://cs-other/raw/orders", "s3a://" + own + "/raw/orders", "S3://" + own + "/raw/orders",
		"file:///raw/orders", "/raw/orders", "raw/orders", " ", "https://example.test/" + own + "/raw/orders",
	} {
		t.Run(location, func(t *testing.T) {
			mustBeIcebergError(t, loader.tryTable("raw", "orders", input{"location": location}), 400, "BadRequestException")
			mustBeIcebergError(t, loader.tryTable("raw", "orders", input{"location": location, "stage-create": true}), 400, "BadRequestException")
		})
	}
	loader.mustHaveTables("raw")
	loader.mustHaveFiles()

	for name, path := range map[string]string{"orders": "raw/orders/", "deep": "raw/shop/v1.2/day=2026-12-31/Orders_x"} {
		made := loader.createTableAt("raw", name, path)
		if want := loader.place(strings.TrimSuffix(path, "/")); made.Metadata.Location != want || made.StorageCredentials[0].Prefix != want {
			t.Errorf("location = %q, keys for %q, want %q", made.Metadata.Location, made.StorageCredentials[0].Prefix, want)
		}
	}
}

func TestLongestLocationStillGetsAKey(t *testing.T) {
	_, loader := startWithNamespace(t)
	part := strings.Repeat("x", 255)
	mustBeIcebergError(t, loader.tryTable("raw", "too_long", input{"location": loader.place("raw/" + part + "x")}), 400, "BadRequestException")
	location := loader.place("raw/" + part + "/")
	location += strings.Repeat("x", 512-len(location))
	mustBeIcebergError(t, loader.tryTable("raw", "too_long", input{"location": location + "x"}), 400, "BadRequestException")
	made := loader.mustGiveTable(loader.tryTable("raw", "orders", input{"location": location}))
	path := strings.TrimPrefix(location, loader.place(""))
	if err := put(t.Context(), made.s3(), loader.bucket(), path+"/data/1.parquet"); err != nil {
		t.Errorf("write with the key: %v", err)
	}
}

func TestLocationsOfTablesDoNotOverlap(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTableAt("raw", "orders", "raw/shop/orders")
	taken := func(paths ...string) {
		t.Helper()
		for _, path := range paths {
			for _, staged := range []bool{false, true} {
				got := loader.tryTable("raw", "other", input{"location": loader.place(path), "stage-create": staged})
				mustBeIcebergError(t, got, 400, "BadRequestException")
				if !strings.Contains(got.body, "another table's") {
					t.Errorf("%s = %s", path, got.body)
				}
			}
		}
	}
	taken("raw/shop/orders", "raw/shop/orders/", "raw/shop/orders/data", "raw/shop")
	loader.createTableAt("raw", "orders_2", "raw/shop/orders_2")
	loader.createTableAt("raw", "order", "raw/shop/order")

	if got := loader.tryRename("raw.orders", "raw.purchases"); got.status != http.StatusNoContent {
		t.Fatalf("rename = %d %s", got.status, got.body)
	}
	taken("raw/shop/orders", "raw/shop/orders/data")

	loader.dropTable("raw.purchases")
	loader.createTableAt("raw", "orders", "raw/shop/orders")
}

func TestStagedTableIsNotSaved(t *testing.T) {
	_, loader := startWithNamespace(t)
	staged := loader.mustGiveTable(loader.tryTable("raw", "orders", input{"stage-create": true}))
	if staged.MetadataLocation != nil {
		t.Errorf("metadata-location = %q", *staged.MetadataLocation)
	}
	loader.mustHaveTables("raw")
	loader.mustHaveFiles()
	mustBeIcebergError(t, loader.tryLoad("raw.orders"), 404, "NoSuchTableException")

	path := strings.TrimPrefix(staged.Metadata.Location, loader.place(""))
	if err := put(t.Context(), staged.s3(), loader.bucket(), path+"/data/1.parquet"); err != nil {
		t.Errorf("write with the key: %v", err)
	}
}

func TestTableThatCannotStoreItsMetadataIsNotMade(t *testing.T) {
	_, loader := startWithNamespace(t)
	for step, refuses := range map[string]func(*http.Request) bool{
		"make the key":       func(r *http.Request) bool { return r.Method == "POST" && r.URL.Path == "/" },
		"write the metadata": isObjectCall("PUT"),
	} {
		t.Run(step, func(t *testing.T) {
			loader.storage.proxy.refuses = refuses
			got := loader.tryTable("raw", "orders", nil)
			loader.storage.proxy.refuses = nil
			mustBeIcebergError(t, got, 500, "InternalServerError")
			loader.mustHaveTables("raw")
			loader.mustHaveFiles()
			loader.createTable("raw", "orders")
			loader.dropTable("raw.orders")
		})
	}
}

func TestKeysComeWithWhatAClientNeeds(t *testing.T) {
	owner, loader := startWithNamespace(t)
	reader := loader.another(owner, "reader", "read lake.raw.orders")
	loader.createTable("raw", "orders")
	for name, client := range map[string]catalogClient{"write": loader, "read": reader} {
		t.Run(name, func(t *testing.T) {
			before := time.Now()
			loaded := client.load("raw.orders")
			config := loaded.Config
			if loaded.StorageCredentials[0].Prefix != loaded.Metadata.Location || !maps.Equal(loaded.StorageCredentials[0].Config, config) {
				t.Errorf("storage-credentials = %+v, config = %+v", loaded.StorageCredentials, config)
			}
			for key, want := range map[string]string{
				// Not the address that serve uses, which is the proxy's.
				"s3.endpoint":                         loader.storage.PublishedEndpoint.String(),
				"s3.region":                           "us-east-1",
				"client.region":                       "us-east-1",
				"s3.path-style-access":                "true",
				"client.refresh-credentials-endpoint": "v1/" + loader.prefix + "/namespaces/raw/tables/orders/credentials",
			} {
				if config[key] != want {
					t.Errorf("%s = %q, want %q", key, config[key], want)
				}
			}
			for _, key := range []string{"s3.access-key-id", "s3.secret-access-key", "s3.session-token"} {
				if config[key] == "" {
					t.Errorf("%s is missing", key)
				}
			}
			ms, err := strconv.ParseInt(config["s3.session-token-expires-at-ms"], 10, 64)
			if lives := time.UnixMilli(ms).Sub(before); err != nil || lives < 59*time.Minute || lives > 61*time.Minute {
				t.Errorf("the key lives %s", lives)
			}

			renewed := client.platform.asCatalogClient(t, client.token, strings.TrimPrefix(config["client.refresh-credentials-endpoint"], "v1/"))
			var credentials struct {
				StorageCredentials []storageCredential `json:"storage-credentials"`
			}
			if err := json.Unmarshal([]byte(renewed.body), &credentials); err != nil || renewed.status != http.StatusOK || len(credentials.StorageCredentials) != 1 {
				t.Fatalf("renew = %d %s", renewed.status, renewed.body)
			}
			fresh := credentials.StorageCredentials[0]
			if fresh.Prefix != loaded.Metadata.Location || fresh.Config["s3.access-key-id"] == config["s3.access-key-id"] ||
				!reflect.DeepEqual(slices.Sorted(maps.Keys(fresh.Config)), slices.Sorted(maps.Keys(config))) {
				t.Errorf("renewed = %+v", fresh)
			}
		})
	}
}

func TestKeyOpensTheFilesOfItsTableOnly(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("raw_2")
	loader.createTableAt("raw", "orders", "raw/orders")
	loader.createTableAt("raw", "orders_2", "raw/orders_2")
	reader := loader.another(owner, "reader", "read lake.raw.orders", "write lake.raw.orders_2")
	marketing := loader.another(owner, "archivist", "write archive")
	marketing.prefix = loader.platform.config(t, marketing.token, "sales/archive").Overrides["prefix"]
	marketing.createNamespace("raw")
	marketing.createTableAt("raw", "orders", "raw/orders")

	bucket, own := loader.bucket(), "raw/orders/data/1.parquet"
	others := []string{"raw/orders_2/data/1.parquet", "raw/orders", "raw/other.parquet", "raw_2/orders/data/1.parquet", "orders/data/1.parquet", "1.parquet"}
	loader.putFiles(append(others, own)...)
	marketing.putFiles(own)
	list := func(client *s3.Client, bucket string, prefix *string) error {
		_, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: &bucket, Prefix: prefix})
		return err
	}
	ctx := t.Context()

	for name, test := range map[string]struct {
		client catalogClient
		writes bool
	}{"read": {reader, false}, "write": {loader, true}} {
		t.Run(name, func(t *testing.T) {
			key := test.client.load("raw.orders").s3()
			if err := read(ctx, key, bucket, own); err != nil {
				t.Errorf("read a file of the table: %v", err)
			}
			for _, prefix := range []string{"raw/orders/", "raw/orders/data/"} {
				if err := list(key, bucket, &prefix); err != nil {
					t.Errorf("list %s: %v", prefix, err)
				}
			}

			denied := func(what string, err error) {
				t.Helper()
				if !isDenied(err) {
					t.Errorf("%s: %v, want it denied", what, err)
				}
			}
			for _, file := range others {
				denied("read "+file, read(ctx, key, bucket, file))
				denied("write "+file, put(ctx, key, bucket, file))
				_, err := key.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: &file})
				denied("delete "+file, err)
				_, err = key.CopyObject(ctx, &s3.CopyObjectInput{Bucket: &bucket, Key: aws.String("raw/orders/stolen"), CopySource: aws.String(bucket + "/" + file)})
				denied("copy "+file, err)
			}
			for _, prefix := range []*string{nil, aws.String(""), aws.String("raw/"), aws.String("raw/orders_2/"), aws.String("raw/order"), aws.String("raw_2/")} {
				denied("list "+aws.ToString(prefix), list(key, bucket, prefix))
			}
			denied("read from another catalog", read(ctx, key, marketing.bucket(), own))
			denied("write to another catalog", put(ctx, key, marketing.bucket(), own))
			denied("list another catalog", list(key, marketing.bucket(), aws.String("raw/orders/")))

			deleted, err := key.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: &bucket, Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: &others[0]}}}})
			if err == nil && len(deleted.Errors) != 1 {
				t.Errorf("many files at once: a neighbour's was deleted: %+v", deleted)
			}

			err = put(ctx, key, bucket, "raw/orders/data/2.parquet")
			_, errDelete := key.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &bucket, Key: aws.String("raw/orders/data/2.parquet")})
			errUpload := uploadInParts(ctx, key, bucket, "raw/orders/data/3.parquet")
			if test.writes {
				if err != nil || errDelete != nil || errUpload != nil {
					t.Errorf("write: %v, delete: %v, upload in parts: %v", err, errDelete, errUpload)
				}
			} else {
				denied("write", err)
				denied("delete", errDelete)
				denied("upload in parts", errUpload)
			}
		})
	}
	for _, file := range others {
		if err := read(ctx, loader.storage.admin(), bucket, file); err != nil {
			t.Errorf("%s is gone: %v", file, err)
		}
	}
}

func uploadInParts(ctx context.Context, client *s3.Client, bucket, name string) error {
	upload, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &bucket, Key: &name})
	if err != nil {
		return err
	}
	part, err := client.UploadPart(ctx, &s3.UploadPartInput{Bucket: &bucket, Key: &name, UploadId: upload.UploadId,
		PartNumber: aws.Int32(1), Body: strings.NewReader("rows")})
	if err != nil {
		return err
	}
	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: &bucket, Key: &name, UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.ETag}}}})
	if err != nil {
		return err
	}
	abandoned, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &bucket, Key: &name})
	if err == nil {
		_, err = client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &bucket, Key: &name, UploadId: abandoned.UploadId})
	}
	return err
}

func TestRequestsOnTablesTakeTheirRights(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createTableAt("raw", "orders", "raw/orders")
	type refusal struct {
		status int
		kind   string
	}
	const allowed = 0
	hiddenTable, hiddenNamespace := refusal{404, "NoSuchTableException"}, refusal{404, "NoSuchNamespaceException"}
	hiddenCatalog, forbidden := refusal{404, "NoSuchWarehouseException"}, refusal{403, "ForbiddenException"}

	requests := map[string]func(catalogClient) answer{
		"list":        func(c catalogClient) answer { return c.send("GET", "/raw/tables", nil) },
		"load":        func(c catalogClient) answer { return c.tryLoad("raw.orders") },
		"credentials": func(c catalogClient) answer { return c.send("GET", "/raw/tables/orders/credentials", nil) },
		"create":      func(c catalogClient) answer { return c.tryTable("raw", "made", nil) },
		"stage":       func(c catalogClient) answer { return c.tryTable("raw", "staged", input{"stage-create": true}) },
		// Without a right to, nobody learns whether there is such a file.
		"register": func(c catalogClient) answer {
			return c.tryRegister("raw", "registered", c.place("raw/loose/metadata/none"))
		},
		"rename": func(c catalogClient) answer { return c.tryRename("raw.orders", "raw.renamed") },
		"drop":   func(c catalogClient) answer { return c.tryDrop("raw.orders") },
	}
	reads := map[string]refusal{"list": {}, "load": {}, "credentials": {}, "create": forbidden, "stage": forbidden, "register": forbidden, "rename": forbidden, "drop": forbidden}
	dropsToo := maps.Clone(reads)
	dropsToo["drop"] = refusal{}
	blind := map[string]refusal{"list": {}, "load": hiddenTable, "credentials": hiddenTable, "create": forbidden, "stage": forbidden,
		"register": forbidden, "rename": hiddenTable, "drop": hiddenTable}
	outside := map[string]refusal{"list": hiddenNamespace, "load": hiddenTable, "credentials": hiddenTable, "create": hiddenNamespace,
		"stage": hiddenNamespace, "register": hiddenNamespace, "rename": hiddenTable, "drop": hiddenTable}
	none := map[string]refusal{}
	for name := range requests {
		none[name] = hiddenCatalog
	}
	// Register then fails for the file that is not there.
	all := map[string]refusal{"list": {}, "load": {}, "credentials": {}, "create": {}, "stage": {}, "register": {400, "BadRequestException"}, "rename": {}, "drop": {}}

	i := 0
	for grant, want := range map[string]map[string]refusal{
		"read lake": reads, "read lake.raw": reads, "read lake.raw.orders": reads, "write lake.raw.orders": dropsToo,
		"write lake.raw.customers": blind, "read lake.raw.order": blind, "write lake.marts": outside, "write archive": none,
		"write lake": all, "write lake.raw": all,
	} {
		i++
		client := loader.another(owner, fmt.Sprintf("client_%d", i), grant)
		t.Run(grant, func(t *testing.T) {
			client.t = t
			for _, name := range []string{"list", "load", "credentials", "create", "stage", "register", "rename", "drop"} {
				got := requests[name](client)
				if want := want[name]; want.status == allowed {
					if got.status >= 300 {
						t.Errorf("%s = %d %s", name, got.status, got.body)
					}
				} else {
					mustBeIcebergError(t, got, want.status, want.kind)
				}
				if got.status >= 300 {
					continue
				}
				// Back to how it was.
				switch name {
				case "create":
					loader.dropTable("raw.made")
				case "rename":
					if back := loader.tryRename("raw.renamed", "raw.orders"); back.status != http.StatusNoContent {
						t.Fatal(back)
					}
				case "drop":
					loader.createTableAt("raw", "orders", "raw/orders")
				}
			}
		})
	}
	loader.mustHaveTables("raw", "orders")
}

func TestTableThatAClientMayNotReadLooksLikeNone(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	for _, name := range []string{"customers", "orders", "orders_2"} {
		loader.createTable("raw", name)
	}
	loader.createTable("marts", "revenue")
	reader := loader.another(owner, "reader", "read lake.raw.orders", "write lake.raw.future")
	reader.mustHaveTables("raw", "orders")

	missing := reader.tryLoad("raw.nothing")
	mustBeIcebergError(t, missing, 404, "NoSuchTableException")
	for _, path := range []string{"raw.customers", "raw.orders_2", "raw.future", "marts.revenue", "nothing.orders", "Raw.orders", "raw.Orders"} {
		namespace, name, _ := strings.Cut(path, ".")
		for _, method := range []string{"GET", "DELETE"} {
			if got := reader.send(method, "/"+namespace+"/tables/"+name, nil); got.status != 404 || got.body != missing.body {
				t.Errorf("%s %s = %d %s, want %s", method, path, got.status, got.body, missing.body)
			}
		}
		if got := reader.send("GET", "/"+namespace+"/tables/"+name+"/credentials", nil); got.body != missing.body {
			t.Errorf("credentials of %s = %d %s", path, got.status, got.body)
		}
		if got := reader.send("HEAD", "/"+namespace+"/tables/"+name, nil); got.status != 404 {
			t.Errorf("exists %s = %d", path, got.status)
		}
		if got := reader.tryRename(path, namespace+".renamed"); got.body != missing.body {
			t.Errorf("rename %s = %d %s", path, got.status, got.body)
		}
	}
	mustBeIcebergError(t, reader.send("GET", "/marts/tables", nil), 404, "NoSuchNamespaceException")
	mustBeIcebergError(t, loader.send("GET", "/nothing/tables", nil), 404, "NoSuchNamespaceException")
	mustBeIcebergError(t, loader.tryTable("nothing", "orders", nil), 404, "NoSuchNamespaceException")
	loader.mustHaveTables("raw", "customers", "orders", "orders_2")
}

func TestDropDeletesTheFilesOfTheTableOnly(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createNamespace("raw_2")
	kept := []string{"raw/order/1.parquet", "raw/orders.parquet", "raw/orders_2/data/1.parquet", "raw_2/orders/data/1.parquet"}
	loader.putFiles(kept...)
	for _, purge := range []string{"", "?purgeRequested=true", "?purgeRequested=false", "?purgeRequested=True", "?purgeRequested=False"} {
		loader.createTableAt("raw", "orders", "raw/orders")
		loader.putFiles("raw/orders/data/1.parquet", "raw/orders/data/day=2026-12-31/2.parquet", "raw/orders/orders")
		if got := loader.send("DELETE", "/raw/tables/orders"+purge, nil); got.status != http.StatusNoContent {
			t.Fatalf("drop%s = %d %s", purge, got.status, got.body)
		}
		loader.mustHaveFiles(kept...)
	}
}

func TestDropDeletesMoreFilesThanStorageListsAtOnce(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTableAt("raw", "orders", "raw/orders")
	files := make(chan string)
	var writers sync.WaitGroup
	admin := loader.storage.admin()
	for range 8 {
		writers.Go(func() {
			for name := range files {
				if err := put(t.Context(), admin, loader.bucket(), name); err != nil {
					t.Error(err)
				}
			}
		})
	}
	for i := range 1001 {
		files <- fmt.Sprintf("raw/orders/data/%d.parquet", i)
	}
	close(files)
	writers.Wait()
	loader.dropTable("raw.orders")
	loader.mustHaveFiles()
}

func TestDropThatFailedCanBeRepeated(t *testing.T) {
	_, loader := startWithNamespace(t)
	isDelete := func(r *http.Request) bool { return r.Method == "POST" && r.URL.Query().Has("delete") }
	isList := func(r *http.Request) bool { return r.Method == "GET" && r.URL.Query().Has("list-type") }
	for step, refuses := range map[string]func(*http.Request) bool{"list": isList, "delete": isDelete} {
		t.Run(step, func(t *testing.T) {
			loader.createTable("raw", "orders")
			loader.storage.proxy.refuses = refuses
			got := loader.tryDrop("raw.orders")
			loader.storage.proxy.refuses = nil
			mustBeIcebergError(t, got, 500, "InternalServerError")
			loader.load("raw.orders")
			loader.dropTable("raw.orders")
			loader.mustHaveFiles()
		})
	}
}

func TestTableIsMadeAndDroppedWholeWhenTheClientGoesAway(t *testing.T) {
	_, loader := startWithNamespace(t)
	body, err := json.Marshal(orders("orders", nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		method, path string
		isLast       func(*http.Request) bool
		tables       int
	}{
		{"POST", "", isObjectCall("PUT"), 1},
		{"DELETE", "/orders", func(r *http.Request) bool { return r.Method == "POST" && r.URL.Query().Has("delete") }, 0},
	} {
		ctx, leave := context.WithCancel(t.Context())
		loader.storage.proxy.refuses = func(r *http.Request) bool {
			if step.isLast(r) {
				leave()
				// The time in which serve learns that the client is gone.
				time.Sleep(200 * time.Millisecond)
			}
			return false
		}
		target := loader.platform.url + "/iceberg/v1/" + loader.prefix + "/namespaces/raw/tables" + step.path
		req, err := http.NewRequestWithContext(ctx, step.method, target, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+loader.token)
		req.Header.Set("Content-Type", "application/json")
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = res.Body.Close()
			t.Fatalf("%s: the client got %d", step.method, res.StatusCode)
		}
		for deadline := time.Now().Add(5 * time.Second); len(loader.tables("raw")) != step.tables; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the namespace has %d tables, want %d", step.method, len(loader.tables("raw")), step.tables)
			}
		}
		if files := loader.storage.files(t, loader.bucket()); len(files) != step.tables {
			t.Errorf("%s: files = %q", step.method, files)
		}
	}
}

func TestNamespaceThatHoldsATableIsNotDropped(t *testing.T) {
	_, loader := startWithNamespace(t)
	loader.createTable("raw", "orders")
	mustBeIcebergError(t, loader.send("DELETE", "/raw", nil), 409, "NamespaceNotEmptyException")
	loader.load("raw.orders")
	loader.dropTable("raw.orders")
	loader.dropNamespace("raw")
}

func TestNamespaceDroppedWhileItGetsATableKeepsNone(t *testing.T) {
	_, loader := startWithNamespace(t)
	// One try can pass by luck.
	for range 8 {
		var created, dropped int
		var requests sync.WaitGroup
		requests.Go(func() { created = loader.tryTable("raw", "orders", nil).status })
		requests.Go(func() { dropped = loader.send("DELETE", "/raw", nil).status })
		requests.Wait()
		switch {
		case created == http.StatusOK && dropped == http.StatusConflict:
			loader.dropTable("raw.orders")
		case created == http.StatusNotFound && dropped == http.StatusNoContent:
			loader.createNamespace("raw")
			loader.mustHaveTables("raw")
		default:
			t.Fatalf("create = %d, drop = %d", created, dropped)
		}
		loader.mustHaveFiles()
	}
}

func TestRenamedTableKeepsItsFilesAndUUID(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	made := loader.createTable("raw", "orders")
	loader.createTable("raw", "customers")
	reader := loader.another(owner, "reader", "read lake.raw.orders")

	mustBeIcebergError(t, loader.tryRename("raw.orders", "raw.customers"), 409, "AlreadyExistsException")
	mustBeIcebergError(t, loader.tryRename("raw.nothing", "raw.purchases"), 404, "NoSuchTableException")
	for _, to := range []string{"marts.orders", "nothing.orders", ".orders"} {
		mustBeIcebergError(t, loader.tryRename("raw.orders", to), 400, "BadRequestException")
	}
	loader.mustHaveTables("raw", "customers", "orders")

	if got := loader.tryRename("raw.orders", "raw.purchases"); got.status != http.StatusNoContent || got.body != "" {
		t.Fatalf("rename = %d %s", got.status, got.body)
	}
	renamed := loader.load("raw.purchases")
	if renamed.Metadata != made.Metadata || *renamed.MetadataLocation != *made.MetadataLocation {
		t.Errorf("renamed = %+v, was %+v", renamed.Metadata, made.Metadata)
	}
	if want := "/raw/tables/purchases/credentials"; !strings.HasSuffix(renamed.Config["client.refresh-credentials-endpoint"], want) {
		t.Errorf("the keys are renewed at %q", renamed.Config["client.refresh-credentials-endpoint"])
	}
	mustBeIcebergError(t, loader.tryLoad("raw.orders"), 404, "NoSuchTableException")
	// A grant is on the name.
	mustBeIcebergError(t, reader.tryLoad("raw.purchases"), 404, "NoSuchTableException")
	loader.createTable("raw", "orders")
	reader.load("raw.orders")
}

// The metadata of a table with this location and these snapshots, as a client writes it.
func (c catalogClient) metadataFile(location string, snapshots ...input) input {
	c.t.Helper()
	name := "for_its_metadata"
	made := c.createTable("raw", name)
	defer c.dropTable("raw." + name)
	metadata := input{}
	if err := json.Unmarshal([]byte(c.storage.content(c.t, c.bucket(), strings.TrimPrefix(*made.MetadataLocation, c.place("")))), &metadata); err != nil {
		c.t.Fatal(err)
	}
	metadata["location"] = location
	if len(snapshots) > 0 {
		last := snapshots[len(snapshots)-1]
		metadata["snapshots"], metadata["current-snapshot-id"] = snapshots, last["snapshot-id"]
		metadata["last-updated-ms"], metadata["last-sequence-number"] = last["timestamp-ms"], last["sequence-number"]
	}
	return metadata
}

func (c catalogClient) putJSON(path string, content any) {
	c.t.Helper()
	text, err := json.Marshal(content)
	if err != nil {
		c.t.Fatal(err)
	}
	c.putText(path, string(text))
}

func (c catalogClient) putText(path, text string) {
	c.t.Helper()
	bucket := c.bucket()
	_, err := c.storage.admin().PutObject(c.t.Context(), &s3.PutObjectInput{Bucket: &bucket, Key: &path, Body: strings.NewReader(text)})
	if err != nil {
		c.t.Fatal(err)
	}
}

func TestClientRegistersATable(t *testing.T) {
	_, loader := startWithNamespace(t)
	metadata := loader.metadataFile(loader.place("raw/shop/orders"))
	file := "raw/shop/orders/metadata/00004-x.metadata.json"
	loader.putJSON(file, metadata)
	loader.putFiles("raw/shop/orders/data/1.parquet")

	registered := loader.mustGiveTable(loader.tryRegister("raw", "orders", loader.place(file)))
	if registered.Metadata.UUID != metadata["table-uuid"] || registered.Metadata.Location != metadata["location"] || *registered.MetadataLocation != loader.place(file) {
		t.Errorf("registered = %+v at %s", registered.Metadata, *registered.MetadataLocation)
	}
	if err := read(t.Context(), registered.s3(), loader.bucket(), "raw/shop/orders/data/1.parquet"); err != nil {
		t.Errorf("read with the key: %v", err)
	}
	if got := loader.load("raw.orders"); got.Metadata != registered.Metadata {
		t.Errorf("loaded = %+v, registered %+v", got.Metadata, registered.Metadata)
	}
	loader.mustHaveFiles("raw/shop/orders/data/1.parquet", file)

	overwrite := loader.send("POST", "/raw/register", input{"name": "orders", "metadata-location": loader.place(file), "overwrite": true})
	mustBeIcebergError(t, overwrite, 409, "AlreadyExistsException")
	mustBeIcebergError(t, loader.tryRegister("raw", "orders", loader.place(file)), 409, "AlreadyExistsException")
	// Two names for one table's files: a drop of one would take them from the other.
	mustBeIcebergError(t, loader.tryRegister("raw", "again", loader.place(file)), 400, "BadRequestException")

	loader.dropTable("raw.orders")
	loader.mustHaveFiles()
}

func TestMetadataFileThatCannotBeRegisteredIsRefused(t *testing.T) {
	owner, loader := startWithNamespace(t)
	loader.createNamespace("marts")
	writer := loader.another(owner, "writer", "write lake.raw")
	const secret = "a-secret-of-another-namespace"
	loader.putText("marts/orders/metadata/1.metadata.json", secret)
	loader.putText("raw/text/1.metadata.json", secret)
	loader.putText("raw/list/1.metadata.json", "[]")
	good := loader.metadataFile(loader.place("raw/good"))
	with := func(key string, value any) input {
		changed := maps.Clone(good)
		changed[key] = value
		return changed
	}
	loader.putJSON("marts/good/1.metadata.json", loader.metadataFile(loader.place("marts/good")))
	loader.putJSON("raw/of_marts/1.metadata.json", with("location", loader.place("marts/orders")))
	loader.putJSON("raw/of_raw/1.metadata.json", with("location", loader.place("raw")))
	loader.putJSON("raw/of_all/1.metadata.json", with("location", loader.place("raw/*")))
	loader.putJSON("raw/outside/1.metadata.json", with("location", loader.place("raw/elsewhere")))
	loader.putJSON("raw/no_uuid/1.metadata.json", with("table-uuid", nil))
	loader.putJSON("raw/version/1.metadata.json", with("format-version", 9))
	version1 := maps.Clone(good)
	maps.Copy(version1, input{"format-version": 1, "location": loader.place("raw/old")})
	delete(version1, "last-sequence-number")
	delete(version1, "table-uuid")
	loader.putJSON("raw/old/1.metadata.json", version1)

	for _, location := range []string{
		loader.place("marts/orders/metadata/1.metadata.json"), loader.place("marts/good/1.metadata.json"),
		loader.place("raw/../marts/good/1.metadata.json"), loader.place("raw/nothing.metadata.json"), loader.place("raw/"), "", "/etc/passwd",
		"file:///etc/passwd", "http://127.0.0.1:9000/raw/good/1.metadata.json", loader.place("raw/text/1.metadata.json"),
		loader.place("raw/list/1.metadata.json"), loader.place("raw/of_marts/1.metadata.json"), loader.place("raw/of_raw/1.metadata.json"),
		loader.place("raw/of_all/1.metadata.json"), loader.place("raw/outside/1.metadata.json"), loader.place("raw/no_uuid/1.metadata.json"),
		loader.place("raw/version/1.metadata.json"), loader.place("raw/old/1.metadata.json"),
	} {
		got := writer.tryRegister("raw", "orders", location)
		mustBeIcebergError(t, got, 400, "BadRequestException")
		if strings.Contains(got.body, secret) {
			t.Errorf("%s = %s, which tells what the file holds", location, got.body)
		}
	}
	loader.mustHaveTables("raw")
	loader.mustHaveTables("marts")
}

func TestGrantsOutliveATableThatAClientDrops(t *testing.T) {
	owner, loader := startWithNamespace(t)
	reader := loader.another(owner, "reader", "read lake.raw.orders")
	waiting := []string{"loader write lake", "reader read lake.raw.orders waiting"}
	owner.mustHaveGrants("sales", waiting...)
	loader.createTable("raw", "orders")
	owner.mustHaveGrants("sales", "loader write lake", "reader read lake.raw.orders")
	reader.load("raw.orders")
	loader.dropTable("raw.orders")
	owner.mustHaveGrants("sales", waiting...)
	loader.createTable("raw", "orders")
	reader.load("raw.orders")
}
