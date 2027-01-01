package api_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Citra is the platform admin of these tests.
var citra = claims{"sub": "4", "email": "citra@example.test", "email_verified": true, "name": "Citra Lestari"}

func startWithAdmin(t *testing.T) (platform, *browser) {
	t.Helper()
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}})
	return platform, platform.signIn(t, citra)
}

func (p platform) signIn(t *testing.T, user claims) *browser {
	t.Helper()
	p.provider.user = user
	browser := p.browser(t)
	browser.open("/auth/login")
	browser.mustBeSignedIn()
	return browser
}

type input map[string]any

type projectOfUser struct{ Name, DisplayName, Role string }

func (b *browser) projects() []projectOfUser {
	b.t.Helper()
	var me struct{ Projects []projectOfUser }
	if got := b.call("GET", "/api/me", nil, &me); got.status != http.StatusOK {
		b.t.Fatalf("GET /api/me = %d %s", got.status, got.body)
	}
	return me.Projects
}

func (b *browser) isPlatformAdmin() bool {
	b.t.Helper()
	var me struct{ PlatformAdmin bool }
	if got := b.call("GET", "/api/me", nil, &me); got.status != http.StatusOK {
		b.t.Fatalf("GET /api/me = %d %s", got.status, got.body)
	}
	return me.PlatformAdmin
}

type owner struct{ Email, Name string }

type platformProject struct {
	Name, DisplayName string
	Owners            []owner
	MemoryQuota       string
	CreatedAt         time.Time
}

func (b *browser) platformProjects() []platformProject {
	b.t.Helper()
	var projects []platformProject
	if got := b.call("GET", "/api/platform/projects", nil, &projects); got.status != http.StatusOK {
		b.t.Fatalf("GET /api/platform/projects = %d %s", got.status, got.body)
	}
	return projects
}

func (b *browser) create(name, ownerEmail string) {
	b.t.Helper()
	got := b.call("POST", "/api/platform/projects", input{"name": name, "ownerEmail": ownerEmail, "memoryQuota": "16 GiB"}, nil)
	if got.status != http.StatusCreated {
		b.t.Fatalf("create %s = %d %s", name, got.status, got.body)
	}
}

func mustBe(t *testing.T, got page, status int, reason, field string) {
	t.Helper()
	var problem struct {
		Detail string
		Errors []struct{ Message, Location string }
	}
	if err := json.Unmarshal([]byte(got.body), &problem); err != nil {
		t.Fatalf("answer = %d %q: %v", got.status, got.body, err)
	}
	if got.status != status || !strings.Contains(problem.Detail, reason) {
		t.Errorf("answer = %d %q, want %d %q", got.status, problem.Detail, status, reason)
	}
	if field == "" {
		return
	}
	if len(problem.Errors) != 1 || problem.Errors[0].Location != "body."+field || problem.Errors[0].Message != problem.Detail {
		t.Errorf("errors = %+v, want the reason at %s", problem.Errors, field)
	}
}

func TestOwnerFindsTheProjectAPlatformAdminCreatedForThem(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	if got := owner.open("/api/me"); !strings.Contains(got.body, `"projects":[]`) {
		t.Errorf("in no project, me = %s", got.body)
	}

	var created platformProject
	got := admin.call("POST", "/api/platform/projects",
		input{"name": "sales", "displayName": " Sales analytics ", "ownerEmail": "ANA@example.test", "memoryQuota": "16 GiB"}, &created)
	if got.status != http.StatusCreated {
		t.Fatalf("answer = %d %s", got.status, got.body)
	}
	if listed := admin.platformProjects(); len(listed) != 1 || !reflect.DeepEqual(listed[0], created) {
		t.Errorf("listed %+v, created %+v", listed, created)
	}

	want := projectOfUser{"sales", "Sales analytics", "owner"}
	if got := owner.projects(); len(got) != 1 || got[0] != want {
		t.Errorf("the owner's projects = %+v, want %+v", got, want)
	}
	var read projectOfUser
	if got := owner.call("GET", "/api/projects/sales", nil, &read); got.status != http.StatusOK || read != want {
		t.Errorf("answer = %d %s, want %+v", got.status, got.body, want)
	}
}

func TestPlatformAdminListsProjectsWithTheirOwnersOnly(t *testing.T) {
	platform, admin := startWithAdmin(t)
	platform.signIn(t, ana)
	ownerOfSales := platform.signIn(t, budi)
	if got := admin.open("/api/platform/projects"); strings.TrimSpace(got.body) != "[]" {
		t.Errorf("without a project, the list = %s", got.body)
	}
	before := time.Now().Add(-time.Minute)
	admin.create("sales", "budi@example.test")
	admin.create("marketing", "ana@example.test")
	ownerOfSales.addMember("sales", "ana@example.test", "member")

	got := admin.platformProjects()
	for i, want := range []platformProject{
		{Name: "marketing", DisplayName: "marketing", Owners: []owner{{"ana@example.test", "Ana Wijaya"}}, MemoryQuota: "16 GiB"},
		{Name: "sales", DisplayName: "sales", Owners: []owner{{"budi@example.test", "Budi Santoso"}}, MemoryQuota: "16 GiB"},
	} {
		if len(got) != 2 {
			t.Fatalf("list = %+v", got)
		}
		if got[i].CreatedAt.Before(before) || got[i].CreatedAt.After(time.Now().Add(time.Minute)) {
			t.Errorf("%s was created at %s", want.Name, got[i].CreatedAt)
		}
		got[i].CreatedAt = time.Time{}
		if !reflect.DeepEqual(got[i], want) {
			t.Errorf("project %d = %+v, want %+v", i, got[i], want)
		}
	}
}

func TestProjectNameFollowsItsRules(t *testing.T) {
	_, admin := startWithAdmin(t)
	for name, status := range map[string]int{
		"a":                           201,
		"sales_2":                     201,
		"b" + strings.Repeat("x", 39): 201,
		"b" + strings.Repeat("x", 40): 422,
		"":                            422,
		"2sales":                      422,
		"_sales":                      422,
		"Sales":                       422,
		"sales-eu":                    422,
		"sales eu":                    422,
		"sales/eu":                    422,
		"sales\n":                     422,
		"café":                        422,
	} {
		got := admin.call("POST", "/api/platform/projects", input{"name": name, "ownerEmail": "citra@example.test", "memoryQuota": "16 GiB"}, nil)
		if status == 201 && got.status != 201 {
			t.Errorf("name %q = %d %s", name, got.status, got.body)
		}
		if status == 422 {
			mustBe(t, got, 422, "starts with a letter", "name")
		}
	}
	if got := admin.platformProjects(); len(got) != 3 {
		t.Errorf("%d projects, want 3", len(got))
	}
}

func TestDisplayNameFollowsItsRules(t *testing.T) {
	_, admin := startWithAdmin(t)
	admin.create("sales", "citra@example.test")
	for displayName, status := range map[string]int{
		"é":                            200,
		strings.Repeat("é", 80):        200,
		strings.Repeat("é", 81):        422,
		"":                             422,
		"  ":                           422,
		"two\nlines":                   422,
		"nothing\x00":                  422,
		"  " + strings.Repeat("x", 80): 200,
		"Sales & marketing <b>, 販売 🐙":  200,
	} {
		changed := admin.call("PATCH", "/api/projects/sales", input{"displayName": displayName}, nil)
		if status == 200 && changed.status != 200 {
			t.Errorf("display name %q = %d %s", displayName, changed.status, changed.body)
		}
		if status == 422 {
			mustBe(t, changed, 422, "1 to 80 characters", "displayName")
			// Left out or empty, it is the name when a project is created.
			if displayName != "" {
				created := admin.call("POST", "/api/platform/projects",
					input{"name": "other", "displayName": displayName, "ownerEmail": "citra@example.test", "memoryQuota": "16 GiB"}, nil)
				mustBe(t, created, 422, "1 to 80 characters", "displayName")
			}
		}
	}
}

func TestTakenNameIsRefused(t *testing.T) {
	_, admin := startWithAdmin(t)
	admin.create("sales", "citra@example.test")
	mustBe(t, admin.call("POST", "/api/platform/projects",
		input{"name": "sales", "displayName": "Other", "ownerEmail": "citra@example.test", "memoryQuota": "16 GiB"}, nil),
		409, "another project has this name", "name")
	if got := admin.platformProjects(); len(got) != 1 {
		t.Errorf("%d projects, want 1", len(got))
	}
}

func TestProjectsMayHaveTheSameDisplayName(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	admin.create("sales", "citra@example.test")
	admin.create("marketing", "ana@example.test")
	mustPass(t, admin.call("PATCH", "/api/projects/sales", input{"displayName": "Analytics"}, nil))
	mustPass(t, owner.call("PATCH", "/api/projects/marketing", input{"displayName": "Analytics"}, nil))
	mustPass(t, admin.call("POST", "/api/platform/projects",
		input{"name": "finance", "displayName": "analytics", "ownerEmail": "citra@example.test", "memoryQuota": "16 GiB"}, nil))
	names := []string{}
	for _, project := range admin.platformProjects() {
		names = append(names, project.Name)
	}
	if want := []string{"finance", "marketing", "sales"}; !reflect.DeepEqual(names, want) {
		t.Errorf("projects = %q, want %q", names, want)
	}
}

func TestFirstOwnerMustHaveSignedInOnce(t *testing.T) {
	platform, admin := startWithAdmin(t)
	project := input{"name": "sales", "ownerEmail": "ana@example.test", "memoryQuota": "16 GiB"}
	mustBe(t, admin.call("POST", "/api/platform/projects", project, nil), 422, "sign in once first", "ownerEmail")
	if got := admin.platformProjects(); len(got) != 0 {
		t.Errorf("a refused project stays: %+v", got)
	}
	platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")
}

func TestPlatformAdminAddsAnOwnerToAnyProject(t *testing.T) {
	platform, admin := startWithAdmin(t)
	first := platform.signIn(t, ana)
	colleague := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	admin.create("marketing", "ana@example.test")
	first.addMember("marketing", "budi@example.test", "member")

	for _, project := range []string{"sales", "marketing"} {
		owners := "/api/platform/projects/" + project + "/owners"
		var added owner
		got := admin.call("POST", owners, input{"ownerEmail": "Budi@example.test"}, &added)
		if want := (owner{"budi@example.test", "Budi Santoso"}); got.status != http.StatusCreated || added != want {
			t.Errorf("answer = %d %s", got.status, got.body)
		}
		mustBe(t, admin.call("POST", owners, input{"ownerEmail": "budi@example.test"}, nil), 409, "already an owner", "ownerEmail")
		mustBe(t, admin.call("POST", owners, input{"ownerEmail": "eko@example.test"}, nil), 422, "sign in once first", "ownerEmail")
	}
	for _, project := range colleague.projects() {
		if project.Role != "owner" {
			t.Errorf("role in %s = %s", project.Name, project.Role)
		}
	}
	for _, project := range admin.platformProjects() {
		if len(project.Owners) != 2 {
			t.Errorf("owners of %s = %+v", project.Name, project.Owners)
		}
	}
	mustBe(t, admin.call("POST", "/api/platform/projects/finance/owners", input{"ownerEmail": "ana@example.test"}, nil), 404, "no such project", "")
}

func TestNameOfADeletedProjectCanBeUsedAgain(t *testing.T) {
	platform, admin := startWithAdmin(t)
	before := platform.signIn(t, ana)
	after := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")

	if got := admin.call("DELETE", "/api/platform/projects/sales", nil, nil); got.status != http.StatusNoContent {
		t.Fatalf("answer = %d %s", got.status, got.body)
	}
	mustBe(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil), 404, "no such project", "")
	if got := before.projects(); len(got) != 0 {
		t.Errorf("the owner still has %+v", got)
	}

	admin.create("sales", "budi@example.test")
	mustBe(t, before.open("/api/projects/sales"), 404, "no such project", "")
	if got := after.projects(); len(got) != 1 {
		t.Errorf("the new owner has %+v", got)
	}
}

func TestOnlyPlatformAdminsManageThePlatformsProjects(t *testing.T) {
	platform, admin := startWithAdmin(t)
	user := platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")

	for _, project := range []string{"sales", "nothing"} {
		for _, test := range []struct {
			method, path string
			body         any
		}{
			{"GET", "/api/platform/projects", nil},
			{"POST", "/api/platform/projects", input{"name": project, "ownerEmail": "ana@example.test", "memoryQuota": "16 GiB"}},
			{"POST", "/api/platform/projects/" + project + "/owners", input{"ownerEmail": "ana@example.test"}},
			{"PATCH", "/api/platform/projects/" + project, input{"memoryQuota": "1 GiB"}},
			{"GET", "/api/platform/memory", nil},
			{"DELETE", "/api/platform/projects/" + project, nil},
		} {
			mustBe(t, user.call(test.method, test.path, test.body, nil), 403, "only platform admins", "")
		}
	}
	if user.isPlatformAdmin() || !admin.isPlatformAdmin() {
		t.Error("me says the wrong user is a platform admin")
	}
	if got := admin.platformProjects(); len(got) != 1 || len(got[0].Owners) != 1 {
		t.Errorf("projects = %+v", got)
	}
}

func TestPlatformAdminLosesTheRoleWithTheConfiguration(t *testing.T) {
	platform, admin := startWithAdmin(t)
	if !admin.isPlatformAdmin() {
		t.Fatal("not a platform admin")
	}
	configured := start(t, settings{databaseURL: platform.databaseURL, platformAdmins: []string{"Budi@example.test"}})
	admin.platform = configured
	if admin.isPlatformAdmin() {
		t.Error("still a platform admin, in the same session")
	}
	mustBe(t, admin.open("/api/platform/projects"), 403, "only platform admins", "")
	if !configured.signIn(t, budi).isPlatformAdmin() {
		t.Error("the email in the configuration, in another case, is not a platform admin")
	}
}

func TestProjectDoesNotExistForWhoIsNotAMember(t *testing.T) {
	platform, admin := startWithAdmin(t)
	platform.signIn(t, ana)
	stranger := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")

	for who, browser := range map[string]*browser{"a platform admin": admin, "another user": stranger} {
		if got := browser.projects(); len(got) != 0 {
			t.Errorf("%s has %+v", who, got)
		}
		for _, method := range []string{"GET", "PATCH"} {
			body := input{"displayName": "Mine"}
			hidden := browser.call(method, "/api/projects/sales", body, nil)
			missing := browser.call(method, "/api/projects/nothing", body, nil)
			mustBe(t, hidden, 404, "no such project", "")
			if hidden.status != missing.status || hidden.body != missing.body {
				t.Errorf("%s can tell a hidden project from none: %s, %s", who, hidden.body, missing.body)
			}
		}
	}
}

func TestPlatformAdminWorksInAProjectByTheirRoleThere(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")
	owner.addMember("sales", "citra@example.test", "member")

	if got := admin.projects(); len(got) != 1 || got[0].Role != "member" {
		t.Errorf("projects = %+v", got)
	}
	mustBe(t, admin.call("PATCH", "/api/projects/sales", input{"displayName": "Mine"}, nil), 403, "only owners", "")
}

func TestMembersReadAProjectAndOwnersChangeItsDisplayName(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	member := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	owner.addMember("sales", "budi@example.test", "member")

	mustBe(t, member.call("PATCH", "/api/projects/sales", input{"displayName": "Budi's"}, nil), 403, "only owners", "")
	var changed projectOfUser
	got := owner.call("PATCH", "/api/projects/sales", input{"displayName": "Sales analytics"}, &changed)
	if want := (projectOfUser{"sales", "Sales analytics", "owner"}); got.status != http.StatusOK || changed != want {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	var read projectOfUser
	got = member.call("GET", "/api/projects/sales", nil, &read)
	if want := (projectOfUser{"sales", "Sales analytics", "member"}); got.status != http.StatusOK || read != want {
		t.Errorf("the member reads %d %s", got.status, got.body)
	}
}

func TestProjectNameIsFixed(t *testing.T) {
	_, admin := startWithAdmin(t)
	admin.create("sales", "citra@example.test")
	if got := admin.call("PATCH", "/api/projects/sales", input{"name": "other", "displayName": "Other"}, nil); got.status != 422 {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	if got := admin.projects(); len(got) != 1 || got[0] != (projectOfUser{"sales", "sales", "owner"}) {
		t.Errorf("projects = %+v", got)
	}
}

func TestOneOfManyProjectsCreatedAtOnceGetsTheName(t *testing.T) {
	_, admin := startWithAdmin(t)
	statuses := make([]int, 5)
	var requests sync.WaitGroup
	for i := range statuses {
		requests.Go(func() {
			statuses[i] = admin.call("POST", "/api/platform/projects", input{"name": "sales", "ownerEmail": "citra@example.test", "memoryQuota": "16 GiB"}, nil).status
		})
	}
	requests.Wait()
	created := 0
	for _, status := range statuses {
		switch status {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Errorf("status = %d", status)
		}
	}
	if created != 1 {
		t.Errorf("created %d times: %v", created, statuses)
	}
}
