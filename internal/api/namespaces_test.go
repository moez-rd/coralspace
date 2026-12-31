package api_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// A service account's client of one catalog.
type catalogClient struct {
	t         *testing.T
	platform  platform
	storage   rustFS
	accountID string
	token     string
	prefix    string
}

func (c catalogClient) send(method, path string, body any) answer {
	c.t.Helper()
	var text []byte
	if body != nil {
		var err error
		if text, err = json.Marshal(body); err != nil {
			c.t.Fatal(err)
		}
	}
	return c.platform.sendToCatalog(c.t, c.token, method, c.prefix+"/namespaces"+path, string(text))
}

func (c catalogClient) tryNamespace(levels ...string) answer {
	c.t.Helper()
	return c.send("POST", "", input{"namespace": levels, "properties": input{}})
}

func (c catalogClient) createNamespace(name string) {
	c.t.Helper()
	if got := c.tryNamespace(name); got.status != http.StatusOK {
		c.t.Fatalf("create namespace %s = %d %s", name, got.status, got.body)
	}
}

func (c catalogClient) dropNamespace(name string) {
	c.t.Helper()
	if got := c.send("DELETE", "/"+name, nil); got.status != http.StatusNoContent || got.body != "" {
		c.t.Fatalf("drop namespace %s = %d %s", name, got.status, got.body)
	}
}

func (c catalogClient) mustList(query string, want ...string) {
	c.t.Helper()
	got := c.send("GET", query, nil)
	var listed struct{ Namespaces [][]string }
	if err := json.Unmarshal([]byte(got.body), &listed); err != nil || got.status != http.StatusOK || listed.Namespaces == nil {
		c.t.Fatalf("list the namespaces = %d %s", got.status, got.body)
	}
	names := []string{}
	for _, levels := range listed.Namespaces {
		names = append(names, strings.Join(levels, "."))
	}
	if !slices.Equal(names, want) {
		c.t.Errorf("namespaces = %q, want %q", names, want)
	}
}

func (c catalogClient) properties(name string) map[string]string {
	c.t.Helper()
	got := c.send("GET", "/"+name, nil)
	var loaded struct {
		Namespace  []string
		Properties map[string]string
	}
	if err := json.Unmarshal([]byte(got.body), &loaded); err != nil || got.status != http.StatusOK || !slices.Equal(loaded.Namespace, []string{name}) {
		c.t.Fatalf("load namespace %s = %d %s", name, got.status, got.body)
	}
	return loaded.Properties
}

// Ana owns the project sales and its catalogs archive and lake, and loader may write to lake.
func startWithLoader(t *testing.T) (platform, *browser, catalogClient) {
	t.Helper()
	platform, storage, owner := startWithStorage(t, "sales")
	owner.createCatalog("sales", "archive")
	owner.createCatalog("sales", "lake")
	account := owner.createAccount("sales", "loader")
	owner.giveAccount("sales", account.Account.ID, "write", "lake")
	token := platform.token(t, account)
	return platform, owner, catalogClient{t, platform, storage, account.Account.ID, token, platform.config(t, token, "sales/lake").Overrides["prefix"]}
}

// Another account's client of the same catalog, with grants such as "read lake.raw".
func (c catalogClient) another(owner *browser, name string, grants ...string) catalogClient {
	c.t.Helper()
	account := owner.createAccount("sales", name)
	c.accountID, c.token = account.Account.ID, c.platform.token(c.t, account)
	for _, grant := range grants {
		level, object, _ := strings.Cut(grant, " ")
		owner.giveAccount("sales", c.accountID, level, object)
	}
	return c
}

func (b *browser) namespaces(project, catalog string) []string {
	b.t.Helper()
	var namespaces []struct{ Name string }
	if got := b.call("GET", "/api/projects/"+project+"/catalogs/"+catalog+"/namespaces", nil, &namespaces); got.status != http.StatusOK || namespaces == nil {
		b.t.Fatalf("list the namespaces of %s = %d %s", catalog, got.status, got.body)
	}
	names := []string{}
	for _, one := range namespaces {
		names = append(names, one.Name)
	}
	return names
}

func TestClientCreatesLoadsAndDropsANamespace(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	loader.mustList("")
	created := loader.send("POST", "", input{"namespace": []string{"raw"}, "properties": input{"owner": "Ana"}})
	if want := `{"namespace":["raw"],"properties":{"owner":"Ana"}}`; created.status != http.StatusOK || strings.TrimSpace(created.body) != want {
		t.Errorf("create = %d %s, want %s", created.status, created.body, want)
	}
	loader.createNamespace("marts")
	loader.mustList("", "marts", "raw")
	if got := owner.namespaces("sales", "lake"); !slices.Equal(got, []string{"marts", "raw"}) {
		t.Errorf("the owner lists %q", got)
	}
	if got := owner.namespaces("sales", "archive"); len(got) != 0 {
		t.Errorf("the other catalog holds %q", got)
	}
	if got := loader.properties("raw"); !maps.Equal(got, map[string]string{"owner": "Ana"}) {
		t.Errorf("properties = %v", got)
	}
	if got := loader.send("HEAD", "/raw", nil); got.status != http.StatusNoContent {
		t.Errorf("HEAD = %d", got.status)
	}

	loader.dropNamespace("raw")
	loader.mustList("", "marts")
	if got := loader.send("HEAD", "/raw", nil); got.status != http.StatusNotFound {
		t.Errorf("HEAD of a dropped namespace = %d", got.status)
	}
	for _, method := range []string{"GET", "DELETE"} {
		mustBeIcebergError(t, loader.send(method, "/raw", nil), 404, "NoSuchNamespaceException")
	}
	loader.createNamespace("raw")
	if got := loader.properties("raw"); len(got) != 0 {
		t.Errorf("the new namespace has the properties of the old one: %v", got)
	}
}

func TestNamespaceIsCreatedWithoutProperties(t *testing.T) {
	_, _, loader := startWithLoader(t)
	got := loader.send("POST", "", input{"namespace": []string{"raw"}})
	if want := `{"namespace":["raw"],"properties":{}}`; got.status != http.StatusOK || strings.TrimSpace(got.body) != want {
		t.Errorf("create = %d %s, want %s", got.status, got.body, want)
	}
	if got := strings.TrimSpace(loader.send("GET", "/raw", nil).body); got != `{"namespace":["raw"],"properties":{}}` {
		t.Errorf("load = %s", got)
	}
}

func TestNamespaceNameFollowsItsRules(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	good := []string{"1", "_", "raw_2", strings.Repeat("x", 128)}
	for _, name := range good {
		loader.createNamespace(name)
	}
	for _, name := range []string{"", " ", "Raw", "raw-eu", "raw.shop", "raw/shop", "raw\n", "raw\x00", "raw\x1fshop", "café", strings.Repeat("x", 129)} {
		mustBeIcebergError(t, loader.tryNamespace(name), 400, "BadRequestException")
		if name == "" || name == "raw/shop" {
			// These make another path.
			continue
		}
		for _, method := range []string{"GET", "DELETE"} {
			mustBeIcebergError(t, loader.send(method, "/"+url.PathEscape(name), nil), 404, "NoSuchNamespaceException")
		}
	}
	if got := owner.namespaces("sales", "lake"); len(got) != len(good) {
		t.Errorf("namespaces = %q, want %q", got, good)
	}
}

func TestNamespaceHasOneLevel(t *testing.T) {
	_, _, loader := startWithLoader(t)
	loader.createNamespace("raw")
	for _, levels := range [][]string{{}, {"raw", "shop"}, {"a", "b", "c"}} {
		mustBeIcebergError(t, loader.tryNamespace(levels...), 400, "BadRequestException")
	}
	loader.mustList("?parent=", "raw")
	loader.mustList("?parent=raw")
	for _, parent := range []string{"marts", "raw%1Fshop", "Raw"} {
		mustBeIcebergError(t, loader.send("GET", "?parent="+parent, nil), 404, "NoSuchNamespaceException")
	}
}

func TestRequestThatCannotBeReadIsRefused(t *testing.T) {
	_, _, loader := startWithLoader(t)
	loader.createNamespace("raw")
	for _, body := range []any{
		nil, "raw", input{}, input{"namespace": "marts"}, input{"namespace": []string{"marts"}, "properties": input{"clients": 4}},
		input{"namespace": []string{"marts"}, "properties": input{"note": strings.Repeat("x", 8<<20)}},
	} {
		mustBeIcebergError(t, loader.send("POST", "", body), 400, "BadRequestException")
	}
	for _, body := range []any{nil, "raw", input{"updates": []string{"owner"}}, input{"removals": "owner"}} {
		mustBeIcebergError(t, loader.send("POST", "/raw/properties", body), 400, "BadRequestException")
	}
	loader.mustList("", "raw")
}

func TestCreatingANamespaceTakesWriteOnTheCatalogOrOnItsName(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	for i, test := range []struct {
		grants string
		may    bool
	}{
		{"", false},
		{"read lake", false},
		{"write lake", true},
		{"write lake.raw", true},
		{"read lake.raw", false},
		{"read lake, write lake.raw", true},
		{"write lake.marts", false},
		{"write lake.raw.orders", false},
		{"write archive", false},
	} {
		t.Run(test.grants, func(t *testing.T) {
			loader.t = t
			var grants []string
			if test.grants != "" {
				grants = strings.Split(test.grants, ", ")
			}
			client := loader.another(owner, "client_"+strconv.Itoa(i), grants...)
			if !test.may {
				mustBeIcebergError(t, client.tryNamespace("raw"), 403, "ForbiddenException")
				loader.mustList("")
				return
			}
			client.createNamespace("raw")
			client.dropNamespace("raw")
		})
	}
}

func TestNamespaceThatExistsIsAConflictOnlyForWhoMaySeeIt(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	loader.createNamespace("raw")
	mustBeIcebergError(t, loader.tryNamespace("raw"), 409, "AlreadyExistsException")
	for i, grant := range []string{"read lake", "read lake.raw", "read lake.raw.orders"} {
		client := loader.another(owner, "reader_"+strconv.Itoa(i), grant)
		mustBeIcebergError(t, client.tryNamespace("raw"), 409, "AlreadyExistsException")
	}
	other := loader.another(owner, "other", "write lake.marts")
	hidden, missing := other.tryNamespace("raw"), other.tryNamespace("nothing")
	mustBeIcebergError(t, hidden, 403, "ForbiddenException")
	if hidden.body != missing.body {
		t.Errorf("a hidden namespace can be told from none: %s, %s", hidden.body, missing.body)
	}
}

func TestOneOfManyClientsCreatesANamespace(t *testing.T) {
	_, _, loader := startWithLoader(t)
	// One try can pass by luck.
	for try := range 15 {
		statuses := make([]int, 8)
		var requests sync.WaitGroup
		for i := range statuses {
			requests.Go(func() { statuses[i] = loader.tryNamespace("raw_" + strconv.Itoa(try)).status })
		}
		requests.Wait()
		slices.Sort(statuses)
		if want := []int{200, 409, 409, 409, 409, 409, 409, 409}; !slices.Equal(statuses, want) {
			t.Errorf("statuses = %v", statuses)
		}
	}
}

func TestChangingAndDroppingANamespaceTakeWriteOnIt(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	for i, test := range []struct {
		grant  string
		status int
		kind   string
	}{
		{"write lake", 0, ""},
		{"write lake.raw", 0, ""},
		{"read lake", 403, "ForbiddenException"},
		{"read lake.raw", 403, "ForbiddenException"},
		{"write lake.raw.orders", 403, "ForbiddenException"},
		{"write lake.marts", 404, "NoSuchNamespaceException"},
	} {
		t.Run(test.grant, func(t *testing.T) {
			loader.t = t
			if loader.send("HEAD", "/raw", nil).status == http.StatusNotFound {
				loader.createNamespace("raw")
			}
			client := loader.another(owner, "client_"+strconv.Itoa(i), test.grant)
			change := client.send("POST", "/raw/properties", input{"updates": input{"by": test.grant}})
			if test.status == 0 {
				if change.status != http.StatusOK {
					t.Errorf("change = %d %s", change.status, change.body)
				}
				client.dropNamespace("raw")
				return
			}
			mustBeIcebergError(t, change, test.status, test.kind)
			mustBeIcebergError(t, client.send("DELETE", "/raw", nil), test.status, test.kind)
			if got := loader.properties("raw"); len(got) != 0 {
				t.Errorf("properties = %v", got)
			}
			// What does not exist is not found, also for who may only read.
			mustBeIcebergError(t, client.send("DELETE", "/nothing", nil), 404, "NoSuchNamespaceException")
		})
	}
}

func TestNamespacesShowOnlyToWhoMayReadSomethingInThem(t *testing.T) {
	platform, owner, loader := startWithLoader(t)
	member := platform.signIn(t, budi)
	budi := owner.addMember("sales", "budi@example.test", "member").ID
	for _, name := range []string{"marts", "raw", "web"} {
		loader.createNamespace(name)
	}
	for i, test := range []struct {
		grant string
		sees  []string
	}{
		{"read lake", []string{"marts", "raw", "web"}},
		{"read lake.raw", []string{"raw"}},
		{"write lake.raw", []string{"raw"}},
		{"read lake.raw.orders", []string{"raw"}},
		{"read lake.nothing", nil},
	} {
		t.Run(test.grant, func(t *testing.T) {
			loader.t = t
			client := loader.another(owner, "client_"+strconv.Itoa(i), test.grant)
			client.mustList("", test.sees...)
			missing := client.send("GET", "/missing", nil)
			mustBeIcebergError(t, missing, 404, "NoSuchNamespaceException")
			for _, name := range []string{"marts", "raw", "web"} {
				got, head := client.send("GET", "/"+name, nil), client.send("HEAD", "/"+name, nil)
				if slices.Contains(test.sees, name) {
					if got.status != http.StatusOK || head.status != http.StatusNoContent {
						t.Errorf("%s = %d %s, HEAD = %d", name, got.status, got.body, head.status)
					}
				} else if got.status != 404 || got.body != missing.body || head.status != 404 {
					t.Errorf("hidden namespace %s can be told from none: %d %s, HEAD = %d", name, got.status, got.body, head.status)
				}
			}

			level, object, _ := strings.Cut(test.grant, " ")
			given := owner.give("sales", budi, level, object)
			if got := member.namespaces("sales", "lake"); !slices.Equal(got, append([]string{}, test.sees...)) {
				t.Errorf("the member lists %q, want %q", got, test.sees)
			}
			owner.mustTake("sales", given.ID)
		})
	}

	for catalog, who := range map[string]*browser{"lake": member, "nothing": owner} {
		mustBe(t, who.open("/api/projects/sales/catalogs/"+catalog+"/namespaces"), 404, "no such catalog", "")
	}
	mustBe(t, platform.signIn(t, eko).open("/api/projects/sales/catalogs/lake/namespaces"), 404, "no such project", "")
}

func TestNamespacesOfAHiddenCatalogLookLikeThoseOfNone(t *testing.T) {
	platform, owner, loader := startWithLoader(t)
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	owner.createCatalog("marketing", "lake")
	loader.createNamespace("raw")
	stranger := owner.createAccount("marketing", "stranger")
	owner.giveAccount("marketing", stranger.Account.ID, "write", "lake")
	outside := loader
	outside.token = platform.token(t, stranger)

	for who, client := range map[string]catalogClient{
		"account without a grant":    loader.another(owner, "nobody"),
		"account of another project": outside,
	} {
		t.Run(who, func(t *testing.T) {
			client.t = t
			for _, request := range []struct {
				method, path string
				body         any
				status       int
			}{
				{"GET", "", nil, 404},
				{"GET", "/raw", nil, 404},
				{"HEAD", "/raw", nil, 404},
				{"DELETE", "/raw", nil, 404},
				{"POST", "/raw/properties", input{"updates": input{"owner": "Eko"}}, 404},
				{"POST", "", input{"namespace": []string{"raw"}}, 403},
				{"POST", "", input{"namespace": []string{"marts"}}, 403},
			} {
				got := client.send(request.method, request.path, request.body)
				if got.status != request.status {
					t.Errorf("%s %s = %d %s, want %d", request.method, request.path, got.status, got.body, request.status)
				}
				for _, prefix := range []string{"00000000-0000-0000-0000-000000000000", "lake"} {
					none := client
					none.prefix = prefix
					if missing := none.send(request.method, request.path, request.body); missing.status != got.status || missing.body != got.body {
						t.Errorf("%s %s of a hidden catalog = %s, of none = %s", request.method, request.path, got.body, missing.body)
					}
				}
			}
		})
	}
	loader.mustList("", "raw")
	if got := owner.namespaces("marketing", "lake"); len(got) != 0 {
		t.Errorf("the other project's catalog holds %q", got)
	}
}

func TestPropertiesOfANamespaceAreSetAndRemoved(t *testing.T) {
	_, _, loader := startWithLoader(t)
	loader.createNamespace("marts")
	created := loader.send("POST", "", input{"namespace": []string{"raw"}, "properties": input{"owner": "Ana", "team": "sales", "tier": "1"}})
	if created.status != http.StatusOK {
		t.Fatalf("create = %d %s", created.status, created.body)
	}

	change := func(body any, want string) {
		t.Helper()
		if got := loader.send("POST", "/raw/properties", body); got.status != http.StatusOK || strings.TrimSpace(got.body) != want {
			t.Errorf("change = %d %s, want %s", got.status, got.body, want)
		}
	}
	change(input{"removals": []string{"tier", "nothing"}, "updates": input{"owner": "Budi", "area": "eu"}},
		`{"updated":["area","owner"],"removed":["tier"],"missing":["nothing"]}`)
	change(input{}, `{"updated":[],"removed":[],"missing":[]}`)
	want := map[string]string{"owner": "Budi", "team": "sales", "area": "eu"}
	if got := loader.properties("raw"); !maps.Equal(got, want) {
		t.Errorf("properties = %v, want %v", got, want)
	}

	both := loader.send("POST", "/raw/properties", input{"removals": []string{"owner"}, "updates": input{"owner": "Eko", "team": "web"}})
	mustBeIcebergError(t, both, 422, "UnprocessableEntityException")
	if got := loader.properties("raw"); !maps.Equal(got, want) {
		t.Errorf("after a refused change, properties = %v, want %v", got, want)
	}
	if got := loader.properties("marts"); len(got) != 0 {
		t.Errorf("the other namespace has %v", got)
	}
	mustBeIcebergError(t, loader.send("POST", "/nothing/properties", input{}), 404, "NoSuchNamespaceException")
}

func TestPropertyKeepsAnyText(t *testing.T) {
	_, _, loader := startWithLoader(t)
	loader.createNamespace("raw")
	want := map[string]string{"zero": "a\x00b", "quote": `"\'`, "": "empty key", "café": "☕"}
	if got := loader.send("POST", "/raw/properties", input{"updates": want}); got.status != http.StatusOK {
		t.Fatalf("change = %d %s", got.status, got.body)
	}
	if got := loader.properties("raw"); !reflect.DeepEqual(got, want) {
		t.Errorf("properties = %q, want %q", got, want)
	}
}

func TestChangesOfPropertiesAtOnceAllCount(t *testing.T) {
	_, _, loader := startWithLoader(t)
	loader.createNamespace("raw")
	var requests sync.WaitGroup
	for i := range 12 {
		requests.Go(func() {
			loader.send("POST", "/raw/properties", input{"updates": input{"key_" + strconv.Itoa(i): "set"}})
		})
	}
	requests.Wait()
	if got := loader.properties("raw"); len(got) != 12 {
		t.Errorf("properties = %v, want 12", got)
	}
}

func TestGrantOnANamespaceWaitsUntilItIsMade(t *testing.T) {
	platform, owner, loader := startWithLoader(t)
	member := platform.signIn(t, budi)
	budi := owner.addMember("sales", "budi@example.test", "member").ID
	owner.give("sales", budi, "read", "lake.raw")
	owner.give("sales", budi, "read", "lake.raw.orders")
	reader := loader.another(owner, "reader", "read lake.raw", "read archive.raw")
	waiting := []string{"Budi Santoso read lake.raw waiting", "Budi Santoso read lake.raw.orders waiting", "loader write lake",
		"reader read archive.raw waiting", "reader read lake.raw waiting"}
	owner.mustHaveGrants("sales", waiting...)
	reader.mustList("")
	if got := member.namespaces("sales", "lake"); len(got) != 0 {
		t.Errorf("the member lists %q", got)
	}

	loader.createNamespace("raw")
	owner.mustHaveGrants("sales", "Budi Santoso read lake.raw", "Budi Santoso read lake.raw.orders waiting", "loader write lake",
		"reader read archive.raw waiting", "reader read lake.raw")
	reader.mustList("", "raw")
	reader.properties("raw")
	if got := member.namespaces("sales", "lake"); !slices.Equal(got, []string{"raw"}) {
		t.Errorf("the member lists %q", got)
	}

	// The grants outlive the namespace that a client drops.
	loader.dropNamespace("raw")
	owner.mustHaveGrants("sales", waiting...)
	loader.createNamespace("raw")
	reader.mustList("", "raw")
}

func TestGrantCountsAtTheClientsNextRequest(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	loader.createNamespace("raw")
	reader := loader.another(owner, "reader", "read lake")
	reader.mustList("", "raw")
	for _, one := range owner.grants("sales") {
		if one.Principal.ID == reader.accountID {
			owner.mustTake("sales", one.ID)
		}
	}
	mustBeIcebergError(t, reader.send("GET", "", nil), 404, "NoSuchWarehouseException")
}

func TestCatalogThatHoldsANamespaceIsNotDeleted(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	loader.createNamespace("raw")
	mustBe(t, owner.deleteCatalog("sales", "lake"), 409, "holds a namespace", "")
	loader.mustList("", "raw")
	owner.mustHaveGrants("sales", "loader write lake")

	loader.dropNamespace("raw")
	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Errorf("delete = %d %s", got.status, got.body)
	}
	mustBeIcebergError(t, loader.tryNamespace("raw"), 403, "ForbiddenException")
}

func TestCatalogDeletedWhileItGetsANamespaceKeepsNone(t *testing.T) {
	_, owner, loader := startWithLoader(t)
	// One try can pass by luck.
	for range 8 {
		var created, deleted int
		var requests sync.WaitGroup
		requests.Go(func() { created = loader.tryNamespace("raw").status })
		requests.Go(func() { deleted = owner.deleteCatalog("sales", "lake").status })
		requests.Wait()
		switch {
		case created == http.StatusOK && deleted == http.StatusConflict:
			loader.mustList("", "raw")
			loader.dropNamespace("raw")
		case created == http.StatusForbidden && deleted == http.StatusNoContent:
			owner.createCatalog("sales", "lake")
			owner.giveAccount("sales", loader.accountID, "write", "lake")
			loader.prefix = loader.platform.config(t, loader.token, "sales/lake").Overrides["prefix"]
			loader.mustList("")
		default:
			t.Fatalf("create = %d, delete = %d", created, deleted)
		}
	}
}
