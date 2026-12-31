package access_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/dbtest"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

type project struct {
	t        *testing.T
	database *db.DB
	id       uuid.UUID
	owner    access.User
}

func newDatabase(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	return database
}

func newUser(t *testing.T, database *db.DB, name string) access.User {
	t.Helper()
	email := name + "@example.test"
	id, err := database.SignInUser(t.Context(), sqlc.SignInUserParams{Issuer: "test", Subject: name, Email: email, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return access.User{ID: id, Email: email, Name: name}
}

func newProject(t *testing.T, database *db.DB, name string, owner access.User) project {
	t.Helper()
	created, err := database.CreateProject(t.Context(), sqlc.CreateProjectParams{Name: name, DisplayName: name, CreatedBy: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := access.MakeOwner(t.Context(), database.Queries, created.ID, owner); err != nil {
		t.Fatal(err)
	}
	return project{t, database, created.ID, owner}
}

func (p project) addMember(user access.User) {
	p.t.Helper()
	if _, err := access.AddMember(p.t.Context(), p.database.Queries, p.id, user.Email, access.Member); err != nil {
		p.t.Fatal(err)
	}
}

func asPrincipal(user access.User) access.Principal {
	return access.Principal{Kind: access.UserPrincipal, ID: user.ID}
}

func object(name string) access.Object {
	names := append(strings.Split(name, "."), "", "")
	return access.Object{Catalog: names[0], Namespace: names[1], Table: names[2]}
}

// Each grant is a level and a name, such as "read lake.raw".
func (p project) give(to access.User, grants ...string) {
	p.t.Helper()
	for _, grant := range grants {
		level, on, _ := strings.Cut(grant, " ")
		_, err := access.GiveGrant(p.t.Context(), p.database.Queries, p.id, p.owner, asPrincipal(to), object(on), access.Level(level))
		if err != nil {
			p.t.Fatalf("give %s: %v", grant, err)
		}
	}
}

func (p project) reach(user access.User, role access.Role) access.Reach {
	p.t.Helper()
	reach, err := access.ReachOf(p.t.Context(), p.database.Queries, p.id, asPrincipal(user), role)
	if err != nil {
		p.t.Fatal(err)
	}
	return reach
}

// What the principal may do with each object: "change", "read", or "nothing" when the object is hidden.
func may(t *testing.T, reach access.Reach, on string) string {
	t.Helper()
	read, write := reach.Check(access.Read, object(on)), reach.Check(access.Write, object(on))
	switch {
	case read == access.Allowed && write == access.Allowed:
		return "change"
	case read == access.Allowed && write == access.Forbidden:
		return "read"
	case read == access.Hidden && write == access.Hidden:
		return "nothing"
	}
	t.Fatalf("on %s, read = %d and write = %d", on, read, write)
	return ""
}

func TestMemberReachesWhatTheirGrantsGive(t *testing.T) {
	database := newDatabase(t)
	owner, member := newUser(t, database, "ana"), newUser(t, database, "budi")

	objects := []string{"lake", "lake.raw", "lake.raw.orders", "lake.raw.customers", "lake.marts", "lake.marts.orders", "archive", "archive.raw", "archive.raw.orders"}
	for i, test := range []struct {
		grants string
		// Of the objects above, in their order. A dot is nothing.
		want string
	}{
		{"", ". . .  . . .  . . ."},
		{"read lake", "read read read  read read read  . . ."},
		{"write lake", "change change change  change change change  . . ."},
		{"read lake.raw", "read read read  read . .  . . ."},
		{"write lake.raw", "read change change  change . .  . . ."},
		{"read lake.raw.orders", "read read read  . . .  . . ."},
		{"write lake.raw.orders", "read read change  . . .  . . ."},
		{"read archive.raw", ". . .  . . .  read read read"},

		// The widest level counts, whichever object gives it.
		{"read lake, write lake.raw", "read change change  change read read  . . ."},
		{"write lake, read lake.raw", "change change change  change change change  . . ."},
		{"read lake.raw, write lake.raw.orders", "read read change  read . .  . . ."},
		{"write lake.raw, read lake.raw.orders", "read change change  change . .  . . ."},
		{"write lake.raw.orders, read lake.marts.orders", "read read change  . read read  . . ."},

		// A name that only begins alike is another object.
		{"write lak, write lake2, write lake_raw", ". . .  . . .  . . ."},
		{"write lake.ra, write lake.raw2", "read . .  . . .  . . ."},
		{"write lake.raw.order, write lake.raw.orders2", "read read .  . . .  . . ."},
	} {
		t.Run(test.grants, func(t *testing.T) {
			in := newProject(t, database, fmt.Sprintf("p%d", i), owner)
			in.addMember(member)
			if test.grants != "" {
				in.give(member, strings.Split(test.grants, ", ")...)
			}
			reach := in.reach(member, access.Member)
			for i, want := range strings.Fields(test.want) {
				if want == "." {
					want = "nothing"
				}
				if got := may(t, reach, objects[i]); got != want {
					t.Errorf("on %s: %s, want %s", objects[i], got, want)
				}
			}
		})
	}
}

func TestOwnerReachesEverythingWithoutAGrant(t *testing.T) {
	database := newDatabase(t)
	owner := newUser(t, database, "ana")
	reach := newProject(t, database, "sales", owner).reach(owner, access.Owner)
	for _, on := range []string{"lake", "lake.raw", "lake.raw.orders"} {
		if got := may(t, reach, on); got != "change" {
			t.Errorf("on %s: %s", on, got)
		}
	}
}

func TestGrantCountsForItsPrincipalInItsProjectOnly(t *testing.T) {
	database := newDatabase(t)
	owner, member, colleague := newUser(t, database, "ana"), newUser(t, database, "budi"), newUser(t, database, "eko")
	sales, marketing := newProject(t, database, "sales", owner), newProject(t, database, "marketing", owner)
	for _, in := range []project{sales, marketing} {
		in.addMember(member)
		in.addMember(colleague)
	}
	sales.give(member, "write lake")

	if got := may(t, sales.reach(member, access.Member), "lake"); got != "change" {
		t.Errorf("the member may %s", got)
	}
	if got := may(t, sales.reach(colleague, access.Member), "lake"); got != "nothing" {
		t.Errorf("another member may %s", got)
	}
	if got := may(t, marketing.reach(member, access.Member), "lake"); got != "nothing" {
		t.Errorf("in another project the member may %s", got)
	}
}

func TestListLeavesOutWhatThePrincipalMayNotRead(t *testing.T) {
	database := newDatabase(t)
	owner, member := newUser(t, database, "ana"), newUser(t, database, "budi")
	in := newProject(t, database, "sales", owner)
	in.addMember(member)
	in.give(member, "read lake.raw", "write archive.old.orders")

	all := []string{"archive", "archive.new", "archive.old", "lake", "lake.marts", "lake.raw", "lake.raw.orders", "other"}
	if got := access.Readable(in.reach(owner, access.Owner), all, object); !slices.Equal(got, all) {
		t.Errorf("the owner lists %q", got)
	}
	want := []string{"archive", "archive.old", "lake", "lake.raw", "lake.raw.orders"}
	if got := access.Readable(in.reach(member, access.Member), all, object); !slices.Equal(got, want) {
		t.Errorf("the member lists %q, want %q", got, want)
	}
}
