package api_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type grant struct {
	ID         string
	Principal  struct{ Kind, ID, Name, Email string }
	Object     string
	ObjectKind string
	Level      string
	Waiting    bool
	GivenBy    string
	GivenAt    time.Time
}

func (b *browser) grants(project string) []grant {
	b.t.Helper()
	var grants []grant
	if got := b.call("GET", "/api/projects/"+project+"/grants", nil, &grants); got.status != http.StatusOK {
		b.t.Fatalf("list the grants of %s = %d %s", project, got.status, got.body)
	}
	return grants
}

// Each as "Budi Santoso read lake.raw", and "waiting" after it when nothing has the name.
func (b *browser) grantsInShort(project string) []string {
	b.t.Helper()
	short := []string{}
	for _, one := range b.grants(project) {
		text := one.Principal.Name + " " + one.Level + " " + one.Object
		if one.Waiting {
			text += " waiting"
		}
		short = append(short, text)
	}
	return short
}

func (b *browser) mustHaveGrants(project string, want ...string) {
	b.t.Helper()
	if got := b.grantsInShort(project); !slices.Equal(got, want) {
		b.t.Errorf("grants = %q, want %q", got, want)
	}
}

func (b *browser) tryGrant(project, user, level, object string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/grants",
		input{"principal": input{"kind": "user", "id": user}, "level": level, "object": object}, nil)
}

func (b *browser) give(project, user, level, object string) grant {
	b.t.Helper()
	got := b.tryGrant(project, user, level, object)
	if got.status != http.StatusOK {
		b.t.Fatalf("give %s on %s = %d %s", level, object, got.status, got.body)
	}
	for _, one := range b.grants(project) {
		if one.Principal.ID == user && one.Object == object {
			return one
		}
	}
	b.t.Fatalf("the grant on %s is not listed", object)
	return grant{}
}

func (b *browser) take(project, grant string) page {
	b.t.Helper()
	return b.call("DELETE", "/api/projects/"+project+"/grants/"+grant, nil, nil)
}

func (b *browser) mustTake(project, grant string) {
	b.t.Helper()
	if got := b.take(project, grant); got.status != http.StatusNoContent {
		b.t.Fatalf("take the grant = %d %s", got.status, got.body)
	}
}

// Ana owns the project, and Budi is its member.
func startWithMember(t *testing.T, project string) (platform platform, owner, member *browser, memberID string) {
	t.Helper()
	platform, admin := startWithAdmin(t)
	owner, member = platform.signIn(t, ana), platform.signIn(t, budi)
	admin.create(project, "ana@example.test")
	return platform, owner, member, owner.addMember(project, "budi@example.test", "member").ID
}

func TestOwnerGivesAndTakesGrantsByName(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	if got := owner.open("/api/projects/sales/grants"); strings.TrimSpace(got.body) != "[]" {
		t.Errorf("without a grant, the list = %s", got.body)
	}

	for _, test := range []struct{ level, object, kind string }{
		{"read", "lake", "catalog"},
		{"write", "lake.raw", "namespace"},
		{"read", "lake.raw.orders", "table"},
	} {
		var given grant
		before := time.Now().Add(-time.Minute)
		got := owner.call("POST", "/api/projects/sales/grants",
			input{"principal": input{"kind": "user", "id": budi}, "level": test.level, "object": test.object}, &given)
		if got.status != http.StatusOK {
			t.Fatalf("answer = %d %s", got.status, got.body)
		}
		if listed := owner.grants("sales"); !slices.Contains(listed, given) {
			t.Errorf("listed %+v, given %+v", listed, given)
		}
		if given.GivenAt.Before(before) || given.GivenAt.After(time.Now().Add(time.Minute)) {
			t.Errorf("given at %s", given.GivenAt)
		}
		want := grant{ID: given.ID, Object: test.object, ObjectKind: test.kind, Level: test.level, Waiting: true, GivenBy: "Ana Wijaya", GivenAt: given.GivenAt}
		want.Principal.Kind, want.Principal.ID = "user", budi
		want.Principal.Name, want.Principal.Email = "Budi Santoso", "budi@example.test"
		if given != want {
			t.Errorf("given %+v, want %+v", given, want)
		}
	}

	for _, one := range owner.grants("sales") {
		if one.Object == "lake.raw" {
			owner.mustTake("sales", one.ID)
			mustBe(t, owner.take("sales", one.ID), 404, "no such grant", "")
		}
	}
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting", "Budi Santoso read lake.raw.orders waiting")
}

func TestGrantGivenAgainChangesItsLevel(t *testing.T) {
	platform, owner, _, budi := startWithMember(t, "sales")
	other := platform.signIn(t, eko)
	owner.addMember("sales", "eko@example.test", "owner")

	first := owner.give("sales", budi, "read", "lake.raw")
	owner.give("sales", budi, "read", "lake")
	for _, level := range []string{"write", "write", "read"} {
		again := other.give("sales", budi, level, "lake.raw")
		if again.ID != first.ID || again.Level != level || again.GivenBy != "Eko Prasetyo" || !again.GivenAt.After(first.GivenAt) {
			t.Errorf("given again as %s = %+v, first %+v", level, again, first)
		}
	}
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting", "Budi Santoso read lake.raw waiting")
}

func TestOneGrantStaysOfManyGivenAtOnce(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	statuses := make([]int, 6)
	var requests sync.WaitGroup
	for i := range statuses {
		level := []string{"read", "write"}[i%2]
		requests.Go(func() { statuses[i] = owner.tryGrant("sales", budi, level, "lake").status })
	}
	requests.Wait()
	if slices.ContainsFunc(statuses, func(status int) bool { return status != http.StatusOK }) {
		t.Errorf("statuses = %v", statuses)
	}
	if got := owner.grants("sales"); len(got) != 1 {
		t.Errorf("grants = %+v", got)
	}
}

func TestGrantGoesToAMemberWhoIsNoOwner(t *testing.T) {
	platform, owner, _, budi := startWithMember(t, "sales")
	stranger := platform.signIn(t, eko).mustBeSignedIn().ID

	mustBe(t, owner.tryGrant("sales", stranger, "read", "lake"), 422, "goes to a member", "principal")
	mustBe(t, owner.tryGrant("sales", "00000000-0000-0000-0000-000000000000", "read", "lake"), 422, "goes to a member", "principal")
	mustBe(t, owner.tryGrant("sales", owner.mustBeSignedIn().ID, "read", "lake"), 422, "need no grant", "principal")
	for _, principal := range []any{nil, input{"kind": "user"}, input{"kind": "user", "id": "budi"}, input{"kind": "group", "id": budi}, input{"id": budi}} {
		got := owner.call("POST", "/api/projects/sales/grants", input{"principal": principal, "level": "read", "object": "lake"}, nil)
		if got.status != 422 {
			t.Errorf("a grant to %v = %d %s", principal, got.status, got.body)
		}
	}
	owner.mustHaveGrants("sales")
}

func TestGrantIsReadOrWrite(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	for _, level := range []string{"", "Read", "admin"} {
		if got := owner.tryGrant("sales", budi, level, "lake"); got.status != 422 {
			t.Errorf("level %q = %d %s", level, got.status, got.body)
		}
	}
	owner.mustHaveGrants("sales")
}

func TestGrantNamesACatalogNamespaceOrTable(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	long := strings.Repeat("x", 128)
	good := []string{"a", "b" + strings.Repeat("x", 39), "lake.1", "lake._", "lake." + long, "lake." + long + "." + long}
	for _, object := range good {
		owner.give("sales", budi, "read", object)
	}
	for _, object := range []string{
		"", " ", ".", "b" + strings.Repeat("x", 40), "2lake", "_lake", "Lake", "lake ", "lake\n", "café",
		"lake.", ".raw", "lake..orders", "lake.raw.", "lake.Raw", "lake.ra-w", "lake.raw.orders\n", "lake.raw.orders.id",
		"lake." + long + "x", "lake.raw." + long + "x", `lake."raw"`, "lake/raw", "lake.*",
	} {
		mustBe(t, owner.tryGrant("sales", budi, "read", object), 422, "name a catalog", "object")
	}
	if got := owner.grants("sales"); len(got) != len(good) {
		t.Errorf("%d grants, want %d", len(got), len(good))
	}
}

func TestOnlyOwnersGiveAndTakeGrants(t *testing.T) {
	platform, owner, member, budi := startWithMember(t, "sales")
	platform.signIn(t, eko)
	colleague := owner.addMember("sales", "eko@example.test", "member").ID
	given := owner.give("sales", budi, "write", "lake")

	for _, user := range []string{budi, colleague} {
		mustBe(t, member.tryGrant("sales", user, "read", "lake"), 403, "only owners", "")
	}
	mustBe(t, member.tryGrant("sales", budi, "read", "no such name"), 403, "only owners", "")
	mustBe(t, member.take("sales", given.ID), 403, "only owners", "")
	owner.mustHaveGrants("sales", "Budi Santoso write lake waiting")
}

func TestGrantsAreHiddenFromWhoIsNotAMember(t *testing.T) {
	platform, owner, _, budi := startWithMember(t, "sales")
	given := owner.give("sales", budi, "read", "lake")

	for who, browser := range map[string]*browser{"a platform admin": platform.signIn(t, citra), "another user": platform.signIn(t, eko)} {
		for project, reason := range map[string]string{"sales": "hidden", "nothing": "missing"} {
			for what, got := range map[string]page{
				"list": browser.open("/api/projects/" + project + "/grants"),
				"give": browser.tryGrant(project, budi, "read", "lake"),
				"take": browser.take(project, given.ID),
			} {
				t.Run(who+" "+what+" "+reason, func(t *testing.T) { mustBe(t, got, 404, "no such project", "") })
			}
		}
	}
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting")
}

func TestOwnerTakesOnlyGrantsOfTheirProject(t *testing.T) {
	platform, owner, member, budi := startWithMember(t, "sales")
	platform.signIn(t, citra).create("marketing", "budi@example.test")
	given := owner.give("sales", budi, "read", "lake")

	mustBe(t, member.take("marketing", given.ID), 404, "no such grant", "")
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting")
}

func TestMembersSeeWhoMayReachWhatTheyCanRead(t *testing.T) {
	platform, owner, member, budi := startWithMember(t, "sales")
	platform.signIn(t, eko)
	eko := owner.addMember("sales", "eko@example.test", "member").ID
	for _, object := range []string{"archive", "lake", "lake.marts", "lake.marts.revenue", "lake.raw", "lake.raw.customers", "lake.raw.orders"} {
		owner.give("sales", eko, "read", object)
	}
	member.mustHaveGrants("sales")

	for _, test := range []struct {
		object string
		want   []string
	}{
		{"lake.raw.orders", []string{"lake", "lake.raw", "lake.raw.orders"}},
		{"lake.raw", []string{"lake", "lake.raw", "lake.raw.customers", "lake.raw.orders"}},
		{"lake", []string{"lake", "lake.marts", "lake.marts.revenue", "lake.raw", "lake.raw.customers", "lake.raw.orders"}},
	} {
		given := owner.give("sales", budi, "read", test.object)
		want := []string{"Budi Santoso read " + test.object + " waiting"}
		for _, object := range test.want {
			want = append(want, "Eko Prasetyo read "+object+" waiting")
		}
		member.mustHaveGrants("sales", want...)
		owner.mustTake("sales", given.ID)
		member.mustHaveGrants("sales")
	}
	if got := owner.grants("sales"); len(got) != 7 {
		t.Errorf("the owner sees %d grants, want 7", len(got))
	}
}

func TestRemovedMemberLosesTheirGrants(t *testing.T) {
	platform, owner, member, budi := startWithMember(t, "sales")
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	owner.addMember("marketing", "budi@example.test", "member")
	platform.signIn(t, eko)
	eko := owner.addMember("sales", "eko@example.test", "member").ID
	owner.give("sales", budi, "read", "lake")
	owner.give("sales", budi, "write", "archive.raw.orders")
	owner.give("sales", eko, "read", "lake")
	owner.give("marketing", budi, "read", "lake")

	if got := owner.removeMember("sales", budi); got.status != http.StatusNoContent {
		t.Fatalf("remove the member = %d %s", got.status, got.body)
	}
	owner.mustHaveGrants("sales", "Eko Prasetyo read lake waiting")
	owner.mustHaveGrants("marketing", "Budi Santoso read lake waiting")
	owner.addMember("sales", "budi@example.test", "member")
	member.mustHaveGrants("sales")
}

func TestMemberRemovedWhileTheyGetAGrantKeepsNone(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	// One try can pass by luck.
	for range 15 {
		var requests sync.WaitGroup
		requests.Go(func() { owner.tryGrant("sales", budi, "read", "lake") })
		requests.Go(func() { owner.removeMember("sales", budi) })
		requests.Wait()
		owner.mustHaveGrants("sales")
		owner.addMember("sales", "budi@example.test", "member")
	}
}

func TestProjectWithGrantsIsDeletedWithThem(t *testing.T) {
	platform, owner, _, budi := startWithMember(t, "sales")
	admin := platform.signIn(t, citra)
	owner.give("sales", budi, "read", "lake")
	if got := admin.call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
		t.Fatalf("delete the project = %d %s", got.status, got.body)
	}
	admin.create("sales", "ana@example.test")
	owner.addMember("sales", "budi@example.test", "member")
	owner.mustHaveGrants("sales")
}

// The owner's and the member's answers for each catalog must agree with the list.
func mustSee(t *testing.T, who *browser, project string, want ...string) {
	t.Helper()
	if got := who.catalogs(project); !slices.Equal(got, want) {
		t.Errorf("catalogs = %q, want %q", got, want)
	}
	missing := who.open("/api/projects/" + project + "/catalogs/nothing")
	mustBe(t, missing, 404, "no such catalog", "")
	for _, name := range []string{"archive", "lake"} {
		got := who.open("/api/projects/" + project + "/catalogs/" + name)
		if slices.Contains(want, name) {
			if got.status != http.StatusOK {
				t.Errorf("catalog %s = %d %s", name, got.status, got.body)
			}
		} else if got.status != missing.status || got.body != missing.body {
			t.Errorf("a hidden catalog can be told from none: %s, %s", got.body, missing.body)
		}
	}
}

func startWithCatalogs(t *testing.T, project string, catalogs ...string) (platform platform, storage rustFS, owner, member *browser, memberID string) {
	t.Helper()
	platform, storage, owner = startWithStorage(t, project)
	member = platform.signIn(t, budi)
	for _, catalog := range catalogs {
		owner.createCatalog(project, catalog)
	}
	return platform, storage, owner, member, owner.addMember(project, "budi@example.test", "member").ID
}

func TestMemberSeesACatalogWhenAGrantReachesIntoIt(t *testing.T) {
	_, _, owner, member, budi := startWithCatalogs(t, "sales", "archive", "lake")
	mustSee(t, member, "sales")
	mustSee(t, owner, "sales", "archive", "lake")

	for _, level := range []string{"read", "write"} {
		for _, object := range []string{"lake", "lake.raw", "lake.raw.orders"} {
			given := owner.give("sales", budi, level, object)
			mustSee(t, member, "sales", "lake")
			owner.mustTake("sales", given.ID)
			mustSee(t, member, "sales")
		}
	}
	owner.give("sales", budi, "read", "lak")
	owner.give("sales", budi, "read", "lake2.raw")
	mustSee(t, member, "sales")
}

func TestMemberMayReadButNotDeleteACatalog(t *testing.T) {
	_, _, owner, member, budi := startWithCatalogs(t, "sales", "archive", "lake")
	for _, level := range []string{"read", "write"} {
		owner.give("sales", budi, level, "lake")
		mustBe(t, member.deleteCatalog("sales", "lake"), 403, "only owners", "")
		mustBe(t, member.deleteCatalog("sales", "archive"), 404, "no such catalog", "")
		mustBe(t, member.tryCatalog("sales", "other"), 403, "only owners", "")
	}
	mustSee(t, owner, "sales", "archive", "lake")
}

func TestOwnersRoleCountsAtTheNextRequest(t *testing.T) {
	_, _, owner, member, budi := startWithCatalogs(t, "sales", "archive", "lake")
	owner.give("sales", budi, "read", "lake")
	for role, want := range map[string][]string{"owner": {"archive", "lake"}, "member": {"lake"}} {
		if got := owner.changeRole("sales", budi, role); got.status != http.StatusOK {
			t.Fatalf("make %s = %d %s", role, got.status, got.body)
		}
		mustSee(t, member, "sales", want...)
	}
}

func TestGrantWaitsForItsObject(t *testing.T) {
	_, _, owner, member, budi := startWithCatalogs(t, "sales")
	owner.give("sales", budi, "read", "lake")
	owner.give("sales", budi, "write", "lake.raw")
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting", "Budi Santoso write lake.raw waiting")
	mustSee(t, member, "sales")

	owner.createCatalog("sales", "lake")
	owner.mustHaveGrants("sales", "Budi Santoso read lake", "Budi Santoso write lake.raw waiting")
	mustSee(t, member, "sales", "lake")
}

func TestGrantOnACatalogOfAnotherProjectWaits(t *testing.T) {
	platform, _, owner, _, budi := startWithCatalogs(t, "sales", "lake")
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	owner.addMember("marketing", "budi@example.test", "member")
	owner.give("marketing", budi, "read", "lake")
	owner.mustHaveGrants("marketing", "Budi Santoso read lake waiting")
}

func TestDeletedCatalogTakesTheGrantsOnItAndInIt(t *testing.T) {
	platform, storage, owner, member, budi := startWithCatalogs(t, "sales", "archive", "lake")
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	owner.addMember("marketing", "budi@example.test", "member")
	objects := []string{"archive.raw", "lake", "lake.raw", "lake.raw.orders", "lake2"}
	var all []string
	for _, object := range objects {
		owner.give("sales", budi, "write", object)
		text := "Budi Santoso write " + object
		if object != "lake" {
			text += " waiting"
		}
		all = append(all, text)
	}
	owner.give("marketing", budi, "read", "lake")

	storage.proxy.refuses = isBucketCall("DELETE")
	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusInternalServerError {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	storage.proxy.refuses = nil
	owner.mustHaveGrants("sales", all...)

	if got := owner.deleteCatalog("sales", "lake"); got.status != http.StatusNoContent {
		t.Fatalf("answer = %d %s", got.status, got.body)
	}
	owner.mustHaveGrants("sales", "Budi Santoso write archive.raw waiting", "Budi Santoso write lake2 waiting")
	owner.mustHaveGrants("marketing", "Budi Santoso read lake waiting")

	owner.createCatalog("sales", "lake")
	mustSee(t, member, "sales", "archive")
}
