package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	storageHost     = "s3.example.test"
	storageAddress  = "203.0.113.40"
	storageEndpoint = "http://" + storageHost + ":9000"
)

type projectStorage struct {
	Kind, Name, Endpoint, PublishedEndpoint, Region, AccessKeyID, RoleARN string
	PathStyle                                                             bool
	Catalogs                                                              []string
	CreatedAt                                                             time.Time
	KeyReplacedAt                                                         *time.Time
}

// Ana owns the projects. Outside there is a storage where the key maker may make buckets, and the key user may only use
// those whose names start with its own. It is the RustFS of the tests again, by another address.
type storing struct {
	platform
	t           *testing.T
	outside     *outside
	storage     rustFS
	proxy       *proxy
	owner       *browser
	maker, user string
}

func startStoring(t *testing.T, projects ...string) storing {
	t.Helper()
	rust, outside := startRustFS(t), &outside{}
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, outside: outside, storage: rust.forServe(t)})
	owner := platform.signIn(t, ana)
	admin := platform.signIn(t, citra)
	for _, project := range projects {
		admin.create(project, "ana@example.test")
	}

	proxy := &proxy{}
	pass := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(rust.Endpoint)
		// It is signed.
		r.Out.Host = r.In.Host
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxy.refuses != nil && proxy.refuses(r) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<Error><Code>AccessDenied</Code><Message>refused by the test.</Message></Error>"))
			return
		}
		pass.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	outside.name(storageHost, storageAddress)
	outside.serve(storageAddress+":9000", server.Listener.Addr().String())

	suffix := strings.ToLower(rand.Text()[:8])
	s := storing{platform, t, outside, rust, proxy, owner, "maker-" + suffix, "user-" + suffix}
	s.addUser(s.maker, `"s3:*"`, "*")
	s.addUser(s.user, `"s3:GetObject","s3:PutObject","s3:DeleteObject","s3:ListBucket"`, s.user+"*")
	return s
}

func (s storing) addUser(name, actions, buckets string) {
	s.t.Helper()
	for call, body := range map[string]string{
		"add-user?accessKey=" + name: `{"secretKey":"` + testSecret + `","status":"enabled"}`,
		"add-canned-policy?name=" + name: `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":[` + actions +
			`],"Resource":["arn:aws:s3:::` + buckets + `","arn:aws:s3:::` + buckets + `/*"]}]}`,
	} {
		if got := s.storage.callAdmin(s.t, s.storage.AdminAccessKey, s.storage.AdminSecretKey, "PUT", call, []byte(body)); got.status != 200 {
			s.t.Fatalf("%s = %d %s", call, got.status, got.body)
		}
	}
	call := "set-user-or-group-policy?policyName=" + name + "&userOrGroup=" + name + "&isGroup=false"
	if got := s.storage.callAdmin(s.t, s.storage.AdminAccessKey, s.storage.AdminSecretKey, "PUT", call, nil); got.status != 200 {
		s.t.Fatalf("%s = %d %s", call, got.status, got.body)
	}
}

func (s storing) bucket(name string) string {
	s.t.Helper()
	bucket := s.user + name
	if _, err := s.storage.admin().CreateBucket(s.t.Context(), &s3.CreateBucketInput{Bucket: &bucket}); err != nil {
		s.t.Fatal(err)
	}
	return bucket
}

func storageOf(accessKey string) input {
	return input{"name": "ours", "endpoint": storageEndpoint, "pathStyle": true, "accessKeyId": accessKey, "secretAccessKey": testSecret}
}

func (i input) but(key string, value any) input {
	changed := input{key: value}
	for name, one := range i {
		if name != key {
			changed[name] = one
		}
	}
	return changed
}

func (b *browser) tryStorage(project string, body input) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/storages", body, nil)
}

func (b *browser) register(project string, body input) {
	b.t.Helper()
	if got := b.tryStorage(project, body); got.status != http.StatusCreated {
		b.t.Fatalf("register storage = %d %s", got.status, got.body)
	}
}

func (b *browser) storages(project string) []projectStorage {
	b.t.Helper()
	var listed []projectStorage
	if got := b.call("GET", "/api/projects/"+project+"/storages", nil, &listed); got.status != http.StatusOK {
		b.t.Fatalf("list the storage of %s = %d %s", project, got.status, got.body)
	}
	return listed
}

func (b *browser) mustHaveOnlyTheBuiltIn(project string) {
	b.t.Helper()
	if got := b.storages(project); len(got) != 1 || got[0].Kind != "built_in" {
		b.t.Errorf("storage of %s = %+v", project, got)
	}
}

func (b *browser) replaceKey(name, accessKey, secret string) page {
	b.t.Helper()
	return b.call("PUT", "/api/projects/sales/storages/"+name+"/key", input{"accessKeyId": accessKey, "secretAccessKey": secret}, nil)
}

func (b *browser) deleteStorage(name string) page {
	b.t.Helper()
	return b.call("DELETE", "/api/projects/sales/storages/"+name, nil, nil)
}

func (b *browser) tryCatalogOn(project, name, storage, bucket string) page {
	b.t.Helper()
	body := input{"name": name, "storage": storage}
	if bucket != "" {
		body["bucket"] = bucket
	}
	return b.call("POST", "/api/projects/"+project+"/catalogs", body, nil)
}

func TestOwnerRegistersAStorage(t *testing.T) {
	s := startStoring(t, "sales")
	s.owner.mustHaveOnlyTheBuiltIn("sales")
	before := time.Now().Add(-time.Minute)
	s.owner.register("sales", storageOf(s.user).but("endpoint", "HTTP://S3.example.test:9000/"))

	listed := s.owner.storages("sales")
	if len(listed) != 2 {
		t.Fatalf("storage = %+v", listed)
	}
	if builtIn := listed[0]; builtIn.Kind != "built_in" || builtIn.Name != "" || builtIn.AccessKeyID != "" || !builtIn.PathStyle ||
		builtIn.PublishedEndpoint != s.storage.PublishedEndpoint.String() {
		t.Errorf("the built-in storage = %+v", builtIn)
	}
	ours := listed[1]
	if ours.Kind != "s3" || ours.Name != "ours" || ours.Endpoint != storageEndpoint || ours.PublishedEndpoint != "" || ours.Region != "us-east-1" ||
		!ours.PathStyle || ours.AccessKeyID != s.user || ours.RoleARN != "" || len(ours.Catalogs) != 0 || ours.CreatedAt.Before(before) || ours.KeyReplacedAt != nil {
		t.Errorf("the registered storage = %+v", ours)
	}
	mustBe(t, s.owner.tryStorage("sales", storageOf(s.user)), 409, "another storage of the project has this name", "name")
}

func TestStorageNameFollowsItsRules(t *testing.T) {
	s := startStoring(t, "sales")
	for _, name := range []string{"", "2s3", "S3", "s3-eu", "s" + strings.Repeat("x", 40)} {
		mustBe(t, s.owner.tryStorage("sales", storageOf(s.user).but("name", name)), 422, "starts with a letter", "name")
	}
	s.owner.register("sales", storageOf(s.user).but("name", "s"+strings.Repeat("x", 39)))
}

func TestStorageThatGivesNoKeyIsNotRegistered(t *testing.T) {
	s := startStoring(t, "sales")
	web := func(address string, handler http.HandlerFunc) {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		s.outside.serve(address+":80", server.Listener.Addr().String())
	}
	web("203.0.113.41", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html><p>Welcome</html>")) })
	web("203.0.113.42", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<AssumeRoleResponse><AssumeRoleResult></AssumeRoleResult></AssumeRoleResponse>"))
	})
	web("203.0.113.43", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
		_, _ = w.Write([]byte("<html>no</html>"))
	})
	web("203.0.113.45", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, "<ErrorResponse><Error><Code>Long</Code><Message>%s</Message></Error></ErrorResponse>", strings.Repeat("é", 5000))
	})
	s.outside.serve("203.0.113.44:80", silent)

	working := storageOf(s.user)
	for name, test := range map[string]struct {
		body          input
		reason, field string
	}{
		"another secret":       {working.but("secretAccessKey", "wrong-secret"), "AssumeRole failed: ", ""},
		"an unknown key":       {working.but("accessKeyId", "nobody"), "AssumeRole failed: ", ""},
		"a web page":           {working.but("endpoint", "http://203.0.113.41"), "AssumeRole failed: ", ""},
		"no key in the answer": {working.but("endpoint", "http://203.0.113.42"), "answered without a key", ""},
		"no STS":               {working.but("endpoint", "http://203.0.113.43"), "AssumeRole failed: ", ""},
		"an endless reason":    {working.but("endpoint", "http://203.0.113.45"), "éé…", ""},
		"no answer":            {working.but("endpoint", "http://203.0.113.44"), "203.0.113.44 did not answer in time", "endpoint"},
		"no server":            {working.but("endpoint", "http://203.0.113.49"), "connection refused", "endpoint"},
		"no such host":         {working.but("endpoint", "https://nowhere.example.test"), "no host has the name nowhere.example.test", "endpoint"},
		"no URL":               {working.but("endpoint", "s3.example.test"), "an endpoint is a URL", "endpoint"},
		"another scheme":       {working.but("endpoint", "ftp://s3.example.test"), "an endpoint is a URL", "endpoint"},
		"a path":               {working.but("endpoint", storageEndpoint+"/bucket"), "no more than a scheme", "endpoint"},
		"an account":           {working.but("endpoint", "http://ana:pw@s3.example.test"), "no more than a scheme", "endpoint"},
		"a query":              {working.but("endpoint", storageEndpoint+"?x=1"), "no more than a scheme", "endpoint"},
		"a bad region":         {working.but("region", "eu/west"), "a region has letters", "region"},
		"a bad role":           {working.but("roleArn", "coralspace"), "a role ARN looks like", "roleArn"},
		"a role in China":      {working.but("roleArn", "arn:aws-cn:iam::123456789012:role/lake"), "a role ARN looks like", "roleArn"},
		"AWS without a region": {working.but("endpoint", "https://s3.eu-west-1.amazonaws.com"), "AWS needs the region", "region"},
		"AWS without a role":   {working.but("endpoint", "https://s3.eu-west-1.amazonaws.com").but("region", "eu-west-1"), "AWS needs a role", "roleArn"},
	} {
		t.Run(name, func(t *testing.T) {
			got := s.owner.tryStorage("sales", test.body)
			mustBe(t, got, 422, test.reason, test.field)
			if strings.Contains(got.body, testSecret) || len(got.body) > 3000 {
				t.Errorf("answer = %s", got.body)
			}
		})
	}
	s.owner.mustHaveOnlyTheBuiltIn("sales")
}

func TestStorageInThePlatformOrTheMachineIsRefused(t *testing.T) {
	s := startStoring(t, "sales")
	for name, address := range map[string]string{
		"rustfs": "10.213.1.5", "localhost": "127.0.0.1", "metadata.example.test": "169.254.169.254", "mapped.example.test": "::ffff:10.213.1.5",
	} {
		s.outside.name(name, address)
	}
	for host, reason := range map[string]string{
		"rustfs":                "rustfs is at 10.213.1.5, an address of the platform's own networks",
		"mapped.example.test":   "platform's own networks",
		"10.213.3.255":          "platform's own networks",
		"localhost":             "loopback",
		"127.0.0.1":             "loopback",
		"[::1]":                 "loopback",
		"metadata.example.test": "link-local",
		"169.254.169.254":       "link-local",
	} {
		for _, scheme := range []string{"http://", "https://"} {
			mustBe(t, s.owner.tryStorage("sales", storageOf(s.user).but("endpoint", scheme+host+":9000")), 422, reason, "endpoint")
		}
	}
	if s.outside.dials() != 0 {
		t.Errorf("dialed %q", s.outside.dialed)
	}

	s.owner.register("sales", storageOf(s.maker))
	// Of a new storage object, without a connection from before.
	again := start(t, settings{databaseURL: s.databaseURL, outside: s.outside, storage: s.storage.forServe(t)})
	before := s.outside.dials()
	s.outside.name(storageHost, "10.213.1.5")
	owner := again.signIn(t, ana)
	mustBe(t, owner.tryCatalogOn("sales", "lake", "ours", ""), 422, "storage ours: make a bucket: refused: s3.example.test is at 10.213.1.5", "")
	mustBe(t, owner.replaceKey("ours", s.maker, testSecret), 422, "platform's own networks", "")
	if s.outside.dials() != before {
		t.Errorf("dialed %q", s.outside.dialed)
	}
}

func TestSecretKeyOfAStorageIsSealedAndNeverReturned(t *testing.T) {
	s := startStoring(t, "sales")
	for what, got := range map[string]page{
		"register": s.owner.tryStorage("sales", storageOf(s.maker)),
		"again":    s.owner.tryStorage("sales", storageOf(s.maker)),
		"list":     s.owner.open("/api/projects/sales/storages"),
		"replace":  s.owner.replaceKey("ours", s.maker, testSecret),
	} {
		if strings.Contains(got.body, testSecret) {
			t.Errorf("%s answers the secret: %s", what, got.body)
		}
	}
	other := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	again := start(t, settings{databaseURL: s.databaseURL, secretsKey: other, outside: s.outside})
	before := s.outside.dials()
	mustBe(t, again.signIn(t, ana).tryCatalogOn("sales", "lake", "ours", ""), 500, "the catalog was not made", "")
	if s.outside.dials() != before {
		t.Error("serve dialed without a secret")
	}
}

func TestOwnerReplacesTheKeyOfAStorage(t *testing.T) {
	s := startStoring(t, "sales")
	s.owner.register("sales", storageOf(s.user))
	mustBe(t, s.owner.tryCatalogOn("sales", "lake", "ours", ""), 422, "make a bucket", "bucket")

	mustBe(t, s.owner.replaceKey("ours", s.maker, "wrong-secret"), 422, "AssumeRole failed: ", "")
	if ours := s.owner.storages("sales")[1]; ours.AccessKeyID != s.user || ours.KeyReplacedAt != nil {
		t.Errorf("after a refused key, the storage = %+v", ours)
	}
	mustPass(t, s.owner.replaceKey("ours", s.maker, testSecret))
	if ours := s.owner.storages("sales")[1]; ours.AccessKeyID != s.maker || ours.KeyReplacedAt == nil || ours.Endpoint != storageEndpoint {
		t.Errorf("after the new key, the storage = %+v", ours)
	}
	mustPass(t, s.owner.tryCatalogOn("sales", "lake", "ours", ""))
}

func TestOnlyOwnersSeeStorage(t *testing.T) {
	s := startStoring(t, "sales", "marketing")
	s.owner.register("sales", storageOf(s.maker))
	member := s.signIn(t, budi)
	s.owner.addMember("sales", "budi@example.test", "member")
	requests := func(b *browser) map[string]func() page {
		return map[string]func() page{
			"list":     func() page { return b.open("/api/projects/sales/storages") },
			"register": func() page { return b.tryStorage("sales", storageOf(s.maker).but("name", "other")) },
			"replace":  func() page { return b.replaceKey("ours", s.maker, testSecret) },
			"delete":   func() page { return b.deleteStorage("ours") },
			"use":      func() page { return b.tryCatalogOn("sales", "lake", "ours", "") },
		}
	}
	// Dials would not tell: a connection is used again.
	asked := 0
	s.proxy.refuses = func(*http.Request) bool { asked++; return false }
	for what, ask := range requests(member) {
		t.Run("a member may not "+what, func(t *testing.T) { mustBe(t, ask(), 403, "only owners", "") })
	}
	for who, browser := range map[string]*browser{"a platform admin": s.signIn(t, citra), "another user": s.signIn(t, eko)} {
		for what, ask := range requests(browser) {
			t.Run("for "+who+" there is no project to "+what, func(t *testing.T) { mustBe(t, ask(), 404, "no such project", "") })
		}
	}

	const other = "/api/projects/marketing/storages"
	s.owner.mustHaveOnlyTheBuiltIn("marketing")
	mustBe(t, s.owner.tryCatalogOn("marketing", "lake", "ours", ""), 404, "no such storage", "storage")
	mustBe(t, s.owner.call("PUT", other+"/ours/key", input{"accessKeyId": s.maker, "secretAccessKey": testSecret}, nil), 404, "no such storage", "")
	mustBe(t, s.owner.call("DELETE", other+"/ours", nil, nil), 404, "no such storage", "")
	if asked != 0 {
		t.Errorf("serve asked the storage %d times for who may not", asked)
	}
	s.owner.register("marketing", storageOf(s.maker))
}

// A client of the catalog lake that may write, as an engine outside would be.
func (s storing) loader(bucket string) (catalogClient, string) {
	s.t.Helper()
	account := s.owner.createAccount("sales", "loader")
	s.owner.giveAccount("sales", account.Account.ID, "write", "lake")
	token := s.token(s.t, account)
	prefix := s.config(s.t, token, "sales/lake").Overrides["prefix"]
	if bucket == "" {
		bucket = "cs-" + prefix
	}
	return catalogClient{s.t, s.platform, s.storage, account.Account.ID, token, prefix}, bucket
}

func (s storing) as(table loadedTable) *s3.Client {
	return s3.New(s3.Options{
		BaseEndpoint: aws.String(table.Config["s3.endpoint"]), Region: table.Config["s3.region"], UsePathStyle: table.Config["s3.path-style-access"] == "true",
		Credentials: credentials.NewStaticCredentialsProvider(table.Config["s3.access-key-id"], table.Config["s3.secret-access-key"], table.Config["s3.session-token"]),
		HTTPClient: &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address == storageHost+":9000" {
				address = storageAddress + ":9000"
			}
			return s.outside.dial(ctx, network, address)
		}}},
	})
}

func TestTablesOfACatalogLiveInItsRegisteredStorage(t *testing.T) {
	for name, named := range map[string]bool{"in a bucket of its own": false, "in a named bucket": true} {
		t.Run(name, func(t *testing.T) {
			s := startStoring(t, "sales")
			users, key, bucket := s.storage.users(t), s.maker, ""
			if named {
				key, bucket = s.user, s.bucket("-lake")
			}
			s.owner.register("sales", storageOf(key))
			mustPass(t, s.owner.tryCatalogOn("sales", "lake", "ours", bucket))
			if got := s.owner.storages("sales"); !slices.Equal(got[1].Catalogs, []string{"lake"}) || len(got[0].Catalogs) != 0 {
				t.Errorf("storage = %+v", got)
			}
			if made := added(users, s.storage.users(t)); len(made) != 0 {
				t.Errorf("the built-in storage got the users %q", made)
			}

			loader, bucket := s.loader(bucket)
			if files := s.storage.files(t, bucket); len(files) != 0 {
				t.Errorf("a new catalog's bucket holds %q", files)
			}
			loader.createNamespace("raw")
			orders, customers := loader.createTable("raw", "orders"), loader.createTable("raw", "customers")
			for key, want := range map[string]string{"s3.endpoint": storageEndpoint, "s3.region": "us-east-1", "s3.path-style-access": "true"} {
				if orders.Config[key] != want {
					t.Errorf("%s = %q, want %q", key, orders.Config[key], want)
				}
			}
			folder := func(table loadedTable) string {
				path, ok := strings.CutPrefix(table.Metadata.Location, "s3://"+bucket+"/")
				if !ok {
					t.Fatalf("location = %s, want one in %s", table.Metadata.Location, bucket)
				}
				return path
			}
			mine, theirs := folder(orders)+"/data/1.parquet", folder(customers)+"/data/1.parquet"
			if err := put(t.Context(), s.as(orders), bucket, mine); err != nil {
				t.Errorf("the key writes its table: %v", err)
			}
			if err := read(t.Context(), s.as(orders), bucket, mine); err != nil {
				t.Errorf("the key reads its table: %v", err)
			}
			if err := put(t.Context(), s.as(orders), bucket, theirs); !isDenied(err) {
				t.Errorf("the key writes another table: %v", err)
			}

			loader.dropTable("raw.orders")
			loader.dropTable("raw.customers")
			if files := s.storage.files(t, bucket); len(files) != 0 {
				t.Errorf("dropped tables left %q", files)
			}
			loader.dropNamespace("raw")
			if err := put(t.Context(), s.storage.admin(), bucket, "left"); err != nil {
				t.Fatal(err)
			}
			mustBe(t, s.owner.deleteStorage("ours"), 409, "a catalog keeps its files in the storage", "")
			mustBe(t, s.signIn(t, citra).call("DELETE", "/api/platform/projects/sales", nil, nil), 409, "holds a catalog", "")
			mustPass(t, s.owner.deleteCatalog("sales", "lake"))
			if files := s.storage.files(t, bucket); !slices.Equal(files, []string{"left"}) {
				t.Errorf("the deleted catalog's bucket holds %q", files)
			}
			mustPass(t, s.owner.deleteStorage("ours"))
			mustBe(t, s.owner.deleteStorage("ours"), 404, "no such storage", "")
			if files := s.storage.files(t, bucket); !slices.Equal(files, []string{"left"}) {
				t.Errorf("after the storage was deleted, the bucket holds %q", files)
			}
		})
	}
}

func TestNamedBucketMustExistAndBeEmpty(t *testing.T) {
	s := startStoring(t, "sales")
	s.owner.register("sales", storageOf(s.user))
	mustBe(t, s.owner.tryCatalogOn("sales", "lake", "ours", ""), 422, "storage ours: make a bucket: AccessDenied", "bucket")

	full, empty := s.bucket("-full"), s.bucket("-empty")
	if err := put(t.Context(), s.storage.admin(), full, "orders.parquet"); err != nil {
		t.Fatal(err)
	}
	for bucket, reason := range map[string]string{
		s.user + "-none": "NoSuchBucket",
		full:             "bucket " + full + " holds files",
		"somebody-elses": "storage ours: list bucket somebody-elses: ",
		"*":              "3 to 63 lowercase letters",
		"Lake":           "3 to 63 lowercase letters",
		"lake/raw":       "3 to 63 lowercase letters",
		"la":             "3 to 63 lowercase letters",
	} {
		mustBe(t, s.owner.tryCatalogOn("sales", "lake", "ours", bucket), 422, reason, "bucket")
	}
	mustBe(t, s.owner.call("POST", "/api/projects/sales/catalogs", input{"name": "lake", "bucket": empty}, nil), 422, "only a registered storage", "bucket")
	if got := s.owner.catalogs("sales"); len(got) != 0 {
		t.Errorf("catalogs = %q", got)
	}
	if files := s.storage.files(t, full); !slices.Equal(files, []string{"orders.parquet"}) {
		t.Errorf("the refused bucket holds %q", files)
	}

	mustPass(t, s.owner.tryCatalogOn("sales", "lake", "ours", empty))
	mustBe(t, s.owner.tryCatalogOn("sales", "archive", "ours", empty), 409, "another catalog keeps its files in this bucket", "bucket")
}

func TestCatalogThatCannotStoreFilesInARegisteredStorageIsNotMade(t *testing.T) {
	s := startStoring(t, "sales")
	s.owner.register("sales", storageOf(s.maker))
	named := s.bucket("-lake")
	isFile := func(method string) func(*http.Request) bool {
		return func(r *http.Request) bool {
			return r.Method == method && strings.HasSuffix(r.URL.Path, "/coralspace-test/file")
		}
	}
	for step, refuses := range map[string]func(*http.Request) bool{
		"AssumeRole":              func(r *http.Request) bool { return r.Method == "POST" && r.URL.Path == "/" },
		"write a test file into ": isFile("PUT"),
		"read the test file in ":  isFile("GET"),
		"delete the test file in": isFile("DELETE"),
	} {
		for _, bucket := range []string{"", named} {
			buckets := s.storage.buckets(t)
			var once sync.Once
			s.proxy.refuses = func(r *http.Request) (refused bool) {
				if refuses(r) {
					once.Do(func() { refused = true })
				}
				return refused
			}
			got := s.owner.tryCatalogOn("sales", "lake", "ours", bucket)
			s.proxy.refuses = nil
			mustBe(t, got, 422, "storage ours: "+step, "")
			mustBe(t, got, 422, "AccessDenied: refused by the test", "")
			if made := added(buckets, s.storage.buckets(t)); len(made) != 0 {
				t.Errorf("%s: buckets left: %q", step, made)
			}
			if files := s.storage.files(t, named); len(files) != 0 {
				t.Errorf("%s: files left: %q", step, files)
			}
		}
	}
	if got := s.owner.catalogs("sales"); len(got) != 0 {
		t.Errorf("catalogs = %q", got)
	}

	s.proxy.refuses = func(r *http.Request) bool { return isFile("PUT")(r) || isBucketCall("DELETE")(r) }
	mustBe(t, s.owner.tryCatalogOn("sales", "lake", "ours", ""), 422, "is left there: AccessDenied", "")
}

func TestStorageGoesWithItsProject(t *testing.T) {
	s := startStoring(t, "sales")
	s.owner.register("sales", storageOf(s.maker))
	admin := s.signIn(t, citra)
	mustPass(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil))
	admin.create("sales", "ana@example.test")
	s.owner.mustHaveOnlyTheBuiltIn("sales")
}

// AWS, with one user, who may do nothing but assume one role.
type fakeAWS struct {
	mu        sync.Mutex
	files     map[string]string
	regions   map[string]string
	roles     []url.Values
	strangers []string
}

const awsRole = "arn:aws:iam::123456789012:role/lake"

func (f *fakeAWS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	signed := func(key, service string) bool {
		scope := strings.SplitN(r.Header.Get("Authorization"), "Credential=", 2)[1]
		parts := strings.Split(strings.SplitN(scope, ",", 2)[0], "/")
		return strings.HasPrefix(parts[0], key) && parts[2] == "eu-west-1" && parts[3] == service
	}
	if r.Host == "sts.eu-west-1.amazonaws.com" {
		form, _ := url.ParseQuery(string(body))
		if !signed("AKIA", "sts") || form.Get("Action") != "AssumeRole" || form.Get("RoleArn") != awsRole {
			f.strangers = append(f.strangers, "STS "+string(body))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.roles = append(f.roles, form)
		_, _ = fmt.Fprintf(w, `<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>ASIA%d</AccessKeyId><SecretAccessKey>s</SecretAccessKey>`+
			`<SessionToken>t</SessionToken><Expiration>%s</Expiration></Credentials></AssumeRoleResult></AssumeRoleResponse>`,
			len(f.roles), time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		return
	}
	bucket, ok := strings.CutSuffix(r.Host, ".s3.eu-west-1.amazonaws.com")
	if !ok || !signed("ASIA", "s3") {
		f.strangers = append(f.strangers, r.Method+" "+r.Host+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusForbidden)
		return
	}
	file := bucket + r.URL.Path
	switch {
	case r.Method == "PUT" && r.URL.Path == "/":
		f.regions[bucket] = string(body)
	case r.Method == "PUT":
		f.files[file] = unchunk(r, body)
	case r.Method == "GET" && f.files[file] != "":
		_, _ = w.Write([]byte(f.files[file]))
	case r.Method == "DELETE":
		delete(f.files, file)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// Over TLS, the client sends a file in chunks with its checksum after them.
func unchunk(r *http.Request, body []byte) string {
	if !strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") {
		return string(body)
	}
	var file bytes.Buffer
	for {
		size, rest, _ := bytes.Cut(body, []byte("\r\n"))
		n, err := strconv.ParseInt(string(size), 16, 64)
		if err != nil || n == 0 {
			return file.String()
		}
		file.Write(rest[:n])
		body = rest[n+2:]
	}
}

func TestStorageInAWSIsReachedByItsRoleOnly(t *testing.T) {
	outside, fake := &outside{}, &fakeAWS{files: map[string]string{}, regions: map[string]string{}}
	server := httptest.NewUnstartedServer(fake)
	hosts := []string{"sts.eu-west-1.amazonaws.com", "*.s3.eu-west-1.amazonaws.com"}
	server.TLS = publicCA.serverOf(t, hosts...)
	server.StartTLS()
	t.Cleanup(server.Close)
	for _, host := range hosts {
		outside.name(host, "203.0.113.50")
	}
	outside.serve("203.0.113.50:443", server.Listener.Addr().String())
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, outside: outside})
	owner := platform.signIn(t, ana)
	platform.signIn(t, citra).create("sales", "ana@example.test")

	owner.register("sales", input{
		"name": "aws_eu", "endpoint": "https://s3.eu-west-1.amazonaws.com", "region": "eu-west-1",
		"accessKeyId": "AKIAUSER", "secretAccessKey": testSecret, "roleArn": awsRole,
	})
	mustPass(t, owner.tryCatalogOn("sales", "lake", "aws_eu", ""))
	s := storing{platform: platform, t: t, owner: owner}
	loader, bucket := s.loader("")
	if region := fake.regions[bucket]; !strings.Contains(region, "<LocationConstraint>eu-west-1</LocationConstraint>") {
		t.Errorf("the bucket was made with %q", region)
	}
	loader.createNamespace("raw")
	table := loader.createTable("raw", "orders")
	for key, want := range map[string]string{
		"s3.endpoint": "https://s3.eu-west-1.amazonaws.com", "s3.region": "eu-west-1", "s3.path-style-access": "false", "s3.session-token": "t",
	} {
		if table.Config[key] != want {
			t.Errorf("%s = %q, want %q", key, table.Config[key], want)
		}
	}
	metadata := strings.TrimPrefix(*table.MetadataLocation, "s3://")
	if !json.Valid([]byte(fake.files[metadata])) {
		t.Errorf("the metadata file = %q", fake.files[metadata])
	}
	limited := 0
	for _, role := range fake.roles {
		if folder := strings.TrimPrefix(table.Metadata.Location, "s3://"); strings.Contains(role.Get("Policy"), "arn:aws:s3:::"+folder+"/*") {
			limited++
		}
	}
	if limited != 1 {
		t.Errorf("%d keys were limited to the table, want 1", limited)
	}
	if len(fake.strangers) != 0 {
		t.Errorf("AWS refused %q", fake.strangers)
	}
}
