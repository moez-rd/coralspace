package api_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/apache/arrow-go/v18/arrow/array"

	"github.com/moez-rd/coralspace/internal/db/dbtest"
)

// The image of runners/dlt, and a database for it to load. Its containers share the network of Docker's machine, so they
// reach what listens on loopback here.
type dltLoading struct {
	targeting
	image string
	// As its admin, and as the user of the connection.
	source, user *url.URL
	one          launcher
	reader       catalogClient
	// Held while a run is queued, so that each test claims its own.
	claiming *sync.Mutex
}

func startDlt(t *testing.T, tables string) dltLoading {
	t.Helper()
	image := os.Getenv("CORALSPACE_TEST_DLT_IMAGE")
	if image == "" {
		t.Skip("needs Docker and the image of runners/dlt: run `just test`")
	}
	rust := startRustFS(t)
	// Without the proxy, which containers do not reach.
	c := startTargetingOn(t, testTools(t), rust, rust.BuiltIn)

	server := os.Getenv("CORALSPACE_TEST_DATABASE_URL")
	name, password := "shop_"+strings.ToLower(rand.Text()), rand.Text()
	dbtest.Exec(t, server, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s' IN ROLE pg_read_all_data", name, password))
	t.Cleanup(func() { dbtest.Exec(t, server, "DROP ROLE "+name) })
	source, err := url.Parse(dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	dbtest.Exec(t, source.String(), tables)
	user := *source
	user.User = url.UserPassword(name, password)
	reader := catalogClient{t: t, platform: c.platform}.another(c.owner, "reader", "read lake")
	return dltLoading{c, image, source, &user, c.launcher(t, "one"), reader, &sync.Mutex{}}
}

type dltRun struct {
	events   []map[string]any
	log      string
	exitCode int
}

func (r dltRun) result() map[string]any { return r.events[len(r.events)-1] }

func (r dltRun) mustLoad(t *testing.T, rows map[string]any) {
	t.Helper()
	tables := map[string]any{}
	for table, count := range rows {
		tables[table] = map[string]any{"rows": count}
	}
	want := map[string]any{"event": "result", "status": "ok", "result": map[string]any{"tables": tables}}
	if r.exitCode != 0 || !reflect.DeepEqual(r.result(), want) {
		t.Fatalf("exit code %d, result = %v, want %v, log:\n%s", r.exitCode, r.result(), want, r.log)
	}
}

func (r dltRun) mustFail(t *testing.T, reason string) {
	t.Helper()
	said, _ := r.result()["error"].(string)
	if r.exitCode != 1 || r.result()["status"] != "error" || !strings.Contains(said, reason) {
		t.Errorf("exit code %d, result = %v, want the error %q, log:\n%s", r.exitCode, r.result(), reason, r.log)
	}
}

// Runs the ingestion of this name. What the change does to the run spec comes last.
func (d dltLoading) run(t *testing.T, name, mode string, tables []string, changes ...func(spec map[string]any)) dltRun {
	t.Helper()
	d.claiming.Lock()
	d.runNow(d.owner, name)
	claimed := d.one.claim()
	d.claiming.Unlock()

	spec := claimed.Spec
	spec["parameters"] = input{"tables": tables, "write_mode": mode}
	serve, err := url.Parse(d.url)
	if err != nil {
		t.Fatal(err)
	}
	spec["catalog"].(map[string]any)["uri"] = "http://serve:" + serve.Port() + "/iceberg"
	port, err := strconv.Atoi(d.user.Port())
	if err != nil {
		t.Fatal(err)
	}
	password, _ := d.user.User.Password()
	spec["connection"] = map[string]any{"kind": "postgres", "secret": password, "fields": map[string]any{
		"host": d.user.Hostname(), "port": port, "database": d.user.Path[1:], "user": d.user.User.Username(), "sslmode": "disable",
	}}
	for _, change := range changes {
		change(spec)
	}
	text, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}

	address := "127.0.0.1"
	if runtime.GOOS != "linux" {
		// Docker's machine is a virtual one, and this leads from there to the one that runs the test.
		address = "host-gateway"
	}
	container := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--interactive", "--network", "host", "--add-host", "serve:"+address, d.image)
	var events, log bytes.Buffer
	container.Stdin, container.Stdout, container.Stderr = bytes.NewReader(text), &events, &log
	_ = container.Run()
	made := dltRun{log: log.String(), exitCode: container.ProcessState.ExitCode()}
	for line := range strings.Lines(events.String()) {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%q on the standard output: %v", line, err)
		}
		made.events = append(made.events, event)
	}
	if len(made.events) == 0 {
		t.Fatalf("exit code %d without an event: %s", made.exitCode, made.log)
	}
	secrets := []string{password, claimed.token()}
	if spec["namespace_key"] != nil {
		key := claimed.namespaceKey(t)
		secrets = append(secrets, key.SecretAccessKey, key.SessionToken)
	}
	for _, secret := range secrets {
		if strings.Contains(events.String()+log.String(), secret) {
			t.Errorf("the secret %q is in the events or the log", secret)
		}
	}
	d.one.finish(claimed.ID, made.exitCode, "")
	return made
}

// Each as JSON, with the columns in the order of their names.
func (d dltLoading) mustHold(t *testing.T, path string, want ...string) {
	t.Helper()
	loaded, err := d.reader.inGo().LoadTable(t.Context(), strings.Split(path, "."))
	if err != nil {
		t.Fatal(err)
	}
	found, err := loaded.Scan().ToArrowTable(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer found.Release()
	var got []string
	for reader := array.NewTableReader(found, 0); reader.Next(); {
		text, err := reader.RecordBatch().MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		var rows []json.RawMessage
		if err := json.Unmarshal(text, &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			got = append(got, string(row))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("rows of %s =\n%s\nwant\n%s", path, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDltLoadsTablesWithTheirTypes(t *testing.T) {
	d := startDlt(t, `
CREATE TYPE mood AS ENUM ('good', 'bad');
CREATE SCHEMA shop;
CREATE TABLE shop."OrderItems" (id int PRIMARY KEY, "productName" text NOT NULL);
INSERT INTO shop."OrderItems" VALUES (1, 'tea'), (2, 'rice');
CREATE TABLE empty (id int PRIMARY KEY, name text);
CREATE TABLE kinds (
    a smallint, b bigint, c real, d double precision, e numeric, f numeric(12, 2), g numeric(50, 10), h varchar(5), i bytea,
    j date, k time, l timetz, m timestamp, n timestamptz, o interval, p uuid, q json, r jsonb, s int[], t mood, u inet, v bool
);
INSERT INTO kinds (a) VALUES (2);
INSERT INTO kinds VALUES (
    1, 9007199254740993, 1.5, 0.1, 12.345678901, 1.25, 1234567890123456789012345678901234567890.5, 'abc', '\x0001',
    '2026-12-31', '10:11:12.123456', '10:11:12+07', '2026-12-31 10:11:12.123456', '2026-12-31 10:11:12+07', '1 day 2 hours',
    'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', '{"a": 1}', '{"b": [1, 2]}', '{1,2}', 'bad', '10.0.0.1/8', true
);`)
	got := d.run(t, "orders", "append", []string{"shop.OrderItems", "empty", "public.kinds"})
	got.mustLoad(t, map[string]any{"raw.order_items": 2.0, "raw.empty": 0.0, "raw.kinds": 2.0})
	wantEvents := []map[string]any{
		{"event": "loading", "source": "shop.OrderItems", "table": "raw.order_items"}, {"event": "loaded", "table": "raw.order_items", "rows": 2.0},
		{"event": "loading", "source": "public.empty", "table": "raw.empty"}, {"event": "loaded", "table": "raw.empty", "rows": 0.0},
		{"event": "loading", "source": "public.kinds", "table": "raw.kinds"}, {"event": "loaded", "table": "raw.kinds", "rows": 2.0},
	}
	if events := got.events[:len(got.events)-1]; !reflect.DeepEqual(events, wantEvents) {
		t.Errorf("events = %v", events)
	}

	d.mustHold(t, "raw.order_items", `{"id":1,"product_name":"tea"}`, `{"id":2,"product_name":"rice"}`)
	d.mustHold(t, "raw.empty")
	d.mustHold(t, "raw.kinds",
		`{"a":1,"b":9007199254740993,"c":1.5,"d":0.1,"e":"12.345678901","f":"1.25","g":"1234567890123456789012345678901234567890.5000000000",`+
			`"h":"abc","i":"AAE=","j":"2026-12-31","k":"10:11:12.123456","l":"10:11:12+07","m":"2026-12-31T10:11:12.123456",`+
			`"n":"2026-12-31T03:11:12Z","o":"1 day 02:00:00","p":"a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11","q":"{\"a\": 1}",`+
			`"r":"{\"b\": [1, 2]}","s":"[1,2]","t":"bad","u":"10.0.0.1/8","v":true}`,
		`{"a":2,"b":null,"c":null,"d":null,"e":null,"f":null,"g":null,"h":null,"i":null,"j":null,"k":null,"l":null,"m":null,`+
			`"n":null,"o":null,"p":null,"q":null,"r":null,"s":null,"t":null,"u":null,"v":null}`)
	var types []string
	for _, column := range d.owner.table("lake.raw.kinds").Columns {
		types = append(types, column.Name+" "+column.Type)
	}
	if want := []string{
		"a BIGINT", "b BIGINT", "c DOUBLE", "d DOUBLE", "e DECIMAL(38,9)", "f DECIMAL(12,2)", "g VARCHAR", "h VARCHAR", "i BLOB", "j DATE",
		"k TIME", "l VARCHAR", "m TIMESTAMP", "n TIMESTAMP WITH TIME ZONE", "o VARCHAR", "p VARCHAR", "q VARCHAR", "r VARCHAR", "s VARCHAR",
		"t VARCHAR", "u VARCHAR", "v BOOLEAN",
	}; !slices.Equal(types, want) {
		t.Errorf("columns = %q", types)
	}
}

func TestDltWritesInEachMode(t *testing.T) {
	d := startDlt(t, `
CREATE TABLE append (id int PRIMARY KEY, status text);
INSERT INTO append VALUES (1, 'new'), (2, 'new');
CREATE TABLE replace (LIKE append INCLUDING ALL); INSERT INTO replace TABLE append;
CREATE TABLE emptied (LIKE append INCLUDING ALL); INSERT INTO emptied TABLE append;
CREATE TABLE upsert (LIKE append INCLUDING ALL); INSERT INTO upsert TABLE append;
CREATE TABLE insert_only (LIKE append INCLUDING ALL); INSERT INTO insert_only TABLE append;`)
	const change = `UPDATE %[1]s SET status = 'paid' WHERE id = 1; DELETE FROM %[1]s WHERE id = 2; INSERT INTO %[1]s VALUES (3, 'new')`
	for table, test := range map[string]struct {
		mode, change string
		rows         float64
		want         []string
	}{
		"append":      {"append", change, 2, []string{`{"id":1,"status":"new"}`, `{"id":1,"status":"paid"}`, `{"id":2,"status":"new"}`, `{"id":3,"status":"new"}`}},
		"replace":     {"replace", change, 2, []string{`{"id":1,"status":"paid"}`, `{"id":3,"status":"new"}`}},
		"emptied":     {"replace", "DELETE FROM %s", 0, nil},
		"upsert":      {"upsert", change, 2, []string{`{"id":1,"status":"paid"}`, `{"id":2,"status":"new"}`, `{"id":3,"status":"new"}`}},
		"insert_only": {"insert-only", change, 2, []string{`{"id":1,"status":"new"}`, `{"id":2,"status":"new"}`, `{"id":3,"status":"new"}`}},
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			d.run(t, table, test.mode, []string{table}).mustLoad(t, map[string]any{"raw." + table: 2.0})
			d.mustHold(t, "raw."+table, `{"id":1,"status":"new"}`, `{"id":2,"status":"new"}`)
			dbtest.Exec(t, d.source.String(), fmt.Sprintf(test.change, table))
			d.run(t, table, test.mode, []string{table}).mustLoad(t, map[string]any{"raw." + table: test.rows})
			d.mustHold(t, "raw."+table, test.want...)
		})
	}
}

func TestDltFollowsTheColumnsOfItsSource(t *testing.T) {
	d := startDlt(t, `
CREATE TABLE changed (id int PRIMARY KEY, amount numeric(5, 2), gone text NOT NULL); INSERT INTO changed VALUES (1, 1.5, 'x');
CREATE TABLE rescaled (id int PRIMARY KEY, amount numeric(5, 2)); INSERT INTO rescaled VALUES (1, 1.5);
CREATE TABLE retyped (id int PRIMARY KEY, amount int); INSERT INTO retyped VALUES (1, 1);`)
	for table, test := range map[string]struct {
		change, refused string
		want            []string
	}{
		"changed": {
			"ALTER TABLE changed ALTER amount TYPE numeric(12, 2), DROP gone, ADD fresh text NOT NULL DEFAULT 'y'; UPDATE changed SET amount = 1234567.25", "",
			[]string{`{"amount":"1.5","fresh":null,"gone":"x","id":1}`, `{"amount":"1234567.25","fresh":"y","gone":null,"id":1}`},
		},
		"rescaled": {
			"ALTER TABLE rescaled ALTER amount TYPE numeric(12, 4)",
			"public.rescaled: ValidationError: Cannot change column type: amount: decimal(5, 2) -> decimal(12, 4)", []string{`{"amount":"1.5","id":1}`},
		},
		"retyped": {
			"ALTER TABLE retyped ALTER amount TYPE text",
			"public.retyped: ValidationError: Cannot change column type: amount: long -> string", []string{`{"amount":1,"id":1}`},
		},
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			d.run(t, table, "append", []string{table}).mustLoad(t, map[string]any{"raw." + table: 1.0})
			dbtest.Exec(t, d.source.String(), test.change)
			again := d.run(t, table, "append", []string{table})
			if test.refused == "" {
				again.mustLoad(t, map[string]any{"raw." + table: 1.0})
			} else {
				again.mustFail(t, test.refused)
			}
			d.mustHold(t, "raw."+table, test.want...)
		})
	}
}

func TestDltSaysWhyItFails(t *testing.T) {
	d := startDlt(t, `
CREATE TABLE orders (id int PRIMARY KEY); INSERT INTO orders VALUES (1);
CREATE TABLE keyless (id int);
CREATE SCHEMA other; CREATE TABLE other.orders (id int);
CREATE TABLE precise (id int, amount numeric); INSERT INTO precise VALUES (1, 0.1234567890123);`)
	connection := func(field string, value any) func(map[string]any) {
		return func(spec map[string]any) {
			spec["connection"].(map[string]any)["fields"].(map[string]any)[field] = value
		}
	}
	t.Run("with write", func(t *testing.T) {
		for name, test := range map[string]struct {
			mode   string
			tables []string
			change func(spec map[string]any)
			want   string
		}{
			"missing": {"append", []string{"orders", "shop.orders"}, nil, "the database has no table shop.orders that its user may read"},
			"keyless": {"upsert", []string{"orders", "keyless"}, nil, "public.keyless has no primary key, which upsert tells its rows apart by"},
			"twice":   {"append", []string{"orders", "other.orders"}, nil, "public.orders and other.orders would both be loaded into the table orders"},
			"precise": {"append", []string{"precise"}, nil, "public.precise: ArrowInvalid: Rescaling Decimal value would cause data loss"},
			"password": {"append", []string{"orders"}, func(spec map[string]any) {
				spec["connection"].(map[string]any)["secret"] = "not the password"
			}, "password authentication failed"},
			"without_tls": {"append", []string{"orders"}, connection("sslmode", "require"), "server does not support SSL"},
			"token": {"append", []string{"orders"}, func(spec map[string]any) {
				spec["catalog"].(map[string]any)["token"] = "e30.e30.e30"
			}, "the token is not valid, or no longer is"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var changes []func(map[string]any)
				if test.change != nil {
					changes = append(changes, test.change)
				}
				d.run(t, name, test.mode, test.tables, changes...).mustFail(t, test.want)
			})
		}
	})

	takeWrite := func(map[string]any) { d.owner.giveAccount("sales", d.loader.ID, "read", "lake.raw") }
	d.run(t, "orders", "append", []string{"orders"}, takeWrite).mustFail(t, "takes write on the")
	d.run(t, "orders", "append", []string{"orders"}).mustFail(t, "the service account of this run has no write on lake.raw")
	if got := d.owner.namespaces("sales", "lake"); len(got) != 0 {
		t.Errorf("namespaces = %q, want none, since no run loaded a table", got)
	}
}

func TestDltChecksTheServerOfItsConnection(t *testing.T) {
	d := startDlt(t, "CREATE TABLE orders (id int PRIMARY KEY); INSERT INTO orders VALUES (1);")
	server := withTLS(t, d.source.Host, companyCA.serverOf(t, "serve"))
	_, text, err := net.SplitHostPort(server)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	through := func(mode, ca string) func(map[string]any) {
		return func(spec map[string]any) {
			fields := spec["connection"].(map[string]any)["fields"].(map[string]any)
			fields["host"], fields["port"], fields["sslmode"] = "serve", port, mode
			if ca != "" {
				fields["ca"] = ca
			}
		}
	}
	d.run(t, "orders", "replace", []string{"orders"}, through("verify-full", companyCA.pem())).mustLoad(t, map[string]any{"raw.orders": 1.0})
	d.run(t, "orders", "replace", []string{"orders"}, through("require", "")).mustLoad(t, map[string]any{"raw.orders": 1.0})
	d.run(t, "orders", "replace", []string{"orders"}, through("verify-full", "")).mustFail(t, "certificate verify failed")
}
