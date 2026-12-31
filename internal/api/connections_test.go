package api_test

import (
	"encoding/base64"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type projectConnection struct {
	Name, Kind           string
	Postgres, Git        map[string]any
	HasSecret            bool
	CreatedAt, ChangedAt time.Time
}

const (
	databaseHost    = "db.example.test"
	databaseAddress = "203.0.113.10"
	gitHostName     = "git.example.test"
	gitAddress      = "203.0.113.20"
)

type connecting struct {
	platform
	outside       *outside
	owner, member *browser
	account       postgresAccount
}

// Ana owns the project sales and Budi is its member. Outside there is a PostgreSQL with TLS.
func startConnecting(t *testing.T) connecting {
	t.Helper()
	account, outside := testPostgres(t), &outside{}
	outside.name(databaseHost, databaseAddress)
	outside.serve(databaseAddress+":5432", withTLS(t, account.server, companyCA.serverOf(t, databaseHost)))
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, outside: outside})
	owner, member := platform.signIn(t, ana), platform.signIn(t, budi)
	platform.signIn(t, citra).create("sales", "ana@example.test")
	owner.addMember("sales", "budi@example.test", "member")
	return connecting{platform, outside, owner, member, account}
}

// The fields of a connection to that PostgreSQL, with these changes.
func (c connecting) postgres(changes input) input {
	fields := input{"host": databaseHost, "database": c.account.database, "user": c.account.user}
	maps.Copy(fields, changes)
	return fields
}

func (b *browser) tryConnection(body input) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/sales/connections", body, nil)
}

func (b *browser) createConnection(body input) projectConnection {
	b.t.Helper()
	var created projectConnection
	if got := b.call("POST", "/api/projects/sales/connections", body, &created); got.status != http.StatusCreated {
		b.t.Fatalf("create connection %s = %d %s", body["name"], got.status, got.body)
	}
	return created
}

func (b *browser) connection(name string) projectConnection {
	b.t.Helper()
	var read projectConnection
	if got := b.call("GET", "/api/projects/sales/connections/"+name, nil, &read); got.status != http.StatusOK {
		b.t.Fatalf("read connection %s = %d %s", name, got.status, got.body)
	}
	return read
}

func (b *browser) connections(project string) []string {
	b.t.Helper()
	var listed []projectConnection
	if got := b.call("GET", "/api/projects/"+project+"/connections", nil, &listed); got.status != http.StatusOK {
		b.t.Fatalf("list connections = %d %s", got.status, got.body)
	}
	names := []string{}
	for _, one := range listed {
		names = append(names, one.Name)
	}
	return names
}

func (b *browser) changeConnection(name string, body input) page {
	b.t.Helper()
	return b.call("PATCH", "/api/projects/sales/connections/"+name, body, nil)
}

func (b *browser) check(name string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/sales/connections/"+name+"/check", nil, nil)
}

func (b *browser) checkUnsaved(body input) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/sales/connections/check", body, nil)
}

func mustPass(t *testing.T, got page) {
	t.Helper()
	if got.status >= 300 {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
}

func TestOwnerCreatesAPostgresConnection(t *testing.T) {
	c := startConnecting(t)
	if got := c.owner.connections("sales"); len(got) != 0 {
		t.Errorf("connections = %q", got)
	}
	created := c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	want := map[string]any{
		"host": databaseHost, "port": 5432.0, "database": c.account.database, "user": c.account.user, "sslmode": "require",
	}
	if created.Name != "shop" || created.Kind != "postgres" || !reflect.DeepEqual(created.Postgres, want) || created.Git != nil || !created.HasSecret {
		t.Errorf("connection = %+v", created)
	}
	if read := c.owner.connection("shop"); !reflect.DeepEqual(read, created) {
		t.Errorf("read = %+v, want %+v", read, created)
	}
	mustPass(t, c.owner.check("shop"))
	// The names of paths beside it are free.
	c.owner.createConnection(input{"name": "check", "postgres": c.postgres(nil), "secret": c.account.password})
	if got := c.owner.connections("sales"); !slices.Equal(got, []string{"check", "shop"}) {
		t.Errorf("connections = %q", got)
	}
}

func TestSSLModeDecidesWhichServerIsTrusted(t *testing.T) {
	c := startConnecting(t)
	c.outside.name("other.example.test", databaseAddress)
	c.outside.name("plain.example.test", "203.0.113.11")
	c.outside.serve("203.0.113.11:5432", c.account.server)
	c.outside.name("public.example.test", "203.0.113.12")
	c.outside.serve("203.0.113.12:5432", withTLS(t, c.account.server, publicCA.serverOf(t, "public.example.test")))
	company, public := companyCA.pem(), publicCA.pem()
	for _, test := range []struct{ host, mode, ca, reason, field string }{
		{"plain.example.test", "disable", "", "", ""},
		{"plain.example.test", "require", "", "takes no TLS", "postgres.sslmode"},
		{"plain.example.test", "verify-full", company, "takes no TLS", "postgres.sslmode"},
		{"other.example.test", "require", "", "", ""},
		{databaseHost, "verify-ca", company, "", ""},
		{databaseHost, "verify-ca", public + company, "", ""},
		{databaseHost, "verify-ca", public, "is not trusted", ""},
		{"other.example.test", "verify-ca", company, "", ""},
		{databaseHost, "verify-full", company, "", ""},
		{databaseHost, "verify-full", public, "is not trusted", ""},
		{databaseHost, "verify-full", "", "is not trusted", ""},
		{"other.example.test", "verify-full", company, "is not trusted", ""},
		{"public.example.test", "verify-full", "", "", ""},
	} {
		got := c.owner.checkUnsaved(input{
			"postgres": c.postgres(input{"host": test.host, "sslmode": test.mode, "ca": test.ca}), "secret": c.account.password,
		})
		if test.reason != "" {
			mustBe(t, got, 422, test.reason, test.field)
		} else if got.status != http.StatusNoContent {
			t.Errorf("%s of %s = %d %s", test.mode, test.host, got.status, got.body)
		}
	}
	for _, mode := range []string{"allow", "prefer", "off"} {
		got := c.owner.checkUnsaved(input{"postgres": c.postgres(input{"sslmode": mode}), "secret": c.account.password})
		if got.status != 422 {
			t.Errorf("sslmode %s = %d %s", mode, got.status, got.body)
		}
	}
}

func TestCAHoldsCertificatesOnly(t *testing.T) {
	c := startConnecting(t)
	try := func(mode, ca string) page {
		return c.owner.tryConnection(input{"name": "shop", "secret": c.account.password,
			"postgres": c.postgres(input{"sslmode": mode, "ca": ca})})
	}
	mustBe(t, try("verify-ca", ""), 422, "needs the CA", "postgres.ca")
	mustBe(t, try("require", companyCA.pem()), 422, "only verify-ca and verify-full", "postgres.ca")
	mustBe(t, try("verify-full", "a certificate"), 422, "no certificate in PEM", "postgres.ca")
	mustBe(t, try("verify-full", companyCA.privateKey(t)), 422, "no certificate in PEM", "postgres.ca")

	mustPass(t, try("verify-full", "the CA:\n"+companyCA.privateKey(t)+companyCA.pem()))
	if got := c.owner.connection("shop").Postgres["ca"]; got != companyCA.pem() {
		t.Errorf("the saved CA = %q", got)
	}
}

func TestAConnectionThatFailsItsCheckIsNotSaved(t *testing.T) {
	c := startConnecting(t)
	startGitHost(t, c.outside, gitHostName, gitAddress)
	const git = "https://" + gitHostName
	for name, test := range map[string]struct {
		body          input
		reason, field string
	}{
		"wrong password":     {input{"postgres": c.postgres(nil), "secret": "wrong"}, "password authentication failed", ""},
		"no password":        {input{"postgres": c.postgres(nil)}, "needs a password", "secret"},
		"unknown database":   {input{"postgres": c.postgres(input{"database": "nothing"}), "secret": c.account.password}, "does not exist", "postgres.database"},
		"unknown host":       {input{"postgres": c.postgres(input{"host": "none.example.test"}), "secret": "x"}, "no host has the name none.example.test", "postgres.host"},
		"closed port":        {input{"postgres": c.postgres(input{"port": 5433}), "secret": "x"}, "connection refused", "postgres.host"},
		"a socket":           {input{"postgres": c.postgres(input{"host": "/var/run"}), "secret": "x"}, "no connection to /var/run", ""},
		"split user":         {input{"postgres": c.postgres(input{"user": "x\x00replication"}), "secret": "x"}, "no control characters", "postgres.user"},
		"unknown repository": {input{"git": input{"url": git + "/shop/none.git"}}, "no such repository", "git.url"},
		"private repository": {input{"git": input{"url": git + "/shop/private.git"}}, "asks for a token", "secret"},
		"wrong token":        {input{"git": input{"url": git + "/shop/private.git"}, "secret": "wrong"}, "refused the username or the token", "secret"},
		"wrong username":     {input{"git": input{"url": git + "/shop/private.git", "username": "ana"}, "secret": gitToken}, "refused the username or the token", "secret"},
		"a page":             {input{"git": input{"url": git + "/page"}}, "no Git repository", "git.url"},
		"a cut answer":       {input{"git": input{"url": git + "/cut"}}, "cut short", "git.url"},
		"sent on to http":    {input{"git": input{"url": git + "/plain"}}, "not https", "git.url"},
		"sent on inside":     {input{"git": input{"url": git + "/inside"}}, "platform's own networks", "git.url"},
		"sent on forever":    {input{"git": input{"url": git + "/circle"}}, "too often", "git.url"},
		"http":               {input{"git": input{"url": "http://" + gitHostName + "/shop/public.git"}}, "starts with https://", "git.url"},
		"ssh":                {input{"git": input{"url": "git@" + gitHostName + ":shop/public.git"}}, "starts with https://", "git.url"},
		"no host":            {input{"git": input{"url": "https:///shop/public.git"}}, "starts with https://", "git.url"},
		"token in the URL":   {input{"git": input{"url": "https://ana:secret@" + gitHostName + "/shop/public.git"}}, "holds no username or token", "git.url"},
		"query":              {input{"git": input{"url": git + "/shop/public.git?token=x"}}, "no ? or #", "git.url"},
		"no kind":            {input{"secret": "x"}, "either postgres or git", ""},
		"two kinds":          {input{"postgres": c.postgres(nil), "git": input{"url": git + "/shop/public.git"}, "secret": "x"}, "either postgres or git", ""},
	} {
		t.Run(name, func(t *testing.T) {
			mustBe(t, c.owner.checkUnsaved(test.body), 422, test.reason, test.field)
			test.body["name"] = "shop"
			mustBe(t, c.owner.tryConnection(test.body), 422, test.reason, test.field)
		})
	}
	for name, fields := range map[string]input{
		"no user": {"user": ""}, "no host": {"host": ""}, "port 0": {"port": 0}, "port 65536": {"port": 65536},
	} {
		if got := c.owner.tryConnection(input{"name": "shop", "postgres": c.postgres(fields), "secret": c.account.password}); got.status != 422 {
			t.Errorf("%s = %d %s", name, got.status, got.body)
		}
	}
	if got := c.owner.connections("sales"); len(got) != 0 {
		t.Errorf("connections = %q", got)
	}
}

func TestCheckGivesUpOnASilentServer(t *testing.T) {
	c := startConnecting(t)
	c.outside.serve("203.0.113.30:5432", silent)
	got := c.owner.checkUnsaved(input{"postgres": c.postgres(input{"host": "203.0.113.30"}), "secret": "x"})
	mustBe(t, got, 422, "203.0.113.30 did not answer within 10s", "postgres.host")
}

func TestServeConnectsToNoPlatformOrMachineAddressForAUser(t *testing.T) {
	c := startConnecting(t)
	for name, address := range map[string]string{
		"postgres": "10.213.1.7", "localhost": "127.0.0.1", "metadata.example.test": "169.254.169.254",
		"six.example.test": "::1", "mapped.example.test": "::ffff:10.213.1.7",
	} {
		c.outside.name(name, address)
	}
	for host, reason := range map[string]string{
		"postgres":              "postgres is at 10.213.1.7, an address of the platform's own networks",
		"mapped.example.test":   "platform's own networks",
		"10.213.3.255":          "10.213.3.255 is an address of the platform's own networks",
		"localhost":             "loopback",
		"127.0.0.1":             "loopback",
		"six.example.test":      "loopback",
		"::1":                   "loopback",
		"0.0.0.0":               "loopback",
		"metadata.example.test": "link-local",
		"169.254.169.254":       "link-local",
		"fe80::1":               "link-local",
	} {
		t.Run(host, func(t *testing.T) {
			mustBe(t, c.owner.tryConnection(input{"name": "inside", "postgres": c.postgres(input{"host": host}), "secret": "x"}),
				422, reason, "postgres.host")
			inURL := host
			if strings.Contains(host, ":") {
				inURL = "[" + host + "]"
			}
			mustBe(t, c.owner.tryConnection(input{"name": "inside", "git": input{"url": "https://" + inURL + "/shop.git"}}),
				422, reason, "git.url")
		})
	}
	if c.outside.dials() != 0 {
		t.Errorf("dialed %q", c.outside.dialed)
	}

	c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	before := c.outside.dials()
	c.outside.name(databaseHost, "10.213.1.7")
	mustBe(t, c.owner.check("shop"), 422, "platform's own networks", "postgres.host")
	if c.outside.dials() != before {
		t.Errorf("dialed %q", c.outside.dialed)
	}
}

func TestGitConnectionListsBranchesAndTags(t *testing.T) {
	c := startConnecting(t)
	startGitHost(t, c.outside, gitHostName, gitAddress)
	const git = "https://" + gitHostName
	created := c.owner.createConnection(input{"name": "models", "git": input{"url": git + "/shop/private.git"}, "secret": gitToken})
	if want := (map[string]any{"url": git + "/shop/private.git", "username": "x-access-token"}); created.Kind != "git" ||
		!reflect.DeepEqual(created.Git, want) || created.Postgres != nil || !created.HasSecret {
		t.Errorf("connection = %+v", created)
	}
	if created := c.owner.createConnection(input{"name": "public", "git": input{"url": git + "/shop/public.git/"}}); created.HasSecret {
		t.Errorf("connection = %+v", created)
	}
	c.owner.createConnection(input{"name": "moved", "git": input{"url": git + "/moved"}})
	c.owner.createConnection(input{"name": "empty", "git": input{"url": git + "/shop/empty.git"}, "secret": gitToken})
	c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})

	type ref struct{ Name, Kind string }
	all := []ref{{"feature/orders", "branch"}, {"main", "branch"}, {"v1.0", "tag"}, {"v2.0", "tag"}}
	for name, want := range map[string][]ref{"models": all, "public": all, "moved": all, "empty": {}} {
		mustPass(t, c.member.check(name))
		var refs []ref
		got := c.member.call("GET", "/api/projects/sales/connections/"+name+"/refs", nil, &refs)
		if got.status != http.StatusOK || !slices.Equal(refs, want) {
			t.Errorf("refs of %s = %d %s", name, got.status, got.body)
		}
	}
	mustBe(t, c.owner.open("/api/projects/sales/connections/shop/refs"), 422, "only a Git connection", "")
}

func TestASavedSecretGoesToNoOtherAddress(t *testing.T) {
	c := startConnecting(t)
	startGitHost(t, c.outside, gitHostName, gitAddress)
	c.outside.name("replica.example.test", databaseAddress)
	c.outside.serve(databaseAddress+":5433", withTLS(t, c.account.server, companyCA.serverOf(t, databaseHost)))
	const git = "https://" + gitHostName + "/shop/"
	c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	c.owner.createConnection(input{"name": "models", "git": input{"url": git + "private.git"}, "secret": gitToken})

	before := c.outside.dials()
	for name, fields := range map[string]input{
		"host": {"host": "replica.example.test"}, "port": {"port": 5433}, "database": {"database": "postgres"}, "user": {"user": "other"},
	} {
		t.Run(name, func(t *testing.T) {
			change := input{"postgres": c.postgres(fields)}
			mustBe(t, c.owner.changeConnection("shop", change), 422, "give it again", "secret")
			change["connection"] = "shop"
			mustBe(t, c.owner.checkUnsaved(change), 422, "give it again", "secret")
		})
	}
	mustBe(t, c.owner.changeConnection("models", input{"git": input{"url": git + "public.git"}}), 422, "give it again", "secret")
	if c.outside.dials() != before {
		t.Errorf("dialed %q", c.outside.dialed[before:])
	}

	// At the same address the saved one is used.
	distrusted := c.postgres(input{"sslmode": "verify-full", "ca": publicCA.pem()})
	mustBe(t, c.owner.changeConnection("shop", input{"postgres": distrusted}), 422, "is not trusted", "")
	verified := c.postgres(input{"sslmode": "verify-full", "ca": companyCA.pem()})
	mustPass(t, c.owner.checkUnsaved(input{"connection": "shop", "postgres": verified}))
	if got := c.owner.connection("shop").Postgres["sslmode"]; got != "require" {
		t.Errorf("a check changed sslmode to %s", got)
	}
	mustPass(t, c.owner.changeConnection("shop", input{"postgres": verified}))
	mustPass(t, c.owner.check("shop"))
	if got := c.owner.connection("shop").Postgres["sslmode"]; got != "verify-full" {
		t.Errorf("sslmode = %s", got)
	}

	moved := c.postgres(input{"host": "replica.example.test"})
	mustBe(t, c.owner.changeConnection("shop", input{"postgres": moved, "secret": "wrong"}), 422, "password authentication failed", "")
	mustPass(t, c.owner.changeConnection("shop", input{"postgres": moved, "secret": c.account.password}))
	if got := c.owner.connection("shop").Postgres["host"]; got != "replica.example.test" {
		t.Errorf("host = %s", got)
	}
	mustBe(t, c.owner.changeConnection("shop", input{"secret": ""}), 422, "needs a password", "secret")
	mustPass(t, c.owner.changeConnection("models", input{"git": input{"url": git + "public.git"}, "secret": ""}))
	if c.owner.connection("models").HasSecret {
		t.Error("the token was not removed")
	}
	mustBe(t, c.owner.changeConnection("models", input{"postgres": moved, "secret": "x"}), 422, "keeps its kind", "")
}

func TestRenamingAConnectionChecksNothing(t *testing.T) {
	c := startConnecting(t)
	created := c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	c.owner.createConnection(input{"name": "crm", "postgres": c.postgres(nil), "secret": c.account.password})
	c.outside.serve(databaseAddress+":5432", "127.0.0.1:1")

	mustBe(t, c.owner.changeConnection("shop", input{"name": "crm"}), 409, "another connection", "name")
	mustBe(t, c.owner.changeConnection("shop", input{"name": "Shop"}), 422, "starts with a letter", "name")
	mustPass(t, c.owner.changeConnection("shop", input{"name": "orders", "postgres": c.postgres(nil)}))
	renamed := c.owner.connection("orders")
	if !reflect.DeepEqual(renamed.Postgres, created.Postgres) || !renamed.HasSecret || !renamed.CreatedAt.Equal(created.CreatedAt) ||
		!renamed.ChangedAt.After(created.ChangedAt) {
		t.Errorf("connection = %+v, want %+v", renamed, created)
	}
	mustBe(t, c.owner.open("/api/projects/sales/connections/shop"), 404, "no such connection", "")
	mustBe(t, c.owner.changeConnection("orders", input{"secret": c.account.password}), 422, "", "")
}

func TestConnectionNameFollowsItsRules(t *testing.T) {
	c := startConnecting(t)
	for name, status := range map[string]int{
		"a": 201, "shop_2": 201, "b" + strings.Repeat("x", 39): 201, "b" + strings.Repeat("x", 40): 422,
		"": 422, "2shop": 422, "Shop": 422, "shop-eu": 422, "shop\n": 422,
	} {
		got := c.owner.tryConnection(input{"name": name, "postgres": c.postgres(nil), "secret": c.account.password})
		if status == 201 && got.status != 201 {
			t.Errorf("name %q = %d %s", name, got.status, got.body)
		}
		if status == 422 {
			mustBe(t, got, 422, "starts with a letter", "name")
		}
	}
	mustBe(t, c.owner.tryConnection(input{"name": "a", "postgres": c.postgres(nil), "secret": c.account.password}), 409, "another connection", "name")
}

func TestSecretOfAConnectionIsNeverReturned(t *testing.T) {
	c := startConnecting(t)
	startGitHost(t, c.outside, gitHostName, gitAddress)
	secret := gitToken
	const path = "/api/projects/sales/connections"
	repository := input{"url": "https://" + gitHostName + "/shop/private.git"}
	for what, got := range map[string]page{
		"create":       c.owner.tryConnection(input{"name": "models", "git": repository, "secret": secret}),
		"read":         c.owner.open(path + "/models"),
		"list":         c.owner.open(path),
		"change":       c.owner.changeConnection("models", input{"name": "models", "secret": secret}),
		"refused":      c.owner.tryConnection(input{"name": "models", "git": repository, "secret": secret}),
		"wrong target": c.owner.checkUnsaved(input{"git": input{"url": "https://" + gitHostName + "/page"}, "secret": secret}),
	} {
		if strings.Contains(got.body, secret) {
			t.Errorf("%s answers the secret: %s", what, got.body)
		}
	}
}

func TestSecretsOpenWithTheirKeyOnly(t *testing.T) {
	c := startConnecting(t)
	c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	other := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	again := start(t, settings{databaseURL: c.databaseURL, secretsKey: other, outside: c.outside})
	before := c.outside.dials()
	mustBe(t, again.signIn(t, ana).check("shop"), 500, "the log of serve says why", "")
	if c.outside.dials() != before {
		t.Error("serve dialed without a secret")
	}
}

func connectionRequests(b *browser) map[string]func() page {
	const path = "/api/projects/sales/connections"
	fields := input{"url": "https://" + gitHostName + "/shop/public.git"}
	return map[string]func() page{
		"list":          func() page { return b.open(path) },
		"read":          func() page { return b.open(path + "/models") },
		"check":         func() page { return b.check("models") },
		"list refs":     func() page { return b.open(path + "/models/refs") },
		"create":        func() page { return b.tryConnection(input{"name": "other", "git": fields}) },
		"check unsaved": func() page { return b.checkUnsaved(input{"git": fields}) },
		"change":        func() page { return b.changeConnection("models", input{"name": "other"}) },
		"delete":        func() page { return b.call("DELETE", path+"/models", nil, nil) },
	}
}

func TestOnlyOwnersManageConnections(t *testing.T) {
	c := startConnecting(t)
	startGitHost(t, c.outside, gitHostName, gitAddress)
	c.owner.createConnection(input{"name": "models", "git": input{"url": "https://" + gitHostName + "/shop/public.git"}})

	allowed := []string{"list", "read", "check", "list refs"}
	for what, ask := range connectionRequests(c.member) {
		before := c.outside.dials()
		if got := ask(); slices.Contains(allowed, what) {
			mustPass(t, got)
		} else {
			mustBe(t, got, 403, "only owners", "")
			if c.outside.dials() != before {
				t.Errorf("to %s, serve dialed for a member", what)
			}
		}
	}
	before := c.outside.dials()
	for who, browser := range map[string]*browser{"a platform admin": c.signIn(t, citra), "another user": c.signIn(t, eko)} {
		for what, ask := range connectionRequests(browser) {
			t.Run("for "+who+" there is no project to "+what, func(t *testing.T) { mustBe(t, ask(), 404, "no such project", "") })
		}
	}
	if c.outside.dials() != before {
		t.Error("serve dialed for a user outside the project")
	}
	if got := c.owner.connections("sales"); !slices.Equal(got, []string{"models"}) {
		t.Errorf("connections = %q", got)
	}
}

func TestConnectionsStayInTheirProject(t *testing.T) {
	c := startConnecting(t)
	c.owner.createConnection(input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password})
	c.signIn(t, citra).create("marketing", "ana@example.test")
	const path = "/api/projects/marketing/connections"
	if got := c.owner.connections("marketing"); len(got) != 0 {
		t.Errorf("connections = %q", got)
	}
	for _, got := range []page{
		c.owner.open(path + "/shop"),
		c.owner.call("POST", path+"/shop/check", nil, nil),
		c.owner.call("PATCH", path+"/shop", input{"name": "other"}, nil),
		c.owner.call("DELETE", path+"/shop", nil, nil),
		c.owner.call("POST", path+"/check", input{"connection": "shop", "postgres": c.postgres(nil)}, nil),
	} {
		mustBe(t, got, 404, "no such connection", "")
	}
	mustPass(t, c.owner.call("POST", path, input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password}, nil))
}

func TestConnectionsGoWhenDeletedOrWithTheirProject(t *testing.T) {
	c := startConnecting(t)
	body := input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password}
	c.owner.createConnection(body)
	mustPass(t, c.owner.call("DELETE", "/api/projects/sales/connections/shop", nil, nil))
	mustBe(t, c.owner.call("DELETE", "/api/projects/sales/connections/shop", nil, nil), 404, "no such connection", "")
	c.owner.createConnection(body)

	admin := c.signIn(t, citra)
	mustPass(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil))
	admin.create("sales", "ana@example.test")
	if got := c.owner.connections("sales"); len(got) != 0 {
		t.Errorf("connections = %q", got)
	}
}
