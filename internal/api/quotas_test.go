package api_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

func (b *browser) trySetQuota(project, quota string) page {
	b.t.Helper()
	return b.call("PATCH", "/api/platform/projects/"+project, input{"memoryQuota": quota}, nil)
}

func (b *browser) setQuota(project, quota string) {
	b.t.Helper()
	mustPass(b.t, b.trySetQuota(project, quota))
}

func (b *browser) mustRead(path, want string) {
	b.t.Helper()
	if got := strings.TrimSpace(b.open(path).body); got != want {
		b.t.Errorf("%s = %s, want %s", path, got, want)
	}
}

func (b *browser) mustUse(inUse, quota string) {
	b.t.Helper()
	b.mustRead("/api/projects/sales/memory", fmt.Sprintf(`{"quota":%q,"inUse":%q}`, quota, inUse))
}

// "memory", "run 3", or nothing.
func (b *browser) mustWaitFor(number int64, want string) {
	b.t.Helper()
	run := b.run(number)
	got := ""
	if wait := run.WaitsFor; wait != nil {
		got = strings.TrimSuffix(fmt.Sprintf("%s %d", wait.For, wait.Run), " 0")
	}
	if got != want {
		b.t.Errorf("run %d of %s, %s, waits for %q, want %q", number, run.Target.Name, run.State, got, want)
	}
}

// Runs an ingestion of this name that takes this much memory.
func (c targeting) runWith(name, memory string) projectRun {
	c.t().Helper()
	c.owner.saveTarget("POST", ingestions, anIngestion(input{"name": name, "memory": memory}))
	return c.runNow(c.owner, name)
}

// The project marketing, with the ingestion orders.
func (c targeting) addMarketing() (runs string) {
	c.t().Helper()
	c.signIn(c.t(), citra).create("marketing", "ana@example.test")
	c.owner.createCatalog("marketing", "lake")
	c.owner.createAccount("marketing", "loader")
	const marketing = "/api/projects/marketing"
	mustPass(c.t(), c.owner.call("POST", marketing+"/connections", input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password}, nil))
	c.owner.saveTarget("POST", marketing+"/ingestions", anIngestion(nil))
	return marketing + "/ingestions/orders/runs"
}

func TestPlatformAdminGivesMemoryUpToTheTotal(t *testing.T) {
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, totalMemory: 20 * 1024})
	admin := platform.signIn(t, citra)
	left := func(total, given, left string) {
		t.Helper()
		admin.mustRead("/api/platform/memory", fmt.Sprintf(`{"total":%q,"given":%q,"left":%q}`, total, given, left))
	}
	left("20 GiB", "0 GiB", "20 GiB")
	admin.create("sales", "citra@example.test")
	left("20 GiB", "16 GiB", "4 GiB")

	marketing := input{"name": "marketing", "ownerEmail": "citra@example.test", "memoryQuota": "5 GiB"}
	mustBe(t, admin.call("POST", "/api/platform/projects", marketing, nil), 422, "only 4 GiB of the platform's 20 GiB is left to give", "memoryQuota")
	marketing["memoryQuota"] = "0"
	mustPass(t, admin.call("POST", "/api/platform/projects", marketing, nil))
	mustBe(t, admin.trySetQuota("marketing", "4097 MiB"), 422, "only 4 GiB", "memoryQuota")
	admin.setQuota("marketing", "4 GiB")
	left("20 GiB", "20 GiB", "0 GiB")
	mustBe(t, admin.trySetQuota("marketing", "5 GiB"), 422, "only 0 GiB of the platform's 20 GiB is left to give, so this quota can be 4 GiB at most", "memoryQuota")
	admin.setQuota("marketing", "4 GiB")
	admin.setQuota("sales", "512 MiB")
	left("20 GiB", "4608 MiB", "15872 MiB")
	quotas := []string{}
	for _, project := range admin.platformProjects() {
		quotas = append(quotas, project.Name+" "+project.MemoryQuota)
	}
	if want := []string{"marketing 4 GiB", "sales 512 MiB"}; !slices.Equal(quotas, want) {
		t.Errorf("quotas = %q, want %q", quotas, want)
	}

	mustPass(t, admin.call("DELETE", "/api/platform/projects/marketing", nil, nil))
	left("20 GiB", "512 MiB", "19968 MiB")
	mustBe(t, admin.trySetQuota("marketing", "1 GiB"), 404, "no such project", "")
	for _, wrong := range []string{"", "2", "-1 GiB", "2 GB", "much"} {
		mustBe(t, admin.trySetQuota("sales", wrong), 422, "no amount of memory", "memoryQuota")
	}
}

func TestQuotasGivenAtOnceStayWithinTheTotal(t *testing.T) {
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, totalMemory: 8 * 1024})
	admin := platform.signIn(t, citra)
	quotas := map[string]string{}
	for i := range 4 {
		name := fmt.Sprintf("old_%d", i)
		mustPass(t, admin.call("POST", "/api/platform/projects", input{"name": name, "ownerEmail": "citra@example.test", "memoryQuota": "0"}, nil))
		quotas[name] = "PATCH"
		quotas[fmt.Sprintf("new_%d", i)] = "POST"
	}
	var mu sync.Mutex
	var requests sync.WaitGroup
	given := 0
	for name, method := range quotas {
		requests.Go(func() {
			var got page
			if method == "PATCH" {
				got = admin.trySetQuota(name, "3 GiB")
			} else {
				got = admin.call("POST", "/api/platform/projects", input{"name": name, "ownerEmail": "citra@example.test", "memoryQuota": "3 GiB"}, nil)
			}
			mu.Lock()
			defer mu.Unlock()
			if got.status < 300 {
				given++
			} else if got.status != http.StatusUnprocessableEntity {
				t.Errorf("%s %s = %d %s", method, name, got.status, got.body)
			}
		})
	}
	requests.Wait()
	if given != 2 {
		t.Errorf("of 8 GiB, 3 GiB were given %d times", given)
	}
	admin.mustRead("/api/platform/memory", `{"total":"8 GiB","given":"6 GiB","left":"2 GiB"}`)
}

func TestNoQuotaGrowsWhileMoreIsGivenThanThereIs(t *testing.T) {
	before, admin := startWithAdmin(t)
	admin.create("sales", "citra@example.test")
	admin.create("marketing", "citra@example.test")
	lowered := start(t, settings{databaseURL: before.databaseURL, platformAdmins: []string{"citra@example.test"}, totalMemory: 20 * 1024})
	admin = lowered.signIn(t, citra)
	admin.mustRead("/api/platform/memory", `{"total":"20 GiB","given":"32 GiB","left":"0 GiB","over":"12 GiB"}`)
	mustBe(t, admin.trySetQuota("sales", "17 GiB"), 422, "no quota can grow: the projects have 32 GiB together, and the platform has only 20 GiB for runs", "memoryQuota")
	finance := input{"name": "finance", "ownerEmail": "citra@example.test", "memoryQuota": "1 GiB"}
	mustBe(t, admin.call("POST", "/api/platform/projects", finance, nil), 422, "no quota can grow", "memoryQuota")
	finance["memoryQuota"] = "0 GiB"
	mustPass(t, admin.call("POST", "/api/platform/projects", finance, nil))
	admin.setQuota("sales", "10 GiB")
	admin.setQuota("marketing", "8 GiB")
	admin.setQuota("sales", "12 GiB")
	admin.mustRead("/api/platform/memory", `{"total":"20 GiB","given":"20 GiB","left":"0 GiB"}`)
}

func TestMembersSeeTheMemoryOfTheirProject(t *testing.T) {
	c := startTargeting(t)
	admin := c.signIn(t, citra)
	c.addMarketing()
	c.member.mustUse("0 GiB", "16 GiB")
	c.runWith("orders", "3 GiB")
	c.runWith("customers", "512 MiB")
	c.member.mustUse("0 GiB", "16 GiB")
	one := c.launcher(t, "one")
	orders := one.claim()
	one.claim()
	c.member.mustUse("3584 MiB", "16 GiB")
	c.owner.mustRead("/api/projects/marketing/memory", `{"quota":"16 GiB","inUse":"0 GiB"}`)
	for _, project := range []string{"marketing", "nothing"} {
		mustBe(t, c.member.open("/api/projects/"+project+"/memory"), 404, "no such project", "")
	}
	mustBe(t, admin.open("/api/projects/sales/memory"), 404, "no such project", "")

	c.owner.getRun("POST", orders.path()+"/cancel")
	c.member.mustUse("3584 MiB", "16 GiB")
	one.finish(orders.ID, 143, "cancel")
	c.member.mustUse("512 MiB", "16 GiB")
}

func TestRunsStartOnceTheyFitInTheQuota(t *testing.T) {
	c := startTargeting(t)
	c.signIn(t, citra).setQuota("sales", "4 GiB")
	one := c.launcher(t, "one")
	first, large := c.runWith("first", "2 GiB"), c.runWith("large", "3 GiB")
	small := c.runWith("small", "1 GiB")
	c.member.mustWaitFor(first.Number, "")
	c.member.mustWaitFor(large.Number, "memory")
	held := one.claim()
	// The small one would fit. It waits, or the large one never started.
	one.mustWait(plenty)
	c.member.mustWaitFor(held.number(), "")
	c.member.mustWaitFor(large.Number, "memory")
	c.member.mustWaitFor(small.Number, "memory")

	c.owner.getRun("POST", held.path()+"/cancel")
	one.mustWait(plenty, held.ID)
	two := c.launcher(t, "two")
	got := make(chan claimed)
	go func() { got <- two.claim() }()
	one.finish(held.ID, 143, "cancel")
	if next := <-got; next.number() != large.Number {
		t.Errorf("claimed run %d, want the large one, %d", next.number(), large.Number)
	}
	if next := two.claim(); next.number() != small.Number {
		t.Errorf("claimed run %d, want the small one, %d", next.number(), small.Number)
	}
	c.member.mustUse("4 GiB", "4 GiB")
}

func TestHigherQuotaLetsAWaitingRunStart(t *testing.T) {
	c := startTargeting(t)
	admin := c.signIn(t, citra)
	admin.setQuota("sales", "2 GiB")
	one := c.launcher(t, "one")
	c.runNow(c.owner, "orders")
	one.claim()
	second := c.runNow(c.owner, "customers")
	one.mustWait(plenty)
	got := make(chan claimed)
	go func() { got <- one.claim() }()
	admin.setQuota("sales", "4 GiB")
	if next := <-got; next.number() != second.Number {
		t.Errorf("claimed run %d, want %d", next.number(), second.Number)
	}
}

func TestFullProjectDoesNotHoldUpAnother(t *testing.T) {
	c := startTargeting(t)
	runOfMarketing := c.addMarketing()
	c.signIn(t, citra).setQuota("sales", "2 GiB")
	for i := range 5 {
		c.runNow(c.owner, fmt.Sprintf("orders_%d", i))
	}
	one := c.launcher(t, "one")
	one.claim()
	c.owner.getRun("POST", runOfMarketing)
	if got := one.claim(); got.Spec["project"].(map[string]any)["name"] != "marketing" {
		t.Errorf("claimed a run of %v", got.Spec["project"])
	}
	one.mustWait(plenty)
}

func TestProjectThatIsBeingChangedDoesNotHoldUpAnother(t *testing.T) {
	c := startTargeting(t)
	runOfMarketing := c.addMarketing()
	err := c.database.Tx(t.Context(), func(queries *sqlc.Queries) error {
		if err := queries.LockProject(t.Context(), "sales"); err != nil {
			return err
		}
		c.owner.getRun("POST", runOfMarketing)
		if c.launcher(t, "one").claimSoon() == nil {
			t.Error("the run of marketing waits for the change of sales")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOneRunOfATargetAtATime(t *testing.T) {
	c := startTargeting(t)
	first, second, third := c.runNow(c.owner, "orders"), c.runNow(c.owner, "orders"), c.runNow(c.owner, "orders")
	other := c.runNow(c.owner, "customers")
	one, two := c.launcher(t, "one"), c.launcher(t, "two")
	held := one.claim()
	if next := two.claim(); held.number() != first.Number || next.number() != other.Number {
		t.Errorf("claimed runs %d and %d, want %d and %d", held.number(), next.number(), first.Number, other.Number)
	}
	two.mustWait(plenty)
	c.member.mustWaitFor(second.Number, fmt.Sprintf("run %d", first.Number))
	c.member.mustWaitFor(third.Number, fmt.Sprintf("run %d", second.Number))

	c.owner.getRun("POST", second.path()+"/cancel")
	c.member.mustWaitFor(third.Number, fmt.Sprintf("run %d", first.Number))
	one.finish(held.ID, 1, "")
	c.member.mustWaitFor(third.Number, "")
	if next := two.claim(); next.number() != third.Number {
		t.Errorf("claimed run %d, want %d", next.number(), third.Number)
	}
}

func TestListOfRunsSaysWhatTheyWaitFor(t *testing.T) {
	c := startTargeting(t)
	c.signIn(t, citra).setQuota("sales", "2 GiB")
	c.runNow(c.owner, "orders")
	c.runNow(c.owner, "orders")
	c.runNow(c.owner, "customers")
	c.launcher(t, "one").claim()
	for path, want := range map[string][]string{
		runsOfSales: {"memory 0", "run 1", ""}, runsOfSales + "?limit=1": {"memory 0"}, ingestions + "/orders/runs": {"run 1", ""},
	} {
		var listed []projectRun
		mustPass(t, c.member.call("GET", path, nil, &listed))
		got := make([]string, len(listed))
		for i, run := range listed {
			if run.WaitsFor != nil {
				got[i] = fmt.Sprint(run.WaitsFor.For, " ", run.WaitsFor.Run)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: wait for %q, want %q", path, got, want)
		}
	}
	live := c.member.follow(3, "")
	live.until(func() bool { return live.Run != nil && live.Run.WaitsFor != nil && live.Run.WaitsFor.For == "memory" })
	c.signIn(t, citra).setQuota("sales", "4 GiB")
	live.until(func() bool { return live.Run.State == "queued" && live.Run.WaitsFor == nil })
}

func TestTargetThatTakesMoreThanTheQuotaIsRefused(t *testing.T) {
	c := startTargeting(t)
	admin := c.signIn(t, citra)
	admin.setQuota("sales", "2 GiB")
	save := func(method, path string, changes input) page {
		return c.owner.call(method, path, anIngestion(changes), nil)
	}
	mustBe(t, save("POST", ingestions, input{"memory": "3 GiB"}), 422, "a run takes 3 GiB, and the memory quota of the project is 2 GiB", "memory")
	mustPass(t, save("POST", ingestions, nil))
	mustBe(t, save("PUT", ingestions+"/orders", input{"memory": "2049 MiB"}), 422, "2049 MiB, and the memory quota of the project is 2 GiB", "memory")
	run := c.runNow(c.member, "orders")

	admin.setQuota("sales", "1 GiB")
	const over = "orders cannot run with its memory: a run takes 2 GiB, and the memory quota of the project is 1 GiB"
	mustBe(t, c.member.call("POST", ingestions+"/orders/runs", nil, nil), 422, over, "")
	mustBe(t, c.member.call("POST", run.path()+"/again", nil, nil), 422, over, "")
	// The tool's own memory.
	mustBe(t, save("POST", ingestions, input{"name": "customers"}), 422, "a run takes 2 GiB", "memory")
	mustPass(t, save("PUT", ingestions+"/orders", input{"memory": "1 GiB"}))

	admin.setQuota("sales", "0")
	mustBe(t, c.member.call("POST", ingestions+"/orders/runs", nil, nil), 422, "ask a platform admin", "")
	mustBe(t, save("POST", ingestions, input{"name": "customers", "memory": "1 MiB"}), 422, "ask a platform admin", "memory")
}

func TestLowerQuotaStopsNoRunningRun(t *testing.T) {
	c := startTargeting(t)
	admin := c.signIn(t, citra)
	c.runWith("first", "3 GiB")
	one := c.launcher(t, "one")
	held := one.claim()
	large, small := c.runWith("large", "2 GiB"), c.runWith("small", "1 GiB")
	followed := c.member.follow(large.Number, "")
	admin.setQuota("sales", "1 GiB")
	if run := c.member.run(held.number()); run.State != "running" {
		t.Errorf("the running run = %+v", run)
	}
	one.mustHold(held.ID)
	c.member.mustUse("3 GiB", "1 GiB")
	followed.until(nil)
	if run := followed.Run; run.State != "failed" || run.Reason != "over_quota" || run.EndedAt == nil || run.StartedAt != nil {
		t.Errorf("the queued run that no longer fits = %+v", run)
	}
	c.member.mustWaitFor(small.Number, "memory")
	one.mustWait(plenty)
	one.finish(held.ID, 1, "")
	if next := one.claim(); next.number() != small.Number {
		t.Errorf("claimed run %d, want %d", next.number(), small.Number)
	}
}

func TestLauncherGetsOnlyARunThatFitsInItsFreeMemory(t *testing.T) {
	c := startTargeting(t)
	runOfMarketing := c.addMarketing()
	large := c.runWith("large", "3 GiB")
	c.runWith("small", "1 GiB")
	c.owner.getRun("POST", runOfMarketing)
	one := c.launcher(t, "one")
	one.mustWait(2047)
	given := one.work(2048)
	if given.Run == nil || given.Run.Spec["project"].(map[string]any)["name"] != "marketing" {
		t.Errorf("work = %+v, want the run of marketing", given)
	}
	one.mustWait(2048)
	if given := one.work(3072); given.Run == nil || given.Run.number() != large.Number {
		t.Errorf("work = %+v, want run %d", given, large.Number)
	}
}

func TestClaimWaitsForTheOneBefore(t *testing.T) {
	c := startTargeting(t)
	c.signIn(t, citra).setQuota("sales", "5 GiB")
	one, two := c.launcher(t, "one"), c.launcher(t, "two")
	c.runWith("orders", "2 GiB")
	held := one.claim()
	c.owner.saveTarget("PUT", ingestions+"/orders", anIngestion(input{"memory": "3 GiB"}))
	c.runNow(c.owner, "orders")
	c.runWith("customers", "3 GiB")

	// The first claim picks customers beside the running one, and is kept from finishing.
	conn, err := pgx.Connect(t.Context(), c.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM runs WHERE number = 3 FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	var claims sync.WaitGroup
	claims.Go(func() { one.claimSoon() })
	time.Sleep(200 * time.Millisecond)
	// Now the next run of orders could start. Both together do not fit.
	one.finish(held.ID, 1, "")
	claims.Go(func() { two.claimSoon() })
	time.Sleep(200 * time.Millisecond)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	claims.Wait()
	c.member.mustUse("3 GiB", "5 GiB")
}

func TestLaunchersThatClaimAtOnceKeepToQuotaAndTarget(t *testing.T) {
	c := startTargeting(t)
	c.signIn(t, citra).setQuota("sales", "6 GiB")
	const all = 12
	for range all / 4 {
		for _, name := range []string{"orders", "customers", "items", "stock"} {
			c.runNow(c.owner, name)
		}
	}
	type holding struct {
		launcher launcher
		run      claimed
	}
	for ended := 0; ended < all; {
		var mu sync.Mutex
		var held []holding
		var claims sync.WaitGroup
		for i := range 8 {
			claims.Go(func() {
				one := c.launcher(t, fmt.Sprintf("launcher-%d", i))
				if run := one.claimSoon(); run != nil {
					mu.Lock()
					defer mu.Unlock()
					held = append(held, holding{one, *run})
				}
			})
		}
		claims.Wait()
		running := []string{}
		for _, run := range c.owner.runs(runsOfSales) {
			if name, ok := strings.CutSuffix(run, " running"); ok {
				running = append(running, name)
			}
		}
		slices.Sort(running)
		if len(running) != 3 || len(slices.Compact(slices.Clone(running))) != 3 {
			t.Fatalf("at once run %q, want three runs of 2 GiB, each of another ingestion", running)
		}
		for _, one := range held {
			one.launcher.finish(one.run.ID, 1, "")
			ended++
		}
	}
}
