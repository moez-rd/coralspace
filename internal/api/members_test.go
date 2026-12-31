package api_test

import (
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

var eko = claims{"sub": "5", "email": "eko@example.test", "email_verified": true, "name": "Eko Prasetyo"}

type member struct {
	ID, Email, Name, Role string
	AddedAt               time.Time
}

func (b *browser) members(project string) []member {
	b.t.Helper()
	var members []member
	if got := b.call("GET", "/api/projects/"+project+"/members", nil, &members); got.status != http.StatusOK {
		b.t.Fatalf("list the members of %s = %d %s", project, got.status, got.body)
	}
	return members
}

func (b *browser) roles(project string) map[string]string {
	b.t.Helper()
	roles := map[string]string{}
	for _, member := range b.members(project) {
		roles[member.Name] = member.Role
	}
	return roles
}

func (b *browser) addMember(project, email, role string) member {
	b.t.Helper()
	var added member
	got := b.call("POST", "/api/projects/"+project+"/members", input{"email": email, "role": role}, &added)
	if got.status != http.StatusCreated {
		b.t.Fatalf("add %s to %s = %d %s", email, project, got.status, got.body)
	}
	return added
}

func (b *browser) changeRole(project, user, role string) page {
	b.t.Helper()
	return b.call("PATCH", "/api/projects/"+project+"/members/"+user, input{"role": role}, nil)
}

func (b *browser) removeMember(project, user string) page {
	b.t.Helper()
	return b.call("DELETE", "/api/projects/"+project+"/members/"+user, nil, nil)
}

func TestOwnerAddsAMemberByEmail(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")

	for _, test := range []struct {
		user claims
		role string
	}{{budi, "member"}, {eko, "owner"}} {
		email := test.user["email"].(string)
		mustBe(t, owner.call("POST", "/api/projects/sales/members", input{"email": email, "role": test.role}, nil),
			422, "sign in once first", "email")
		colleague := platform.signIn(t, test.user)

		before := time.Now().Add(-time.Minute)
		added := owner.addMember("sales", email, test.role)
		if want := colleague.mustBeSignedIn(); added.ID != want.ID || added.Email != want.Email || added.Name != want.Name || added.Role != test.role {
			t.Errorf("added %+v, want %+v as %s", added, want, test.role)
		}
		if added.AddedAt.Before(before) || added.AddedAt.After(time.Now().Add(time.Minute)) {
			t.Errorf("%s was added at %s", email, added.AddedAt)
		}
		if !slices.Contains(owner.members("sales"), added) {
			t.Errorf("members = %+v, want %+v among them", owner.members("sales"), added)
		}
		if got := colleague.projects(); len(got) != 1 || got[0] != (projectOfUser{"sales", "sales", test.role}) {
			t.Errorf("projects of %s = %+v", email, got)
		}
	}
}

func TestMemberIsNotAddedTwice(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	owner.addMember("sales", "BUDI@example.test", "member")

	for _, email := range []string{"budi@example.test", "ana@example.test"} {
		for _, role := range []string{"member", "owner"} {
			mustBe(t, owner.call("POST", "/api/projects/sales/members", input{"email": email, "role": role}, nil),
				409, "already a member", "email")
		}
	}
	if got := owner.roles("sales"); len(got) != 2 || got["Ana Wijaya"] != "owner" || got["Budi Santoso"] != "member" {
		t.Errorf("roles = %v", got)
	}
}

func TestRoleIsOwnerOrMember(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	platform.signIn(t, budi)
	platform.signIn(t, eko)
	admin.create("sales", "ana@example.test")
	added := owner.addMember("sales", "budi@example.test", "member")

	for _, role := range []any{"admin", "Owner", "", nil} {
		if got := owner.call("POST", "/api/projects/sales/members", input{"email": "eko@example.test", "role": role}, nil); got.status != 422 {
			t.Errorf("add as %v = %d %s", role, got.status, got.body)
		}
		if got := owner.call("PATCH", "/api/projects/sales/members/"+added.ID, input{"role": role}, nil); got.status != 422 {
			t.Errorf("change to %v = %d %s", role, got.status, got.body)
		}
	}
	if got := owner.roles("sales"); len(got) != 2 || got["Budi Santoso"] != "member" {
		t.Errorf("roles = %v", got)
	}
}

func TestChangedRoleCountsAtTheNextRequest(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	colleague := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	added := owner.addMember("sales", "budi@example.test", "member")

	for _, role := range []string{"owner", "owner", "member", "member"} {
		var changed member
		got := owner.call("PATCH", "/api/projects/sales/members/"+added.ID, input{"role": role}, &changed)
		added.Role = role
		if got.status != http.StatusOK || changed != added {
			t.Errorf("change to %s = %d %s, want %+v", role, got.status, got.body, added)
		}
		if got := colleague.projects(); len(got) != 1 || got[0].Role != role {
			t.Errorf("projects = %+v, want the role %s", got, role)
		}
		rename := colleague.call("PATCH", "/api/projects/sales", input{"displayName": "Sales"}, nil)
		if want := map[string]int{"owner": 200, "member": 403}[role]; rename.status != want {
			t.Errorf("as %s, a change of the project = %d, want %d", role, rename.status, want)
		}
	}
}

func TestRemovedMemberLosesTheProjectAtTheNextRequest(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	admin.create("sales", "ana@example.test")

	for _, test := range []struct {
		user claims
		role string
	}{{budi, "member"}, {eko, "owner"}} {
		colleague := platform.signIn(t, test.user)
		added := owner.addMember("sales", test.user["email"].(string), test.role)
		if got := colleague.open("/api/projects/sales"); got.status != http.StatusOK {
			t.Fatalf("as %s, the project = %d %s", test.role, got.status, got.body)
		}

		if got := owner.removeMember("sales", added.ID); got.status != http.StatusNoContent {
			t.Fatalf("remove the %s = %d %s", test.role, got.status, got.body)
		}
		for _, path := range []string{"/api/projects/sales", "/api/projects/sales/members"} {
			mustBe(t, colleague.open(path), 404, "no such project", "")
		}
		if got := colleague.projects(); len(got) != 0 {
			t.Errorf("the removed %s still has %+v", test.role, got)
		}
		mustBe(t, owner.removeMember("sales", added.ID), 404, "not a member", "")
	}
	if got := owner.roles("sales"); len(got) != 1 || got["Ana Wijaya"] != "owner" {
		t.Errorf("roles = %v", got)
	}
	owner.addMember("sales", "budi@example.test", "member")
}

func TestProjectKeepsItsLastOwner(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	admin.create("marketing", "ana@example.test")
	colleague := owner.addMember("sales", "budi@example.test", "member")
	owner.addMember("marketing", "budi@example.test", "owner")
	self := owner.mustBeSignedIn().ID

	mustBe(t, owner.removeMember("sales", self), 409, "last owner", "")
	mustBe(t, owner.changeRole("sales", self, "member"), 409, "last owner", "")
	if got := owner.roles("sales"); len(got) != 2 || got["Ana Wijaya"] != "owner" {
		t.Errorf("roles = %v", got)
	}

	if got := owner.changeRole("sales", colleague.ID, "owner"); got.status != http.StatusOK {
		t.Fatalf("make a second owner = %d %s", got.status, got.body)
	}
	if got := owner.removeMember("sales", self); got.status != http.StatusNoContent {
		t.Errorf("an owner leaves the other = %d %s", got.status, got.body)
	}
}

func TestOwnersWhoChangeEachOtherAtOnceLeaveOne(t *testing.T) {
	platform, admin := startWithAdmin(t)
	first, second := platform.signIn(t, ana), platform.signIn(t, budi)
	firstID, secondID := first.mustBeSignedIn().ID, second.mustBeSignedIn().ID

	for name, test := range map[string]struct {
		change func(by *browser, project, user string) page
		// Which owner each of the two changes.
		ofFirst, ofSecond string
		// Of the one who comes second.
		refused int
	}{
		"remove_each_other": {(*browser).removeMember, secondID, firstID, http.StatusNotFound},
		"demote_each_other": {demote, secondID, firstID, http.StatusForbidden},
		"both_leave":        {(*browser).removeMember, firstID, secondID, http.StatusConflict},
		"both_step_down":    {demote, firstID, secondID, http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			// One try can pass by luck.
			for i := range 15 {
				project := fmt.Sprintf("%s_%d", name, i)
				admin.create(project, "ana@example.test")
				first.addMember(project, "budi@example.test", "owner")

				var statuses [2]int
				var requests sync.WaitGroup
				requests.Go(func() { statuses[0] = test.change(first, project, test.ofFirst).status })
				requests.Go(func() { statuses[1] = test.change(second, project, test.ofSecond).status })
				requests.Wait()

				if done, refused := min(statuses[0], statuses[1]), max(statuses[0], statuses[1]); done >= 300 || refused != test.refused {
					t.Errorf("answers = %v, want one done and one %d", statuses, test.refused)
				}
				for _, listed := range admin.platformProjects() {
					if listed.Name == project && len(listed.Owners) != 1 {
						t.Fatalf("%d owners are left", len(listed.Owners))
					}
				}
			}
		})
	}
}

func demote(by *browser, project, user string) page { return by.changeRole(project, user, "member") }

func TestMembersListTheMembersAndOnlyOwnersChangeThem(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	reader := platform.signIn(t, budi)
	platform.signIn(t, eko)
	admin.create("sales", "ana@example.test")
	self := owner.addMember("sales", "budi@example.test", "member")

	seen := reader.members("sales")
	if len(seen) != 2 || seen[0].Name != "Ana Wijaya" || seen[1] != self {
		t.Errorf("a member sees %+v", seen)
	}
	mustBe(t, reader.call("POST", "/api/projects/sales/members", input{"email": "eko@example.test", "role": "member"}, nil),
		403, "only owners", "")
	for _, user := range []member{seen[0], self} {
		mustBe(t, reader.changeRole("sales", user.ID, "owner"), 403, "only owners", "")
		mustBe(t, reader.removeMember("sales", user.ID), 403, "only owners", "")
	}
	if got := owner.members("sales"); !slices.Equal(got, seen) {
		t.Errorf("members = %+v, want %+v", got, seen)
	}
}

func TestMembersAreHiddenFromWhoIsNotAMember(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	stranger := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	user := owner.mustBeSignedIn().ID

	for who, browser := range map[string]*browser{"a platform admin": admin, "another user": stranger} {
		for _, test := range []struct {
			method, path string
			body         any
		}{
			{"GET", "", nil},
			{"POST", "", input{"email": "budi@example.test", "role": "owner"}},
			{"POST", "", input{"email": "nobody@example.test", "role": "owner"}},
			{"PATCH", "/" + user, input{"role": "member"}},
			{"DELETE", "/" + user, nil},
		} {
			hidden := browser.call(test.method, "/api/projects/sales/members"+test.path, test.body, nil)
			missing := browser.call(test.method, "/api/projects/nothing/members"+test.path, test.body, nil)
			mustBe(t, hidden, 404, "no such project", "")
			if hidden.status != missing.status || hidden.body != missing.body {
				t.Errorf("%s can tell a hidden project from none: %s, %s", who, hidden.body, missing.body)
			}
		}
	}
	if got := owner.roles("sales"); len(got) != 1 {
		t.Errorf("roles = %v", got)
	}
}

func TestOwnerSeesAndChangesOnlyMembersOfTheirProject(t *testing.T) {
	platform, admin := startWithAdmin(t)
	owner := platform.signIn(t, ana)
	other := platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	admin.create("marketing", "budi@example.test")
	user := other.mustBeSignedIn().ID

	if got := owner.roles("sales"); len(got) != 1 || got["Ana Wijaya"] != "owner" {
		t.Errorf("roles = %v", got)
	}
	mustBe(t, owner.changeRole("sales", user, "member"), 404, "not a member", "")
	mustBe(t, owner.removeMember("sales", user), 404, "not a member", "")
	if got := other.roles("marketing"); got["Budi Santoso"] != "owner" {
		t.Errorf("roles = %v", got)
	}
	if got := owner.removeMember("sales", "budi"); got.status != 422 {
		t.Errorf("without a user's id = %d %s", got.status, got.body)
	}
}
