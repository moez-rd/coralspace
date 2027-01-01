package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const queryTime = 2 * time.Minute

// The client of a query that runs as the user.
func (c catalogClient) queryAs(user string) catalogClient {
	c.t.Helper()
	id, err := uuid.Parse(user)
	if err != nil {
		c.t.Fatal(err)
	}
	projects, err := c.platform.database.ListProjectsOfUser(c.t.Context(), id)
	if err != nil {
		c.t.Fatal(err)
	}
	sales := slices.IndexFunc(projects, func(one sqlc.ListProjectsOfUserRow) bool { return one.Name == "sales" })
	if c.token, err = c.platform.tokens.IssueToQuery(c.t.Context(), projects[sales].ID, id, queryTime); err != nil {
		c.t.Fatal(err)
	}
	return c
}

// Ana owns sales with the table lake.raw.orders, and Budi is its member.
func startWithQueries(t *testing.T) (owner *browser, loader catalogClient, member string) {
	t.Helper()
	owner, loader = startWithNamespace(t)
	loader.createTable("raw", "orders")
	loader.platform.signIn(t, budi)
	return owner, loader, owner.addMember("sales", "budi@example.test", "member").ID
}

func TestQueryOnlyReads(t *testing.T) {
	owner, loader, member := startWithQueries(t)
	owner.give("sales", member, "write", "lake")
	_, ana := owner.me()
	for who, user := range map[string]string{"an owner": ana.ID, "a member who may write": member} {
		t.Run(who, func(t *testing.T) {
			loader.t = t
			query := loader.queryAs(user)
			query.mustList("", "raw")
			query.mustHaveTables("raw", "orders")
			loaded := query.load("raw.orders")
			for name, got := range map[string]answer{
				"create a namespace":  query.tryNamespace("made"),
				"drop a namespace":    query.send("DELETE", "/raw", nil),
				"change properties":   query.send("POST", "/raw/properties", input{"updates": input{"owner": "Ana"}}),
				"create a table":      query.tryTable("raw", "made", nil),
				"stage a table":       query.tryTable("raw", "made", input{"stage-create": true}),
				"register a table":    query.tryRegister("raw", "made", *loaded.MetadataLocation),
				"rename a table":      query.tryRename("raw.orders", "raw.renamed"),
				"drop a table":        query.tryDrop("raw.orders"),
				"commit":              query.tryCommit(setProperty("raw.orders", "a", "b")),
				"commit a change set": query.tryTransaction(setProperty("raw.orders", "a", "b")),
			} {
				t.Run(name, func(t *testing.T) { mustBeIcebergError(t, got, http.StatusForbidden, "ForbiddenException") })
			}
			loader.mustHaveTables("raw", "orders")
		})
	}
}

func TestKeyOfAQueryReadsInsideThePlatformForFifteenMinutes(t *testing.T) {
	owner, loader, _ := startWithQueries(t)
	_, ana := owner.me()
	before := time.Now()
	loaded := loader.queryAs(ana.ID).load("raw.orders")
	if got := loaded.Config["s3.endpoint"]; got == "" || got == loader.storage.PublishedEndpoint.String() {
		t.Errorf("s3.endpoint = %q, want where the platform's own containers reach the storage", got)
	}
	ms, err := strconv.ParseInt(loaded.Config["s3.session-token-expires-at-ms"], 10, 64)
	if lives := time.UnixMilli(ms).Sub(before); err != nil || lives < 14*time.Minute || lives > 16*time.Minute {
		t.Errorf("the key lives %s", lives)
	}

	bucket, name := loader.bucket(), strings.TrimPrefix(loaded.Metadata.Location, loader.place(""))+"/data/rows"
	loader.putFiles(name)
	if _, err := loaded.s3().GetObject(t.Context(), &s3.GetObjectInput{Bucket: &bucket, Key: &name}); err != nil {
		t.Errorf("read a file of the table: %v", err)
	}
	if _, err := loaded.s3().PutObject(t.Context(), &s3.PutObjectInput{Bucket: &bucket, Key: &name, Body: bytes.NewReader(nil)}); err == nil {
		t.Error("the key writes")
	}
	if _, err := loaded.s3().DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: &bucket, Key: aws.String(name)}); err == nil {
		t.Error("the key deletes")
	}
}

func TestQueryReachesWhatItsUserMayReadNow(t *testing.T) {
	owner, loader, member := startWithQueries(t)
	query := loader.queryAs(member)
	mustBeIcebergError(t, query.tryLoad("raw.orders"), http.StatusNotFound, "NoSuchWarehouseException")
	grant := owner.give("sales", member, "read", "lake.raw.orders")
	query.load("raw.orders")
	owner.mustTake("sales", grant.ID)
	mustBeIcebergError(t, query.tryLoad("raw.orders"), http.StatusNotFound, "NoSuchWarehouseException")

	if got := owner.changeRole("sales", member, "owner"); got.status != http.StatusOK {
		t.Fatal(got)
	}
	query.load("raw.orders")
	if got := owner.removeMember("sales", member); got.status != http.StatusNoContent {
		t.Fatal(got)
	}
	mustBeIcebergError(t, query.tryLoad("raw.orders"), http.StatusUnauthorized, "NotAuthorizedException")
}

func TestQueryReachesNoOtherProjectOfItsUser(t *testing.T) {
	platform, _, owner := startWithStorage(t, "sales", "finance")
	owner.createCatalog("finance", "lake")
	_, ana := owner.me()
	query := catalogClient{t: t, platform: platform}.queryAs(ana.ID)
	mustBeIcebergError(t, platform.asCatalogClient(t, query.token, "config?warehouse=finance/lake"), http.StatusNotFound, "NoSuchWarehouseException")
	owner.createCatalog("sales", "lake")
	platform.config(t, query.token, "sales/lake")
}

func TestTokenOfAQueryEndsSoonAfterItsTimeLimit(t *testing.T) {
	owner, loader, _ := startWithQueries(t)
	_, ana := owner.me()
	query := loader.queryAs(ana.ID)
	// A query may have to wait before it starts.
	loader.platform.clock.advance(queryTime + 10*time.Second)
	query.load("raw.orders")
	loader.platform.clock.advance(time.Minute)
	mustBeIcebergError(t, query.tryLoad("raw.orders"), http.StatusUnauthorized, "NotAuthorizedException")
}

func TestContainersOfThePlatformReadThePublicKeysWithoutAToken(t *testing.T) {
	platform, _, _ := startWithAccount(t)
	public := request(t, http.MethodGet, platform.url+"/.well-known/jwks.json")
	inside := request(t, http.MethodGet, platform.dataURL+"/.well-known/jwks.json")
	if inside.status != http.StatusOK || inside.body != public.body {
		t.Errorf("answer = %d %s, want %s", inside.status, inside.body, public.body)
	}
	if got := request(t, http.MethodGet, platform.dataURL+"/api/me"); got.status != http.StatusNotFound {
		t.Errorf("the rest of serve answers there: %d %s", got.status, got.body)
	}
}

func TestListOfStorageHostsNamesThePortThatAnEndpointLeavesOut(t *testing.T) {
	s := startStoring(t, "sales")
	s.outside.serve(storageAddress+":80", s.outside.servers[storageAddress+":9000"])
	s.owner.register("sales", storageOf(s.maker).but("endpoint", "http://"+storageHost))
	if got := request(t, http.MethodGet, s.dataURL+"/storages"); !strings.Contains(got.body, `["`+storageHost+`:80"]`) {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
}

func TestWhoKnowsTheListOfStorageHostsWaitsForAChange(t *testing.T) {
	s := startStoring(t, "sales")
	ask := func(known string) <-chan answer {
		answers := make(chan answer, 1)
		go func() { answers <- request(t, http.MethodGet, s.dataURL+"/storages?known="+known) }()
		return answers
	}
	version := func(got answer) string {
		var list struct{ Version json.Number }
		if err := json.Unmarshal([]byte(got.body), &list); err != nil || got.status != http.StatusOK {
			t.Fatalf("answer = %d %s", got.status, got.body)
		}
		return list.Version.String()
	}
	first := version(<-ask(""))
	// As after another database took the place of the one that it knows.
	if got := version(<-ask("1000")); got != first {
		t.Errorf("version = %s, want %s", got, first)
	}
	waiting := ask(first)
	select {
	case got := <-waiting:
		t.Fatalf("answered before a change: %s", got.body)
	case <-time.After(1500 * time.Millisecond):
	}
	s.owner.register("sales", storageOf(s.maker))
	select {
	case got := <-waiting:
		if version(got) == first || !strings.Contains(got.body, storageHost) {
			t.Errorf("answer = %s", got.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no answer after a change")
	}

	waiting = ask(version(<-ask("")))
	time.Sleep(100 * time.Millisecond)
	started := time.Now()
	s.stop()
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("who waits held serve up for %s", took)
	}
	<-waiting
}

func TestListOfStorageHostsFollowsRegisteredStorage(t *testing.T) {
	s := startStoring(t, "sales", "finance")
	last := int64(-1)
	mustList := func(grows bool, want ...string) {
		t.Helper()
		got := request(t, http.MethodGet, s.dataURL+"/storages")
		var list struct {
			Version *int64
			Hosts   []string
		}
		if err := json.Unmarshal([]byte(got.body), &list); err != nil || got.status != http.StatusOK || list.Version == nil || list.Hosts == nil {
			t.Fatalf("answer = %d %s", got.status, got.body)
		}
		if !slices.Equal(list.Hosts, want) {
			t.Errorf("hosts = %q, want %q", list.Hosts, want)
		}
		if grows != (*list.Version > last) {
			t.Errorf("version = %d after %d", *list.Version, last)
		}
		last = *list.Version
	}
	mustList(true)
	const host = storageHost + ":9000"
	s.owner.register("sales", storageOf(s.maker))
	mustList(true, host)
	s.owner.register("finance", storageOf(s.maker))
	mustList(true, host)
	mustPass(t, s.owner.replaceKey("ours", s.user, testSecret))
	s.owner.createCatalog("sales", "lake")
	mustList(false, host)
	mustPass(t, s.owner.deleteStorage("ours"))
	mustList(true, host)
	mustPass(t, s.signIn(t, citra).call("DELETE", "/api/platform/projects/finance", nil, nil))
	mustList(true)
	s.owner.register("sales", storageOf(s.maker).but("pathStyle", false))
	mustList(true, "*."+host, host)

	if got := request(t, http.MethodGet, s.url+"/storages"); got.body != consolePage {
		t.Errorf("the public side of serve answers with the list: %s", got.body)
	}
}
