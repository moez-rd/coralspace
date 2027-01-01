package e2e_test

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const repository = "https://github.com/moez-rd/coralspace.git"

// A tag of this repository that holds examples/dbt-shop as the test expects it. After a change there, make a new one.
func shopRef() string {
	if ref := os.Getenv("CORALSPACE_E2E_SHOP_REF"); ref != "" {
		return ref
	}
	return "dbt-shop-1"
}

func shopCommit(t *testing.T) string {
	t.Helper()
	ref := shopRef()
	found := mustDocker(t, "run", "--rm", "--entrypoint", "git", dbtImage, "ls-remote", repository, ref, ref+"^{}")
	if found == "" {
		t.Fatalf("%s has no tag or branch %s: push it, or name another in CORALSPACE_E2E_SHOP_REF", repository, ref)
	}
	// Of an annotated tag, the last line has the commit.
	lines := strings.Split(found, "\n")
	commit, _, _ := strings.Cut(lines[len(lines)-1], "\t")
	return commit
}

func TestTwoProjectsOnOnePlatform(t *testing.T) {
	p := running(t)
	commit := shopCommit(t)
	alice, bob := p.signIn(t, "alice"), p.signIn(t, "bob")
	if got := bob.api(t, http.MethodPost, "/platform/projects", input{"name": "gamma", "ownerEmail": bob.email, "memoryQuota": "1 GiB"}); got.status != http.StatusForbidden {
		t.Errorf("a user who is no platform admin creates a project: %s", got)
	}
	for name, owner := range map[string]struct{ email, memory string }{"alpha": {alice.email, "5 GiB"}, "beta": {bob.email, "3 GiB"}} {
		alice.must(t, http.StatusCreated, http.MethodPost, "/platform/projects", input{"name": name, "ownerEmail": owner.email, "memoryQuota": owner.memory}, nil)
	}
	alpha, beta := alice.in("alpha"), bob.in("beta")
	want := inPostgres(t, p)

	built := t.Run("each loads, builds and queries its tables", func(t *testing.T) {
		t.Run("alpha", func(t *testing.T) {
			t.Parallel()
			alpha.create(t, "catalogs", input{"name": "lake"})
			alpha.loadAndBuild(t, commit, want)
		})
		t.Run("beta", func(t *testing.T) {
			t.Parallel()
			beta.create(t, "storages", input{
				"name": "outside", "endpoint": "http://external-s3:9001", "pathStyle": true, "accessKeyId": "external-demo", "secretAccessKey": "external-demo-secret",
			})
			beta.create(t, "catalogs", input{"name": "lake", "storage": "outside"})
			beta.loadAndBuild(t, commit, want)
		})
	})
	if !built {
		t.FailNow()
	}

	for name, test := range map[string]func(*testing.T){
		"dbt on a computer outside":                    func(t *testing.T) { testDbtOutside(t, alpha, want) },
		"apart from each other":                        func(t *testing.T) { testIsolation(t, alpha, beta) },
		"SQL that reaches for more":                    func(t *testing.T) { testHostileSQL(t, alpha, want) },
		"a grant taken away":                           func(t *testing.T) { testGrantTaken(t, alpha) },
		"a run without the grant":                      func(t *testing.T) { testRunWithoutGrant(t, alpha) },
		"what a run reaches, and the end of its token": func(t *testing.T) { testRunReaches(t, alpha) },
		"what query reaches":                           func(t *testing.T) { testQueryReaches(t, p) },
		"internal networks without the host":           func(t *testing.T) { testIsolatedGateway(t, p) },
		"commits whose answer is lost":                 func(t *testing.T) { testLostAnswers(t, alpha) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t)
		})
	}
}

// Both PostgreSQL and DuckDB understand it: the number of rows, and a hash of all their values.
const digest = "SELECT count(*) || ' ' || md5(string_agg(concat_ws('|', %s), ',' ORDER BY %s)) FROM %s"

var shopTables = []struct{ namespace, table, columns, order string }{
	{"raw", "customers", "id, name, city, joined_on", "id"},
	{"raw", "products", "id, name, price", "id"},
	{"raw", "orders", "id, customer_id, status, extract(epoch FROM ordered_at)::bigint", "id"},
	{"raw", "order_items", "order_id, product_id, quantity", "order_id, product_id"},
	{"marts", "order_totals", "order_id, customer_id, status, extract(epoch FROM ordered_at)::bigint, items, total", "order_id"},
	{"marts", "daily_sales", "day, orders, total", "day"},
	{"marts", "customer_sales", "customer_id, name, city, orders, total", "customer_id"},
}

// The models of examples/dbt-shop, as PostgreSQL computes them from the source.
const shopModels = `WITH order_totals AS (
	SELECT o.id AS order_id, o.customer_id, o.status, o.ordered_at, sum(i.quantity) AS items, sum(i.quantity * p.price)::decimal(18, 2) AS total
	FROM orders o JOIN order_items i ON i.order_id = o.id JOIN products p ON p.id = i.product_id GROUP BY o.id
), daily_sales AS (
	SELECT (ordered_at AT TIME ZONE 'UTC')::date AS day, count(*) AS orders, sum(total)::decimal(18, 2) AS total
	FROM order_totals WHERE status <> 'cancelled' GROUP BY 1
), customer_sales AS (
	SELECT c.id AS customer_id, c.name, c.city, count(t.order_id) AS orders, coalesce(sum(t.total), 0)::decimal(18, 2) AS total
	FROM customers c LEFT JOIN order_totals t ON t.customer_id = c.id AND t.status <> 'cancelled' GROUP BY c.id
) `

// By the name of a table, the digest that it must have in a catalog.
func inPostgres(t *testing.T, p platform) map[string]string {
	t.Helper()
	want := map[string]string{}
	for _, one := range shopTables {
		want[one.table] = mustDocker(t, "exec", p.container("source-postgres"), "psql", "--username=postgres", "--dbname=shop", "--tuples-only", "--no-align",
			"--command", shopModels+fmt.Sprintf(digest, one.columns, one.order, one.table))
	}
	return want
}

func (p project) mustHoldShop(t *testing.T, want map[string]string, namespace, of string) {
	t.Helper()
	for _, one := range shopTables {
		if one.namespace == of {
			p.mustGive(t, fmt.Sprintf(digest, one.columns, one.order, "lake."+namespace+"."+one.table), fmt.Sprintf(`[["%s"]]`, want[one.table]))
		}
	}
}

func (p project) transformation(name, namespace, account, selected string) input {
	return input{
		"name": name, "tool": "dbt", "connection": "code", "ref": shopRef(), "path": "examples/dbt-shop",
		"catalog": "lake", "namespace": namespace, "runAs": account, "parameters": input{"command": "build", "select": selected},
	}
}

func (p project) loadAndBuild(t *testing.T, commit string, want map[string]string) {
	t.Helper()
	p.create(t, "connections", input{"name": "shop", "secret": "shop-reader-secret", "postgres": input{
		"host": "source-postgres", "database": "shop", "user": "shop_reader", "sslmode": "disable",
	}})
	p.create(t, "connections", input{"name": "code", "git": input{"url": repository}})
	p.account(t, "loader", "write lake")
	p.create(t, "ingestions", input{
		"name": "shop", "tool": "dlt", "connection": "shop", "catalog": "lake", "namespace": "raw", "runAs": "loader",
		"parameters": input{"tables": []string{"customers", "products", "orders", "order_items"}},
	})
	p.start(t, "/ingestions/shop").mustSucceed(`{"tables": {
		"raw.customers": {"rows": 100}, "raw.products": {"rows": 8}, "raw.orders": {"rows": 1000}, "raw.order_items": {"rows": 3000}
	}}`)
	p.mustHoldShop(t, want, "raw", "raw")

	p.create(t, "transformations", p.transformation("marts", "marts", "loader", ""))
	p.start(t, "/transformations/marts").mustSucceed(`{"commit": "` + commit + `", "nodes": {"success": 3, "pass": 8}}`)
	p.mustHoldShop(t, want, "marts", "marts")

	for _, statement := range []string{"EXPLAIN SELECT * FROM lake.raw.orders", "INSERT INTO lake.raw.products VALUES (9, 'Free', 0)"} {
		if got := p.sql(t, statement); got.status != http.StatusForbidden || got.reason == "" {
			t.Errorf("%s = %+v, want it refused", statement, got)
		}
	}
	p.mustHoldShop(t, want, "raw", "raw")
}

// Follows the guide to the letter, but for what the reader is told to change.
func testDbtOutside(t *testing.T, p project, want map[string]string) {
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
	profile = strings.NewReplacer("http://127.0.0.1:8080", p.url, "sales/lake", p.name+"/lake").Replace(profile)
	ana := p.account(t, "ana", "read lake.raw", "write lake.dev_ana")
	// With the extensions of the image, which are the same: to download them takes most of a minute.
	const script = `set -e
		mkdir /tmp/.dbt /tmp/.duckdb
		ln -s /app/extensions /tmp/.duckdb/extensions
		cat > /tmp/.dbt/profiles.yml
		git clone --quiet --depth 1 --branch $0 $1 /tmp/code
		cd /tmp/code/examples/dbt-shop
		dbt build
		echo "== into marts"
		sed -i 's/schema: dev_ana/schema: marts/' /tmp/.dbt/profiles.yml
		! dbt build`
	output, err := outside(t, dbtImage, profile, map[string]string{"CORALSPACE_CLIENT_ID": ana.id, "DBT_ENV_SECRET_CORALSPACE": ana.secret},
		"sh", "-c", script, shopRef(), repository)
	_, refused, both := strings.Cut(output, "== into marts")
	if err != nil || !both || !strings.Contains(refused, "takes write on") {
		t.Errorf("want a build, and another that is refused: %v\n%s", err, output)
	}
	p.mustHoldShop(t, want, "dev_ana", "marts")
	p.mustHoldShop(t, want, "marts", "marts")
}

func testIsolation(t *testing.T, alpha, beta project) {
	keeper := alpha.account(t, "keeper", "write lake.secret")
	const script = `
import os, duckdb
db = duckdb.connect(config={"extension_directory": "/app/extensions"})
[db.load_extension(name) for name in ("httpfs", "avro", "iceberg")]
db.sql(f"CREATE SECRET one (TYPE iceberg, TOKEN '{os.environ['TOKEN']}')")
db.sql(f"ATTACH 'alpha/lake' AS lake (TYPE iceberg, ENDPOINT '{os.environ['SERVE']}/iceberg', SECRET one)")
db.sql("CREATE SCHEMA lake.secret")
db.sql("CREATE TABLE lake.secret.salaries AS SELECT 7 AS id")
`
	if output, err := outside(t, dbtImage, script, map[string]string{"SERVE": alpha.url, "TOKEN": alpha.token(t, keeper)}, "python", "-"); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	alpha.mustGive(t, "FROM lake.secret.salaries", "[[7]]")
	var file [][]string
	if err := json.Unmarshal([]byte(alpha.sql(t, "SELECT file_path FROM iceberg_metadata('lake.secret.salaries')").rows), &file); err != nil || len(file) != 1 {
		t.Fatalf("files of the table = %v, %v", file, err)
	}

	t.Run("users", func(t *testing.T) {
		// A platform admin reaches no data by the role, so each is a stranger in the project of the other.
		for stranger, name := range map[*user]string{&beta.user: "alpha", &alpha.user: "beta"} {
			in := stranger.in(name)
			for _, path := range []string{"", "/members", "/catalogs", "/catalogs/lake", "/catalogs/lake/namespaces", "/connections", "/runs", "/runs/1", "/ingestions/shop", "/grants", "/storages"} {
				if got := in.api(t, http.MethodGet, in.path(path), nil); got.status != http.StatusNotFound {
					t.Errorf("%s reads %s of %s: %s", stranger.email, path, name, got)
				}
			}
			if got := in.sql(t, "SELECT 1"); got.status != http.StatusNotFound {
				t.Errorf("%s runs SQL in %s: %+v", stranger.email, name, got)
			}
			if got := in.api(t, http.MethodPost, in.path("/ingestions/shop/runs"), nil); got.status != http.StatusNotFound {
				t.Errorf("%s starts a run in %s: %s", stranger.email, name, got)
			}
		}
	})
	t.Run("service account", func(t *testing.T) {
		own, other := beta.token(t, beta.account(t, "stranger", "write lake")), alpha.token(t, keeper)
		beta.prefix(t, own, "beta/lake")
		prefix := alpha.prefix(t, other, "alpha/lake")
		for _, path := range []string{"config?warehouse=" + url.QueryEscape("alpha/lake"), prefix + "/namespaces", prefix + "/namespaces/secret/tables/salaries"} {
			if got := alpha.catalog(t, other, path); got.status != http.StatusOK {
				t.Errorf("the account of alpha reads %s: %s", path, got)
			}
			if got := beta.catalog(t, own, path); got.status != http.StatusNotFound {
				t.Errorf("an account of beta reads %s: %s", path, got)
			}
		}
	})
	t.Run("SQL", func(t *testing.T) {
		for _, from := range []string{
			"lake.secret.salaries", "alpha.secret.salaries", `"alpha/lake".secret.salaries`, "iceberg_scan('lake.secret.salaries')", "read_parquet('" + file[0][0] + "')",
		} {
			if got := beta.sql(t, "SELECT * FROM "+from); got.status != http.StatusBadRequest {
				t.Errorf("SQL of beta reads %s: %+v", from, got)
			}
		}
		beta.mustGive(t, "SELECT count(*)::INT FROM duckdb_tables() WHERE table_name = 'salaries'", "[[0]]")
	})
}

func testGrantTaken(t *testing.T, p project) {
	reader := p.account(t, "reader")
	grant := p.grant(t, reader, "read lake.raw.orders")
	token := p.token(t, reader)
	table := p.prefix(t, token, p.name+"/lake") + "/namespaces/raw/tables/orders"
	if got := p.catalog(t, token, table); got.status != http.StatusOK {
		t.Fatalf("with the grant: %s", got)
	}
	p.must(t, http.StatusNoContent, http.MethodDelete, p.path("/grants/"+grant), nil, nil)
	if got := p.catalog(t, token, table); got.status != http.StatusNotFound {
		t.Errorf("with the same token, without the grant: %s", got)
	}
}

// The grant goes while the run waits for its source, so that only the catalog is left to refuse what it writes.
func testRunWithoutGrant(t *testing.T, p project) {
	in := []string{"exec", "--interactive", p.container("source-postgres"), "psql", "--username=postgres", "--dbname=shop", "--quiet", "--no-align", "--tuples-only"}
	if output, err := docker(t, "CREATE TABLE late AS SELECT 1 AS id", in...); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	builder := p.account(t, "late", "write lake.late")
	p.create(t, "ingestions", input{
		"name": "late", "tool": "dlt", "connection": "shop", "catalog": "lake", "namespace": "late", "runAs": "late", "parameters": input{"tables": []string{"late"}},
	})

	lock := exec.CommandContext(t.Context(), "docker", in...)
	session, err := lock.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	said, err := lock.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(session, "BEGIN; LOCK TABLE late; SELECT 'locked';\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(said).ReadString('\n'); err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatalf("lock = %q, %v", line, err)
	}
	run := p.start(t, "/ingestions/late")
	if run.until("loading") == nil {
		t.Fatalf("run = %+v, log:\n%s", run.run, run.log.String())
	}
	p.grant(t, builder, "read lake.late")
	// The end of the session releases the table.
	_ = session.Close()
	_ = lock.Wait()

	if got := run.end(); got.State != "failed" || got.Reason != "tool_error" || !strings.Contains(got.Error, "takes write on") {
		t.Errorf("run = %+v, log:\n%s", got, run.log.String())
	}
	if got := p.sql(t, "FROM lake.late.late"); got.status != http.StatusBadRequest {
		t.Errorf("the run left a table: %+v", got)
	}
}

func testRunReaches(t *testing.T, p project) {
	p.create(t, "ingestions", input{
		"name": "probe", "tool": "probe", "connection": "shop", "catalog": "lake", "namespace": "raw", "runAs": "loader", "parameters": input{"after": "wait"},
	})
	run := p.start(t, "/ingestions/probe")
	waiting := run.until("waiting")
	if waiting == nil {
		t.Fatalf("run = %+v, log:\n%s", run.run, run.log.String())
	}
	encoded, _ := waiting["token"].(string)
	token, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	config := "config?warehouse=" + url.QueryEscape(p.name+"/lake")
	if got := p.catalog(t, string(token), config); got.status != http.StatusOK {
		t.Errorf("the token of a run that goes on: %s", got)
	}

	container := mustDocker(t, "ps", "--quiet", "--filter", "label=coralspace.launcher="+p.project, "--filter", "ancestor="+p.toolImage)
	query, postgres, launcher := p.address(t, "query", "data")+":8080", p.address(t, "postgres", "db")+":5432", p.address(t, "launcher", "launch")+":8081"
	serve := p.address(t, "serve", "launch") + ":8081"
	found := connect(t, []string{"exec", container}, "serve:8080", "rustfs:9000", "1.1.1.1:443", "serve:8081", "serve:8082",
		query, postgres, launcher, serve, "query:8080", "postgres:5432", "launcher:8081")
	for target, what := range map[string]string{"serve:8080": "the catalog", "rustfs:9000": "the built-in storage", "1.1.1.1:443": "the internet"} {
		mustReach(t, found, target, what)
	}
	// This shows that an answer from a machine in reach looks different.
	for target, what := range map[string]string{"serve:8081": "the launcher API", "serve:8082": "the list of storage"} {
		if found[target] != "refused" {
			t.Errorf("%s in the network of a run: %q, want it refused", what, found[target])
		}
	}
	for target, what := range map[string]string{
		query: "query", postgres: "PostgreSQL", launcher: "the launcher", serve: "the launcher API", "query:8080": "query", "postgres:5432": "PostgreSQL", "launcher:8081": "the launcher",
	} {
		mustNotReach(t, found, target, what)
	}

	p.must(t, http.StatusOK, http.MethodPost, p.path(fmt.Sprintf("/runs/%d/cancel", run.run.Number)), nil, nil)
	if got := run.end(); got.State != "cancelled" {
		t.Errorf("run = %+v", got)
	}
	if got := p.catalog(t, string(token), config); got.status != http.StatusUnauthorized {
		t.Errorf("the token of a run that has ended: %s", got)
	}
}

func testQueryReaches(t *testing.T, p platform) {
	in := []string{"run", "--rm", "--network", "container:" + p.container("query"), "--entrypoint"}
	tool := func(program string) []string { return append(append([]string{}, in...), program, p.toolImage) }
	postgres, external := p.address(t, "postgres", "db")+":5432", p.address(t, "external-s3", "edge")+":9001"
	found := connect(t, append(in, "env", p.toolImage), "serve-data:8082", "rustfs-data:9000", "egress:3128", postgres, external, "1.1.1.1:443", "postgres:5432")
	for target, what := range map[string]string{"serve-data:8082": "serve", "rustfs-data:9000": "the built-in storage", "egress:3128": "egress"} {
		mustReach(t, found, target, what)
	}
	for target, what := range map[string]string{postgres: "PostgreSQL", "postgres:5432": "PostgreSQL", external: "storage outside, without egress", "1.1.1.1:443": "the internet"} {
		mustNotReach(t, found, target, what)
	}

	const ask = `for host in "$@"; do { printf "CONNECT $host HTTP/1.1\r\nHost: $host\r\n\r\n"; sleep 1; } | timeout 6 nc egress 3128 | head -n 1; done`
	got := strings.Split(mustDocker(t, append(tool("sh"), "-c", ask, "sh", "external-s3:9001", "1.1.1.1:443", "example.com:443", postgres, "postgres:5432")...), "\n")
	for i, want := range []string{"200", "403", "403", "403", "403"} {
		if i >= len(got) || !strings.Contains(got[i], " "+want+" ") {
			t.Errorf("egress answers %q, want %s at %d", got, want, i)
		}
	}
}

func testIsolatedGateway(t *testing.T, p platform) {
	if !p.isolated {
		t.Skip("Kiri has no gateway mode `isolated`: run this on Docker Engine")
	}
	subnet := func(network string) netip.Prefix {
		subnet, err := netip.ParsePrefix(mustDocker(t, "network", "inspect", "--format", "{{(index .IPAM.Config 0).Subnet}}", p.project+"_"+network))
		if err != nil {
			t.Fatal(err)
		}
		return subnet
	}
	var addresses []netip.Addr
	for line := range strings.Lines(mustDocker(t, "run", "--rm", "--network", "host", "--entrypoint", "ip", p.toolImage, "-4", "-oneline", "address")) {
		address, err := netip.ParsePrefix(strings.Fields(line)[3])
		if err != nil {
			t.Fatal(err)
		}
		addresses = append(addresses, address.Addr())
	}
	// Through an address in a network, its containers reach the services of the host.
	hostIn := func(network string) (netip.Addr, bool) {
		i := slices.IndexFunc(addresses, subnet(network).Contains)
		if i < 0 {
			return netip.Addr{}, false
		}
		return addresses[i], true
	}
	edge, ok := hostIn("edge")
	if !ok {
		t.Fatalf("the host, at %v, has no address in edge, which is not internal", addresses)
	}

	host := mustDocker(t, "run", "--detach", "--rm", "--network", "host", "--entrypoint", "nc", p.toolImage, "-lk", "-p", "17000", "-e", "echo", "host")
	defer mustDocker(t, "rm", "--force", host)
	service := edge.String() + ":17000"
	from := func(network string) map[string]string {
		return connect(t, []string{"run", "--rm", "--network", p.project + "_" + network, "--entrypoint", "env", p.toolImage}, service)
	}
	eventually(t, "a service of the host answers in edge", func() bool { return from("edge")[service] == "open" })
	for _, network := range []string{"data", "db", "launch"} {
		if address, ok := hostIn(network); ok {
			t.Errorf("the host has the address %s in %s", address, network)
		}
		mustNotReach(t, from(network), service, "the host in edge, from "+network)
	}
}
