package api_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type projectCatalog struct {
	Name      string
	CreatedAt time.Time
}

func (b *browser) catalogs(project string) []string {
	b.t.Helper()
	var catalogs []projectCatalog
	if got := b.call("GET", "/api/projects/"+project+"/catalogs", nil, &catalogs); got.status != http.StatusOK {
		b.t.Fatalf("list the catalogs of %s = %d %s", project, got.status, got.body)
	}
	names := []string{}
	for _, one := range catalogs {
		names = append(names, one.Name)
	}
	return names
}

func (b *browser) tryCatalog(project, name string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/catalogs", input{"name": name}, nil)
}

func (b *browser) createCatalog(project, name string) {
	b.t.Helper()
	if got := b.tryCatalog(project, name); got.status != http.StatusCreated {
		b.t.Fatalf("create catalog %s in %s = %d %s", name, project, got.status, got.body)
	}
}

func (b *browser) deleteCatalog(project, name string) page {
	b.t.Helper()
	return b.call("DELETE", "/api/projects/"+project+"/catalogs/"+name, nil, nil)
}

// Ana owns the projects.
func startWithStorage(t *testing.T, projects ...string) (platform, rustFS, *browser) {
	t.Helper()
	storage := startRustFS(t)
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, storage: storage.forServe(t)})
	admin, owner := platform.signIn(t, citra), platform.signIn(t, ana)
	for _, project := range projects {
		admin.create(project, "ana@example.test")
	}
	return platform, storage, owner
}

func TestOwnerCreatesACatalogByItsNameOnly(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales")
	if got := owner.open("/api/projects/sales/catalogs"); strings.TrimSpace(got.body) != "[]" {
		t.Errorf("without a catalog, the list = %s", got.body)
	}
	buckets := storage.buckets(t)

	before := time.Now().Add(-time.Minute)
	var created, read projectCatalog
	got := owner.call("POST", "/api/projects/sales/catalogs", input{"name": "lake"}, &created)
	if got.status != http.StatusCreated || created.Name != "lake" {
		t.Fatalf("answer = %d %s", got.status, got.body)
	}
	if created.CreatedAt.Before(before) || created.CreatedAt.After(time.Now().Add(time.Minute)) {
		t.Errorf("created at %s", created.CreatedAt)
	}
	if got := owner.call("GET", "/api/projects/sales/catalogs/lake", nil, &read); got.status != http.StatusOK || read != created {
		t.Errorf("answer = %d %s, want %+v", got.status, got.body, created)
	}
	owner.createCatalog("sales", "archive")
	if got := owner.catalogs("sales"); !slices.Equal(got, []string{"archive", "lake"}) {
		t.Errorf("catalogs = %q", got)
	}

	made := added(buckets, storage.buckets(t))
	if len(made) != 2 {
		t.Fatalf("buckets made = %q, want one for each catalog", made)
	}
	for _, bucket := range made {
		if !regexp.MustCompile(`^cs-[0-9a-f-]{36}$`).MatchString(bucket) {
			t.Errorf("bucket = %q", bucket)
		}
		if files := storage.files(t, bucket); len(files) != 0 {
			t.Errorf("a new catalog's bucket holds %q", files)
		}
	}
}

func TestCatalogNameFollowsItsRules(t *testing.T) {
	_, _, owner := startWithStorage(t, "sales")
	for name, status := range map[string]int{
		"a":                           201,
		"lake_2":                      201,
		"b" + strings.Repeat("x", 39): 201,
		"b" + strings.Repeat("x", 40): 422,
		"":                            422,
		"2lake":                       422,
		"_lake":                       422,
		"Lake":                        422,
		"lake-eu":                     422,
		"lake/eu":                     422,
		"lake\n":                      422,
		"café":                        422,
	} {
		got := owner.tryCatalog("sales", name)
		if status == 201 && got.status != 201 {
			t.Errorf("name %q = %d %s", name, got.status, got.body)
		}
		if status == 422 {
			mustBe(t, got, 422, "starts with a letter", "name")
		}
	}
	for _, name := range []string{"main", "memory", "system", "temp"} {
		mustBe(t, owner.tryCatalog("sales", name), 422, "DuckDB has its own", "name")
	}
	if got := owner.catalogs("sales"); len(got) != 3 {
		t.Errorf("catalogs = %q", got)
	}
}

func TestCatalogNameIsUniqueInItsProject(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales", "marketing")
	owner.createCatalog("sales", "lake")
	buckets := storage.buckets(t)
	mustBe(t, owner.tryCatalog("sales", "lake"), 409, "another catalog of the project has this name", "name")
	if made := added(buckets, storage.buckets(t)); len(made) != 0 {
		t.Errorf("the refused catalog made %q", made)
	}
	owner.createCatalog("marketing", "lake")
	if got := owner.catalogs("sales"); !slices.Equal(got, []string{"lake"}) {
		t.Errorf("catalogs = %q", got)
	}
}

func TestCatalogsAreHiddenFromWhoMayNotReadThem(t *testing.T) {
	platform, _, owner := startWithStorage(t, "sales")
	member, stranger := platform.signIn(t, budi), platform.signIn(t, eko)
	owner.addMember("sales", "budi@example.test", "member")
	owner.createCatalog("sales", "lake")

	if got := member.open("/api/projects/sales/catalogs"); got.status != 200 || strings.TrimSpace(got.body) != "[]" {
		t.Errorf("a member lists %d %s", got.status, got.body)
	}
	mustBe(t, member.tryCatalog("sales", "other"), 403, "only owners", "")
	for _, method := range []string{"GET", "DELETE"} {
		hidden := member.call(method, "/api/projects/sales/catalogs/lake", nil, nil)
		missing := member.call(method, "/api/projects/sales/catalogs/nothing", nil, nil)
		mustBe(t, hidden, 404, "no such catalog", "")
		if hidden.status != missing.status || hidden.body != missing.body {
			t.Errorf("a member can tell a hidden catalog from none: %s, %s", hidden.body, missing.body)
		}
		mustBe(t, owner.call(method, "/api/projects/sales/catalogs/nothing", nil, nil), 404, "no such catalog", "")
	}

	mustBe(t, stranger.open("/api/projects/sales/catalogs"), 404, "no such project", "")
	mustBe(t, stranger.open("/api/projects/sales/catalogs/lake"), 404, "no such project", "")
	mustBe(t, stranger.tryCatalog("sales", "other"), 404, "no such project", "")
	mustBe(t, stranger.deleteCatalog("sales", "lake"), 404, "no such project", "")
	if got := owner.catalogs("sales"); !slices.Equal(got, []string{"lake"}) {
		t.Errorf("catalogs = %q", got)
	}
}

func TestProjectsStorageUserReachesTheBucketsOfThatProjectOnly(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales", "marketing")
	buckets, users := map[string][]string{}, map[string]string{}
	for _, project := range []string{"sales", "marketing"} {
		bucketsBefore, usersBefore := storage.buckets(t), storage.users(t)
		owner.createCatalog(project, "lake")
		owner.createCatalog(project, "archive")
		buckets[project] = added(bucketsBefore, storage.buckets(t))
		made := added(usersBefore, storage.users(t))
		if len(made) != 1 {
			t.Fatalf("two catalogs of %s made the users %q, want one", project, made)
		}
		users[project] = made[0]
	}
	for _, all := range buckets {
		for _, bucket := range all {
			if err := put(t.Context(), storage.admin(), bucket, "orders.parquet"); err != nil {
				t.Fatal(err)
			}
		}
	}

	for project, other := range map[string]string{"sales": "marketing", "marketing": "sales"} {
		user := storage.takeOver(t, users[project])
		for _, bucket := range buckets[project] {
			if err := put(t.Context(), user, bucket, "customers.parquet"); err != nil {
				t.Errorf("%s writes its own bucket: %v", project, err)
			}
			if err := read(t.Context(), user, bucket, "orders.parquet"); err != nil {
				t.Errorf("%s reads its own bucket: %v", project, err)
			}
		}
		for _, bucket := range buckets[other] {
			for what, err := range map[string]error{
				"reads":  read(t.Context(), user, bucket, "orders.parquet"),
				"writes": put(t.Context(), user, bucket, "orders.parquet"),
				"lists":  list(t.Context(), user, bucket),
			} {
				if !isDenied(err) {
					t.Errorf("%s %s a bucket of %s: %v", project, what, other, err)
				}
			}
		}
		if got := storage.callAdmin(t, users[project], testSecret, "GET", "list-users", nil); got.status != http.StatusForbidden {
			t.Errorf("the user of %s is an admin of the storage: %d %s", project, got.status, got.body)
		}
	}
}

func isAdminCall(name string) func(*http.Request) bool {
	return func(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/rustfs/admin/v3/"+name) }
}

func isBucketCall(method string) func(*http.Request) bool {
	return func(r *http.Request) bool {
		return r.Method == method && strings.Count(strings.Trim(r.URL.Path, "/"), "/") == 0
	}
}

func isObjectCall(method string) func(*http.Request) bool {
	return func(r *http.Request) bool {
		return r.Method == method && strings.HasPrefix(r.URL.Path, "/cs-") && !isBucketCall(method)(r)
	}
}

func TestCatalogThatCannotStoreFilesIsNotMade(t *testing.T) {
	platform, storage, owner := startWithStorage(t)
	admin := platform.signIn(t, citra)

	for step, refuses := range map[string]func(*http.Request) bool{
		"make the user":         isAdminCall("add-user"),
		"save the policy":       isAdminCall("add-canned-policy"),
		"give the policy":       isAdminCall("set-user-or-group-policy"),
		"make the bucket":       isBucketCall("PUT"),
		"write the test object": isObjectCall("PUT"),
		"read the test object":  isObjectCall("GET"),
		"delete it":             isObjectCall("DELETE"),
	} {
		t.Run(step, func(t *testing.T) {
			admin.create("sales", "ana@example.test")
			// The first catalog of the project, and then its second.
			for _, name := range []string{"lake", "archive"} {
				buckets, users := storage.buckets(t), storage.users(t)
				// Once, so that serve can clean up.
				var once sync.Once
				storage.proxy.refuses = func(r *http.Request) (refused bool) {
					if refuses(r) {
						once.Do(func() { refused = true })
					}
					return refused
				}
				got := owner.tryCatalog("sales", name)
				storage.proxy.refuses = nil

				if got.status != 500 || !strings.Contains(got.body, `"detail":"the catalog was not made"`) {
					t.Errorf("answer = %d %s", got.status, got.body)
				}
				if slices.Contains(owner.catalogs("sales"), name) {
					t.Error("the project has the catalog")
				}
				if made := added(buckets, storage.buckets(t)); len(made) != 0 {
					t.Errorf("buckets left: %q", made)
				}
				if made := added(users, storage.users(t)); len(made) != 0 {
					t.Errorf("users left: %q", made)
				}
				if gone := added(storage.users(t), users); len(gone) != 0 {
					t.Errorf("users gone: %q", gone)
				}

				owner.createCatalog("sales", name)
			}
			for _, name := range []string{"lake", "archive"} {
				if got := owner.deleteCatalog("sales", name); got.status != http.StatusNoContent {
					t.Fatalf("delete = %d %s", got.status, got.body)
				}
			}
			if got := admin.call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
				t.Fatalf("delete the project = %d %s", got.status, got.body)
			}
		})
	}
}

func TestCatalogIsNotMadeWhileTheStorageDoesNotAnswer(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")
	if got := owner.tryCatalog("sales", "lake"); got.status != 500 || !strings.Contains(got.body, "the catalog was not made") {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	if got := owner.catalogs("sales"); len(got) != 0 {
		t.Errorf("catalogs = %q", got)
	}
}

func TestCatalogIsMadeWholeWhenTheBrowserGoesAway(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales")
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	storage.proxy.refuses = func(r *http.Request) bool {
		if isBucketCall("PUT")(r) {
			leave()
			time.Sleep(200 * time.Millisecond)
		}
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", owner.platform.url+"/api/projects/sales/catalogs", strings.NewReader(`{"name":"lake"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", owner.platform.url)
	req.Header.Set("Content-Type", "application/json")
	if res, err := owner.client.Do(req); err == nil {
		_ = res.Body.Close()
		t.Fatalf("answer = %d, want none", res.StatusCode)
	}

	for deadline := time.Now().Add(10 * time.Second); len(owner.catalogs("sales")) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the catalog was not made")
		}
	}
	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Errorf("delete = %d %s", got.status, got.body)
	}
}

func TestCatalogsCreatedAtOnceAllWork(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales")
	bucketsBefore, usersBefore := storage.buckets(t), storage.users(t)
	statuses := make([]int, 5)
	var requests sync.WaitGroup
	for i := range statuses {
		requests.Go(func() { statuses[i] = owner.tryCatalog("sales", fmt.Sprintf("lake_%d", i)).status })
	}
	requests.Wait()
	if slices.ContainsFunc(statuses, func(status int) bool { return status != http.StatusCreated }) {
		t.Fatalf("statuses = %v", statuses)
	}
	users := added(usersBefore, storage.users(t))
	if len(users) != 1 {
		t.Fatalf("users = %q, want one", users)
	}
	user := storage.takeOver(t, users[0])
	for _, bucket := range added(bucketsBefore, storage.buckets(t)) {
		if err := put(t.Context(), user, bucket, "orders.parquet"); err != nil {
			t.Errorf("the project's user does not reach a bucket: %v", err)
		}
	}
}

func TestDeletedCatalogTakesItsFilesAndNoOthers(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales")
	before := storage.buckets(t)
	owner.createCatalog("sales", "lake")
	lake := added(before, storage.buckets(t))[0]
	owner.createCatalog("sales", "archive")
	archive := added(append(before, lake), storage.buckets(t))[0]
	for _, bucket := range []string{lake, archive} {
		for _, file := range []string{"raw/orders/1.parquet", "left"} {
			if err := put(t.Context(), storage.admin(), bucket, file); err != nil {
				t.Fatal(err)
			}
		}
	}

	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Fatalf("answer = %d %s", got.status, got.body)
	}
	if got := owner.catalogs("sales"); !slices.Equal(got, []string{"archive"}) {
		t.Errorf("catalogs = %q", got)
	}
	mustBe(t, owner.deleteCatalog("sales", "lake"), 404, "no such catalog", "")
	if left := added(before, storage.buckets(t)); !slices.Equal(left, []string{archive}) {
		t.Errorf("buckets left = %q, want %q", left, archive)
	}
	if files := storage.files(t, archive); len(files) != 2 {
		t.Errorf("the other catalog holds %q", files)
	}

	// The name can be used again, also by the first catalog after the last one went.
	owner.createCatalog("sales", "lake")
	for _, name := range []string{"lake", "archive"} {
		if got := owner.deleteCatalog("sales", name); got.status != http.StatusNoContent {
			t.Errorf("delete %s = %d %s", name, got.status, got.body)
		}
	}
	owner.createCatalog("sales", "lake")
}

func TestCatalogThatCouldNotBeDeletedCanBeDeletedAgain(t *testing.T) {
	_, storage, owner := startWithStorage(t, "sales")
	before := storage.buckets(t)
	for step, refuses := range map[string]func(*http.Request) bool{
		"delete the bucket": isBucketCall("DELETE"),
		"save the policy":   isAdminCall("add-canned-policy"),
		"give the policy":   isAdminCall("set-user-or-group-policy"),
	} {
		t.Run(step, func(t *testing.T) {
			owner.createCatalog("sales", "lake")
			storage.proxy.refuses = refuses
			got := owner.deleteCatalog("sales", "lake")
			storage.proxy.refuses = nil
			if got.status != http.StatusInternalServerError {
				t.Errorf("answer = %d %s", got.status, got.body)
			}
			if got := owner.catalogs("sales"); !slices.Equal(got, []string{"lake"}) {
				t.Errorf("catalogs = %q", got)
			}
			if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
				t.Errorf("the second try = %d %s", got.status, got.body)
			}
			if left := added(before, storage.buckets(t)); len(left) != 0 {
				t.Errorf("buckets left = %q", left)
			}
		})
	}
}

func TestProjectThatHoldsACatalogIsNotDeleted(t *testing.T) {
	platform, storage, owner := startWithStorage(t, "sales")
	admin := platform.signIn(t, citra)
	usersBefore := storage.users(t)
	owner.createCatalog("sales", "lake")

	mustBe(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil), 409, "holds a catalog", "")
	if got := owner.catalogs("sales"); !slices.Equal(got, []string{"lake"}) {
		t.Errorf("catalogs = %q", got)
	}
	if users := added(usersBefore, storage.users(t)); len(users) != 1 {
		t.Errorf("users = %q, want the project's", users)
	}

	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Fatalf("delete the catalog = %d %s", got.status, got.body)
	}
	if got := admin.call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
		t.Fatalf("delete the project = %d %s", got.status, got.body)
	}
	if left := added(usersBefore, storage.users(t)); len(left) != 0 {
		t.Errorf("users left = %q", left)
	}
}

func TestProjectWhoseStorageUserIsGoneCanBeDeleted(t *testing.T) {
	platform, storage, owner := startWithStorage(t, "sales")
	usersBefore := storage.users(t)
	owner.createCatalog("sales", "lake")
	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Fatalf("delete the catalog = %d %s", got.status, got.body)
	}
	for _, user := range added(usersBefore, storage.users(t)) {
		if got := storage.callAdmin(t, storage.AdminAccessKey, storage.AdminSecretKey, "DELETE", "remove-user?accessKey="+user, nil); got.status != http.StatusOK {
			t.Fatalf("remove the user = %d %s", got.status, got.body)
		}
	}
	if got := platform.signIn(t, citra).call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
		t.Errorf("delete the project = %d %s", got.status, got.body)
	}
}

func TestProjectsStorageKeyOpensOnlyWithTheSecretsKey(t *testing.T) {
	platform, storage, owner := startWithStorage(t, "sales")
	owner.createCatalog("sales", "lake")

	restarted := settings{databaseURL: platform.databaseURL, storage: storage.forServe(t)}
	restarted.secretsKey = "QUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUE="
	owner.platform = start(t, restarted)
	if got := owner.tryCatalog("sales", "archive"); got.status != http.StatusInternalServerError {
		t.Errorf("with another key, the answer = %d %s", got.status, got.body)
	}
	restarted.secretsKey = ""
	owner.platform = start(t, restarted)
	owner.createCatalog("sales", "archive")
}
