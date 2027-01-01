package api_test

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const runsOfSales = "/api/projects/sales/runs"

type projectRun struct {
	Number int64
	Target struct{ Kind, Name string }
	State  string
	Reason string

	CancelRequested               bool
	StartedBy                     string
	CreatedAt                     time.Time
	StartedAt, EndedAt            *time.Time
	Tool, ToolVersion, Connection string
	Ref, Path, Catalog, Namespace string
	Parameters                    map[string]any
	RunAs, Memory, TimeLimit      string
	ImageID, Error                string
	ExitCode                      *int
	Result                        any
	WaitsFor                      *struct {
		For string
		Run int64
	}
	ResultCut, EventsCut, LogCut bool
}

func (r projectRun) path() string { return fmt.Sprintf("%s/%d", runsOfSales, r.Number) }

func (b *browser) getRun(method, path string) projectRun {
	b.t.Helper()
	var run projectRun
	if got := b.call(method, path, nil, &run); got.status >= 300 {
		b.t.Fatalf("%s %s = %d %s", method, path, got.status, got.body)
	}
	return run
}

func (b *browser) run(number int64) projectRun {
	b.t.Helper()
	return b.getRun("GET", projectRun{Number: number}.path())
}

// Each as "state reason", without the reason that is empty.
func (b *browser) runs(path string) []string {
	b.t.Helper()
	var listed []projectRun
	if got := b.call("GET", path, nil, &listed); got.status != http.StatusOK {
		b.t.Fatalf("list %s = %d %s", path, got.status, got.body)
	}
	runs := []string{}
	for _, run := range listed {
		runs = append(runs, strings.TrimSpace(run.Target.Name+" "+run.State+" "+run.Reason))
	}
	return runs
}

func (b *browser) mustHaveRuns(path string, want ...string) {
	b.t.Helper()
	if got := b.runs(path); !slices.Equal(got, want) {
		b.t.Errorf("runs at %s = %q, want %q", path, got, want)
	}
}

func (b *browser) mustBecome(number int64, want string) projectRun {
	b.t.Helper()
	for range 50 {
		if run := b.run(number); strings.TrimSpace(run.State+" "+run.Reason) == want {
			return run
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.t.Fatalf("run = %+v, want %s", b.run(number), want)
	return projectRun{}
}

// Runs an ingestion of this name, which it makes if it is not there.
func (c targeting) runNow(as *browser, name string) projectRun {
	c.t().Helper()
	if !slices.Contains(c.owner.targets(ingestions), name) {
		c.owner.saveTarget("POST", ingestions, anIngestion(input{"name": name}))
	}
	return as.getRun("POST", ingestions+"/"+name+"/runs")
}

func (c targeting) t() *testing.T { return c.owner.t }

// A run of the ingestion orders that the launcher one holds.
func startRunning(t *testing.T) (targeting, launcher, claimed) {
	t.Helper()
	c := startTargeting(t)
	c.runNow(c.owner, "orders")
	one := c.launcher(t, "one")
	return c, one, one.claim()
}

func TestRunNowMakesAQueuedRunWithTheTargetsSettings(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(input{"memory": "1 GiB"}))
	c.owner.saveTarget("POST", transformations, aTransformation(input{"timeLimit": "45m"}))

	run := c.member.getRun("POST", ingestions+"/orders/runs")
	if run.State != "queued" || run.Target.Kind != "ingestion" || run.Target.Name != "orders" || run.StartedBy != "Budi Santoso" ||
		run.RunAs != "loader" || run.Tool != "copier" || run.ToolVersion != "1.2" || run.Connection != "shop" ||
		run.Catalog != "lake" || run.Namespace != "raw" || run.Memory != "1 GiB" || run.TimeLimit != "1h" ||
		run.StartedAt != nil || run.EndedAt != nil || time.Since(run.CreatedAt).Abs() > time.Minute {
		t.Errorf("run = %+v", run)
	}
	if want := map[string]any{"tables": []any{"public.orders"}, "mode": "append", "batch": 1000.0}; !reflect.DeepEqual(run.Parameters, want) {
		t.Errorf("parameters = %v, want %v", run.Parameters, want)
	}
	marts := c.owner.getRun("POST", transformations+"/marts/runs")
	if marts.Target.Kind != "transformation" || marts.Ref != "main" || marts.Path != "dbt/shop" || marts.Memory != "512 MiB" || marts.TimeLimit != "45m" {
		t.Errorf("run = %+v", marts)
	}
	c.member.mustHaveRuns(runsOfSales, "marts queued", "orders queued")
	if got := c.member.run(run.Number); !reflect.DeepEqual(got, run) {
		t.Errorf("read again, the run = %+v, want %+v", got, run)
	}
}

func TestRunKeepsItsSettingsWhenItsTargetChanges(t *testing.T) {
	c := startTargeting(t)
	before := c.runNow(c.owner, "orders")
	c.owner.createAccount("sales", "other")
	c.owner.saveTarget("PUT", ingestions+"/orders", anIngestion(input{
		"name": "sales_orders", "namespace": "landing", "runAs": "other", "memory": "3 GiB", "parameters": input{"tables": []string{"public.customers"}},
	}))

	kept := c.owner.run(before.Number)
	if kept.Target.Name != "sales_orders" || kept.Namespace != "raw" || kept.RunAs != "loader" || kept.Memory != "2 GiB" || !reflect.DeepEqual(kept.Parameters, before.Parameters) {
		t.Errorf("run = %+v", kept)
	}
	one := c.launcher(t, "one")
	if spec := one.claim().Spec; spec["namespace"] != "raw" || !reflect.DeepEqual(spec["parameters"], any(before.Parameters)) {
		t.Errorf("run spec = %v", spec)
	}
	again := c.member.getRun("POST", before.path()+"/again")
	if again.Number == before.Number || again.State != "queued" || again.Namespace != "landing" || again.RunAs != "other" || again.Memory != "3 GiB" || again.StartedBy != "Budi Santoso" {
		t.Errorf("run again = %+v", again)
	}
}

func TestRunNeedsSettingsThatItsToolStillTakes(t *testing.T) {
	c := startTargeting(t)
	run := c.runNow(c.owner, "orders")
	without := start(t, settings{databaseURL: c.databaseURL, tools: testTools(t)[1:]})
	owner := without.signIn(t, ana)
	mustBe(t, owner.call("POST", ingestions+"/orders/runs", nil, nil), 422, `no tool "copier"`, "")
	mustBe(t, owner.call("POST", run.path()+"/again", nil, nil), 422, `no tool "copier"`, "")

	tools := testTools(t)
	tools[0].Parameters = declaredParameters(t, "{type: object, required: [schema], properties: {schema: {type: string}}}")
	changed := start(t, settings{databaseURL: c.databaseURL, tools: tools})
	mustBe(t, changed.signIn(t, ana).call("POST", ingestions+"/orders/runs", nil, nil), 422, "orders cannot run with its parameters.", "")
}

func TestLauncherGetsTheRunSpecOfAnIngestion(t *testing.T) {
	c := startTargeting(t)
	run := c.runNow(c.member, "orders")
	got := c.launcher(t, "one").claim()
	if container := got.Container; container.Image != "example.test/copier:1.2" || container.MemoryMiB != 2048 || container.TimeLimitSeconds != 3600 {
		t.Errorf("claimed = %+v", got)
	}
	delete(got.Spec, "namespace_key")
	project, _ := got.Spec["project"].(map[string]any)
	if project["id"] == "" {
		t.Error("the project has no id")
	}
	want := map[string]any{
		"contract":   1.0,
		"run":        map[string]any{"number": float64(run.Number)},
		"project":    map[string]any{"id": project["id"], "name": "sales"},
		"target":     map[string]any{"kind": "ingestion", "name": "orders"},
		"tool":       map[string]any{"name": "copier", "version": "1.2"},
		"parameters": map[string]any{"tables": []any{"public.orders"}, "mode": "append", "batch": 1000.0},
		"catalog":    map[string]any{"name": "lake", "uri": internalURL + "/iceberg", "warehouse": "sales/lake", "token": got.token()},
		"namespace":  "raw",
		"connection": map[string]any{
			"kind": "postgres", "secret": c.account.password,
			"fields": map[string]any{
				"host": databaseHost, "port": 5432.0, "database": c.account.database, "user": c.account.user, "sslmode": "require",
			},
		},
		"limits": map[string]any{"memory_mib": 2048.0, "time_limit_seconds": 3600.0},
	}
	if !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("run spec = %v\nwant %v", got.Spec, want)
	}
}

func TestLauncherGetsTheRunSpecOfATransformation(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	c.owner.getRun("POST", transformations+"/marts/runs")
	spec := c.launcher(t, "one").claim().Spec
	if want := map[string]any{"kind": "transformation", "name": "marts"}; !reflect.DeepEqual(spec["target"], any(want)) {
		t.Errorf("target = %v", spec["target"])
	}
	want := map[string]any{
		"kind": "git", "ref": "main", "path": "dbt/shop",
		"fields": map[string]any{"url": "https://" + gitHostName + "/shop/public.git", "username": "x-access-token"},
	}
	if !reflect.DeepEqual(spec["connection"], any(want)) {
		t.Errorf("connection = %v, want %v", spec["connection"], want)
	}
}

func TestIngestionGetsAKeyToTheFilesOfItsNamespace(t *testing.T) {
	c, one, run := startRunning(t)
	got := run.namespaceKey(t)
	bucket := "cs-" + c.config(t, run.token(), "sales/lake").Overrides["prefix"]
	if got.Endpoint != c.storage.RunsEndpoint.String() || got.Region != "us-east-1" || !got.PathStyle || got.Bucket != bucket || got.Prefix != "raw/" {
		t.Errorf("key = %+v, want one for raw/ in %s", got, bucket)
	}
	if lives := time.Until(got.ExpiresAt); (lives - time.Hour).Abs() > time.Minute {
		t.Errorf("the key of a run that may take 1h lives %s", lives)
	}

	ctx, key := t.Context(), s3Client(got.Endpoint, got.Region, got.AccessKeyID, got.SecretAccessKey, got.SessionToken)
	if err := errors.Join(put(ctx, key, bucket, "raw/orders/1"), put(ctx, key, bucket, "raw/init"), read(ctx, key, bucket, "raw/init")); err != nil {
		t.Errorf("use the files of the namespace: %v", err)
	}
	for _, file := range []string{"raw", "raw_2/init", "init"} {
		if err := put(ctx, c.rust.admin(), bucket, file); err != nil {
			t.Fatal(err)
		}
		if err := put(ctx, key, bucket, file); !isDenied(err) {
			t.Errorf("write %s: %v, want it denied", file, err)
		}
		if err := read(ctx, key, bucket, file); !isDenied(err) {
			t.Errorf("read %s: %v, want it denied", file, err)
		}
	}
	if err := list(ctx, key, bucket); !isDenied(err) {
		t.Errorf("list the bucket: %v, want it denied", err)
	}

	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	c.owner.getRun("POST", transformations+"/marts/runs")
	if spec := one.claim().Spec; spec["namespace_key"] != nil {
		t.Error("a transformation has a key to the files of its namespace")
	}
	c.owner.giveAccount("sales", c.loader.ID, "read", "lake.raw")
	c.runNow(c.owner, "customers")
	if spec := one.claim().Spec; spec["namespace_key"] != nil {
		t.Error("the account may only read, and its run has a key to the files of the namespace")
	}
}

func TestRunWithoutTheStorageDoesNotHoldUpTheQueue(t *testing.T) {
	c := startTargeting(t)
	first, second := c.runNow(c.owner, "orders"), c.runNow(c.owner, "customers")
	refused := false
	c.rust.proxy.refuses = func(r *http.Request) bool {
		asksForKey := r.Method == http.MethodPost && r.URL.Path == "/" && !refused
		refused = refused || asksForKey
		return asksForKey
	}
	if got := c.launcher(t, "one").claim(); got.number() != second.Number {
		t.Errorf("claimed run %d, want %d", got.number(), second.Number)
	}
	c.owner.mustBecome(first.Number, "failed not_started")
}

func TestEachRunGoesToOneLauncherTheOldestFirst(t *testing.T) {
	c := startTargeting(t)
	first := c.runNow(c.owner, "orders")
	var want []int64
	for i := range 7 {
		want = append(want, c.runNow(c.owner, fmt.Sprintf("orders_%d", i)).Number)
	}
	if got := c.launcher(t, "one").claim(); got.number() != first.Number {
		t.Errorf("claimed run %d, want the oldest, %d", got.number(), first.Number)
	}
	var mu sync.Mutex
	var got []int64
	var launchers sync.WaitGroup
	for i := range want {
		launchers.Go(func() {
			number := c.launcher(t, fmt.Sprintf("launcher-%d", i)).claim().number()
			mu.Lock()
			defer mu.Unlock()
			got = append(got, number)
		})
	}
	launchers.Wait()
	if slices.Sort(got); !slices.Equal(got, want) {
		t.Errorf("claimed at once = %d, want each once: %d", got, want)
	}
	c.launcher(t, "one").mustWait(plenty)
}

func TestLauncherWaitsUntilThereIsWork(t *testing.T) {
	c := startTargeting(t)
	one := c.launcher(t, "one")
	one.mustWait(plenty)
	got := make(chan claimed)
	go func() { got <- one.claim() }()
	time.Sleep(100 * time.Millisecond)
	run := c.runNow(c.owner, "orders")
	if waited := <-got; waited.number() != run.Number {
		t.Errorf("claimed = %+v", waited)
	}
}

func TestLauncherWithoutFreeMemoryGetsCancelsOnly(t *testing.T) {
	c, one, run := startRunning(t)
	c.runNow(c.owner, "customers")
	one.mustWait(0)
	got := make(chan work)
	go func() { got <- one.work(0) }()
	time.Sleep(100 * time.Millisecond)
	c.member.getRun("POST", run.path()+"/cancel")
	if given := <-got; given.Run != nil || !slices.Equal(given.Cancel, []runID{run.ID}) {
		t.Errorf("work = %+v", given)
	}
}

func TestRunGoesFromQueuedToSucceeded(t *testing.T) {
	c, one, run := startRunning(t)
	waiting := c.owner.run(run.number())
	if waiting.State != "running" || waiting.StartedAt != nil || waiting.ImageID != "" {
		t.Errorf("once claimed, the run = %+v", waiting)
	}
	c.clock.advance(20 * time.Second)
	one.start(run.ID)
	started := c.owner.run(run.number())
	if started.State != "running" || started.StartedAt == nil || started.StartedAt.Sub(started.CreatedAt) < 20*time.Second || started.ImageID != "sha256:1a2b" {
		t.Errorf("once started, the run = %+v", started)
	}
	one.write(run.ID, 1, "done\n", input{"event": "result", "status": "ok", "result": json.RawMessage(`{"rows":9007199254740993,"all":true}`)})
	c.clock.advance(20 * time.Second)
	one.finish(run.ID, 0, "")
	ended := c.member.run(run.number())
	if ended.State != "succeeded" || ended.Reason != "" || ended.Error != "" || ended.EndedAt == nil || ended.EndedAt.Sub(*ended.StartedAt) < 20*time.Second || *ended.ExitCode != 0 {
		t.Errorf("once finished, the run = %+v", ended)
	}
	if body := c.owner.open(ended.path()).body; !strings.Contains(body, `"result":{"rows":9007199254740993,"all":true}`) {
		t.Errorf("run = %s, want the result as the tool gave it", body)
	}
	one.mustNotHold(run.ID)
}

func TestRunSaysHowItEnded(t *testing.T) {
	c := startTargeting(t)
	one := c.launcher(t, "one")
	ok := input{"event": "result", "status": "ok"}
	failed := input{"event": "result", "status": "error", "error": "no table public.orders", "result": input{"loaded": 0}}
	for name, test := range map[string]struct {
		log      string
		result   input
		exitCode any
		stopped  string
		want     string
		error    string
	}{
		"good":                                {"", ok, 0, "", "succeeded", ""},
		"good although it was to stop":        {"", ok, 0, "cancel", "succeeded", ""},
		"the tool says it failed":             {"connecting\n", failed, 1, "", "failed tool_error", "no table public.orders"},
		"the tool failed but exits well":      {"", failed, 0, "", "failed tool_error", "no table public.orders"},
		"a good result but a bad exit":        {"flush failed\n", ok, 1, "", "failed tool_error", "flush failed"},
		"the tool dies with a traceback":      {"Traceback:\n  File \"main.py\"\nValueError: no such column\n\n", nil, 1, "", "failed tool_error", "ValueError: no such column"},
		"the tool dies without a word":        {"", nil, 3, "", "failed tool_error", ""},
		"an error that is no text":            {"", input{"event": "result", "status": "error", "error": input{"code": 7}}, 1, "", "failed tool_error", `{"code":7}`},
		"no result":                           {"bye\n", nil, 0, "", "failed no_result", ""},
		"out of memory":                       {"loading\n", nil, 137, "out_of_memory", "failed out_of_memory", ""},
		"over its time limit":                 {"loading\n", nil, 143, "time_limit", "failed time_limit", ""},
		"the launcher stopped":                {"loading\n", nil, 143, "interrupted", "failed interrupted", ""},
		"the platform could not start it":     {"", nil, nil, "not_started", "failed not_started", ""},
		"cancelled":                           {"loading\n", nil, 143, "cancel", "cancelled", ""},
		"cancelled before its container was":  {"", nil, nil, "cancel", "cancelled", ""},
		"a failed result after it was to end": {"", failed, 1, "time_limit", "failed time_limit", ""},
	} {
		t.Run(name, func(t *testing.T) {
			c.runNow(c.owner, "orders")
			run := one.claim()
			one.write(run.ID, 1, test.log)
			if test.result != nil {
				one.write(run.ID, 2, "", test.result)
			}
			one.report(run.ID, "finished", input{"exit_code": test.exitCode, "stopped": test.stopped})
			got := c.member.run(run.number())
			if ended := strings.TrimSpace(got.State + " " + got.Reason); ended != test.want || got.Error != test.error {
				t.Errorf("run = %s %q, want %s %q", ended, got.Error, test.want, test.error)
			}
		})
	}
}

func TestErrorOfALogThatCameInParts(t *testing.T) {
	c, one, run := startRunning(t)
	one.write(run.ID, 1, "start\nValueErr")
	one.write(run.ID, 2, "or: no such")
	one.write(run.ID, 3, " column\n")
	one.finish(run.ID, 1, "")
	if got := c.owner.run(run.number()); got.Error != "ValueError: no such column" {
		t.Errorf("error = %q", got.Error)
	}
}

func TestRunOfASilentLauncherIsLost(t *testing.T) {
	c, one, run := startRunning(t)
	c.runNow(c.owner, "customers")
	two := c.launcher(t, "two")
	other := two.claim()
	two.mustNotHold(run.ID)
	c.clock.advance(50 * time.Second)
	two.mustHold(other.ID)
	c.clock.advance(20 * time.Second)
	lost := c.owner.mustBecome(run.number(), "failed lost")
	if lost.EndedAt == nil || c.takes(t, run.token()) {
		t.Errorf("lost run = %+v, or its token still works", lost)
	}
	one.mustNotHold(run.ID)
	if got := c.owner.run(other.number()); got.State != "running" {
		t.Errorf("the run of the other launcher = %+v", got)
	}
}

func TestRunsGoOnWhileServeIsAway(t *testing.T) {
	c, _, kept := startRunning(t)
	c.runNow(c.owner, "customers")
	silent := c.launcher(t, "two").claim()
	c.stop()
	c.clock.advance(time.Hour / 2)
	back := start(t, settings{databaseURL: c.databaseURL, address: strings.TrimPrefix(c.url, "http://"), tools: testTools(t), clock: c.clock})
	// Long enough for a look at the leases.
	time.Sleep(1500 * time.Millisecond)
	for _, run := range []claimed{kept, silent} {
		if got := c.owner.run(run.number()); got.State != "running" {
			t.Fatalf("within a minute of the start, the run = %+v", got)
		}
	}
	one := back.launcher(t, "one")
	one.mustHold(kept.ID)
	one.write(kept.ID, 1, "", input{"event": "result", "status": "ok"})
	c.clock.advance(59 * time.Second)
	one.mustHold(kept.ID)
	c.clock.advance(2 * time.Second)
	c.owner.mustBecome(silent.number(), "failed lost")
	if !back.takes(t, kept.token()) {
		t.Error("the token of the run that went on is refused")
	}
	one.finish(kept.ID, 0, "")
	c.owner.mustBecome(kept.number(), "succeeded")
}

func TestRunThatCannotStartDoesNotHoldUpTheQueue(t *testing.T) {
	c := startTargeting(t)
	first, second := c.runNow(c.owner, "orders"), c.runNow(c.owner, "customers")
	other := start(t, settings{databaseURL: c.databaseURL, tools: testTools(t), secretsKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))})
	other.launcher(t, "one").mustWait(plenty)
	for _, run := range []projectRun{first, second} {
		if got := c.owner.run(run.Number); got.State != "failed" || got.Reason != "not_started" {
			t.Errorf("run = %+v", got)
		}
	}
}

func TestRunTokenActsAsTheServiceAccountUntilTheRunEnds(t *testing.T) {
	c, one, run := startRunning(t)
	prefix := c.config(t, run.token(), "sales/lake").Overrides["prefix"]
	as := func(token string) catalogClient {
		return catalogClient{t: t, platform: c.platform, token: token, prefix: prefix}
	}
	client := as(run.token())
	client.createNamespace("raw")
	client.createTable("raw", "orders")
	if got := client.tryNamespace("other"); got.status != http.StatusForbidden {
		t.Errorf("a namespace that loader may not write = %d %s", got.status, got.body)
	}

	c.owner.enableAccount("sales", c.loader.ID, false)
	if c.takes(t, run.token()) {
		t.Error("the token works while the service account is disabled")
	}
	c.owner.enableAccount("sales", c.loader.ID, true)

	c.member.getRun("POST", run.path()+"/cancel")
	if !c.takes(t, run.token()) {
		t.Error("the token is refused before the run has stopped")
	}
	one.finish(run.ID, 143, "cancel")
	if c.takes(t, run.token()) {
		t.Error("the token works after the run")
	}
	c.runNow(c.owner, "orders")
	if next := one.claim(); !c.takes(t, next.token()) || c.takes(t, run.token()) {
		t.Error("with another run of the same ingestion, the token of the first works or that of the second does not")
	}
}

func TestRunTokenOutlivesTheTimeLimitByTenMinutes(t *testing.T) {
	c, one, run := startRunning(t)
	pass := func(d time.Duration) {
		for ; d > 0; d -= 50 * time.Second {
			c.clock.advance(min(d, 50*time.Second))
			one.mustHold(run.ID)
		}
	}
	pass(69 * time.Minute)
	if !c.takes(t, run.token()) {
		t.Error("the token is refused within ten minutes of the time limit")
	}
	pass(time.Minute + time.Second)
	if c.takes(t, run.token()) {
		t.Error("the token works more than ten minutes past the time limit")
	}
}

func TestStorageKeyOfARunLivesAsLongAsTheRunMay(t *testing.T) {
	c := startTargeting(t)
	one := c.launcher(t, "one")
	for limit, want := range map[string]time.Duration{"12h": 12 * time.Hour, "2h": 2 * time.Hour, "1m": 15 * time.Minute} {
		name := "within_" + limit
		c.owner.saveTarget("POST", ingestions, anIngestion(input{"name": name, "timeLimit": limit}))
		c.owner.getRun("POST", ingestions+"/"+name+"/runs")
		token := one.claim().token()
		prefix := c.config(t, token, "sales/lake").Overrides["prefix"]
		client := catalogClient{t: t, platform: c.platform, token: token, prefix: prefix}
		client.tryNamespace("raw")
		loaded := client.createTable("raw", name)
		if got := loaded.Config["s3.endpoint"]; got != c.storage.RunsEndpoint.String() {
			t.Errorf("the endpoint is %s, want the one for runs, %s", got, c.storage.RunsEndpoint)
		}
		var ms int64
		if _, err := fmt.Sscan(loaded.Config["s3.session-token-expires-at-ms"], &ms); err != nil {
			t.Fatal(err)
		}
		if lives := time.Until(time.UnixMilli(ms)); (lives - want).Abs() > time.Minute {
			t.Errorf("with a time limit of %s, the key lives %s", limit, lives)
		}
	}
}

func TestQueuedRunIsCancelledAtOnce(t *testing.T) {
	c := startTargeting(t)
	run := c.runNow(c.owner, "orders")
	got := c.member.getRun("POST", run.path()+"/cancel")
	if got.State != "cancelled" || got.EndedAt == nil || got.StartedAt != nil {
		t.Errorf("run = %+v", got)
	}
	mustBe(t, c.owner.call("POST", run.path()+"/cancel", nil, nil), 409, "the run has ended", "")
	c.launcher(t, "one").mustWait(plenty)
}

func TestRunningRunIsCancelledOnceItsLauncherHasStoppedIt(t *testing.T) {
	c, one, run := startRunning(t)
	c.runNow(c.owner, "customers")
	c.launcher(t, "two").claim()
	path := run.path()
	for range 2 {
		if got := c.member.getRun("POST", path+"/cancel"); got.State != "running" || !got.CancelRequested || got.EndedAt != nil {
			t.Errorf("run = %+v", got)
		}
	}
	c.launcher(t, "two").mustWait(plenty)
	for range 2 {
		if given := one.work(plenty); !slices.Equal(given.Cancel, []runID{run.ID}) {
			t.Errorf("until the launcher says that it knows, its work = %+v", given)
		}
	}
	one.mustWait(plenty, run.ID)
	one.finish(run.ID, 143, "cancel")
	if got := c.owner.run(run.number()); got.State != "cancelled" || got.EndedAt == nil {
		t.Errorf("run = %+v", got)
	}
	one.mustWait(plenty)
	mustBe(t, c.owner.call("POST", path+"/cancel", nil, nil), 409, "the run has ended", "")
}

func TestWhatARunUsesIsNotDeletedUntilItEnds(t *testing.T) {
	c := startTargeting(t)
	first, second := c.runNow(c.owner, "orders"), c.runNow(c.owner, "orders")
	remove := func(path string) page { return c.owner.call("DELETE", "/api/projects/sales"+path, nil, nil) }
	one := c.launcher(t, "one")
	held := one.claim().ID
	active := fmt.Sprintf("in use by run %d, run %d;", first.Number, second.Number)
	mustBe(t, remove("/ingestions/orders"), 409, active, "")

	// The ingestion itself leaves them for others.
	c.owner.createConnection(input{"name": "shop_copy", "postgres": c.postgres(nil), "secret": c.account.password})
	c.owner.createAccount("sales", "other")
	c.owner.saveTarget("PUT", ingestions+"/orders", anIngestion(input{"connection": "shop_copy", "runAs": "other"}))
	mustBe(t, remove("/connections/shop"), 409, active, "")
	mustBe(t, remove("/service-accounts/"+c.loader.ID), 409, active, "")

	one.finish(held, 1, "")
	c.owner.getRun("POST", second.path()+"/cancel")
	mustPass(t, remove("/connections/shop"))
	mustPass(t, remove("/service-accounts/"+c.loader.ID))
	if got := c.owner.run(first.Number); got.Connection != "shop" || got.RunAs != "loader" {
		t.Errorf("run = %+v, want the names that it was made with", got)
	}
	mustPass(t, remove("/ingestions/orders"))
	mustBe(t, c.owner.open(first.path()), 404, "no such run", "")
	c.owner.saveTarget("POST", ingestions, anIngestion(input{"connection": "shop_copy", "runAs": "other"}))
	c.owner.mustHaveRuns(runsOfSales)
}

func TestDeletedProjectTakesItsRuns(t *testing.T) {
	c, one, run := startRunning(t)
	one.write(run.ID, 1, "loading\n", input{"event": "extract"})
	c.runNow(c.owner, "customers")
	mustPass(t, c.owner.deleteCatalog("sales", "lake"))
	admin := c.signIn(t, citra)
	mustPass(t, admin.call("DELETE", "/api/platform/projects/sales", nil, nil))
	one.mustNotHold(run.ID)
	one.mustWait(plenty)
	if c.takes(t, run.token()) {
		t.Error("the token of the run works")
	}
	admin.create("sales", "ana@example.test")
	c.owner.mustHaveRuns(runsOfSales)
	mustBe(t, c.owner.open(run.path()), 404, "no such run", "")
}

func TestOnlyMembersReachTheRunsOfAProject(t *testing.T) {
	c := startTargeting(t)
	run := c.runNow(c.owner, "orders")
	requests := func(b *browser, project string) map[string]page {
		runs := "/api/projects/" + project + "/runs"
		one := fmt.Sprintf("%s/%d", runs, run.Number)
		return map[string]page{
			"read": b.open(one), "follow": b.open(one + "/follow"),
			"cancel": b.call("POST", one+"/cancel", nil, nil), "run again": b.call("POST", one+"/again", nil, nil),
		}
	}
	for _, other := range []*browser{c.signIn(t, citra), c.signIn(t, eko)} {
		for _, got := range requests(other, "sales") {
			mustBe(t, got, 404, "no such project", "")
		}
		for _, path := range []string{runsOfSales, ingestions + "/orders/runs"} {
			mustBe(t, other.open(path), 404, "no such project", "")
		}
		mustBe(t, other.call("POST", ingestions+"/orders/runs", nil, nil), 404, "no such project", "")
	}
	c.signIn(t, citra).create("marketing", "ana@example.test")
	for _, got := range requests(c.owner, "marketing") {
		mustBe(t, got, 404, "no such run", "")
	}
	c.owner.mustHaveRuns("/api/projects/marketing/runs")
	if got := c.owner.run(run.Number); got.State != "queued" {
		t.Errorf("run = %+v", got)
	}
}

func TestRunsAreNumberedInTheirProject(t *testing.T) {
	c := startTargeting(t)
	c.signIn(t, citra).create("marketing", "ana@example.test")
	c.owner.createCatalog("marketing", "lake")
	c.owner.createAccount("marketing", "loader")
	const marketing = "/api/projects/marketing"
	mustPass(t, c.owner.call("POST", marketing+"/connections", input{"name": "shop", "postgres": c.postgres(nil), "secret": c.account.password}, nil))
	c.owner.saveTarget("POST", marketing+"/ingestions", anIngestion(nil))
	start := func(number int64, run projectRun) {
		t.Helper()
		if run.Number != number {
			t.Errorf("run = %d, want %d", run.Number, number)
		}
	}
	runOfMarketing := marketing + "/ingestions/orders/runs"
	start(1, c.owner.getRun("POST", runOfMarketing))
	start(2, c.owner.getRun("POST", runOfMarketing))
	start(1, c.runNow(c.owner, "orders"))
	start(3, c.owner.getRun("POST", marketing+"/runs/1/again"))
	start(2, c.runNow(c.owner, "orders"))

	c.owner.getRun("POST", marketing+"/runs/1/cancel")
	c.owner.mustHaveRuns(marketing+"/runs", "orders queued", "orders queued", "orders cancelled")
	c.owner.mustHaveRuns(runsOfSales+"?after=2", "orders queued")
	one := c.launcher(t, "one")
	ofMarketing, run := one.claim(), one.claim()
	if project := ofMarketing.Spec["project"].(map[string]any)["name"]; project != "marketing" || ofMarketing.number() != 2 || run.number() != 1 {
		t.Errorf("claimed run %d of %s, then run %d", ofMarketing.number(), project, run.number())
	}
	one.write(run.ID, 1, "loading\n")
	live := c.member.follow(1, "")
	live.until(func() bool { return live.Log == "loading\n" })
	var said map[string]any
	if err := parse(t, run.token()).UnsafeClaimsWithoutVerification(&said); err != nil {
		t.Fatal(err)
	}
	if said["run"] != 1.0 {
		t.Errorf("the token says %v, which tells of the runs of other projects", said)
	}

	one.finish(ofMarketing.ID, 1, "")
	if c.takes(t, ofMarketing.token()) || !c.takes(t, run.token()) {
		t.Error("the end of a run of marketing ends the token of a run of sales, or not its own")
	}
	c.owner.getRun("POST", runsOfSales+"/2/cancel")
	one.finish(run.ID, 1, "")
	mustPass(t, c.owner.call("DELETE", ingestions+"/orders", nil, nil))
	start(3, c.runNow(c.owner, "orders"))
}

func TestRunsStartedAtOnceGetNumbersOfTheirOwn(t *testing.T) {
	c := startTargeting(t)
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	got := make([]int64, 8)
	var starts sync.WaitGroup
	for i := range got {
		starts.Go(func() { got[i] = c.owner.getRun("POST", ingestions+"/orders/runs").Number })
	}
	starts.Wait()
	if slices.Sort(got); !slices.Equal(got, []int64{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Errorf("numbers = %d", got)
	}
}

func TestRunsAreListedInPages(t *testing.T) {
	c := startTargeting(t)
	first := c.runNow(c.owner, "orders")
	second, third := c.runNow(c.owner, "customers"), c.runNow(c.owner, "orders")
	c.member.getRun("POST", first.path()+"/cancel")
	c.member.mustHaveRuns(runsOfSales, "orders queued", "customers queued", "orders cancelled")
	c.member.mustHaveRuns(runsOfSales+"?limit=2", "orders queued", "customers queued")
	c.member.mustHaveRuns(fmt.Sprintf("%s?limit=2&after=%d", runsOfSales, second.Number), "orders cancelled")
	c.member.mustHaveRuns(ingestions+"/orders/runs", "orders queued", "orders cancelled")
	c.member.mustHaveRuns(fmt.Sprintf("%s/orders/runs?after=%d", ingestions, third.Number), "orders cancelled")
	c.owner.saveTarget("POST", transformations, aTransformation(nil))
	c.member.mustHaveRuns(transformations + "/marts/runs")
	mustBe(t, c.member.open(ingestions+"/marts/runs"), 404, "no such ingestion", "")
}

func TestTargetShowsItsLastRun(t *testing.T) {
	c := startTargeting(t)
	last := func() *projectRun {
		var listed []struct{ LastRun *projectRun }
		if got := c.member.call("GET", ingestions, nil, &listed); got.status != http.StatusOK || len(listed) != 1 {
			t.Fatalf("list = %d %s", got.status, got.body)
		}
		return listed[0].LastRun
	}
	c.owner.saveTarget("POST", ingestions, anIngestion(nil))
	if got := last(); got != nil {
		t.Errorf("before the first run, the last one = %+v", got)
	}
	run := c.runNow(c.member, "orders")
	c.owner.getRun("POST", run.path()+"/cancel")
	if got := last(); got == nil || got.Number != run.Number || got.State != "cancelled" {
		t.Errorf("last run = %+v", got)
	}
}

type runUpdate struct {
	id     string
	Run    *projectRun
	Events []struct {
		At    time.Time
		Event map[string]any
	}
	Log string
}

// What a follower of a run has read.
type follower struct {
	t     *testing.T
	lines *bufio.Scanner
	runUpdate
	events []string
	all    []map[string]any
}

func (b *browser) follow(number int64, after string) *follower {
	b.t.Helper()
	req, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, b.platform.url+projectRun{Number: number}.path()+"/follow", nil)
	if err != nil {
		b.t.Fatal(err)
	}
	if after != "" {
		req.Header.Set("Last-Event-ID", after)
	}
	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		b.t.Fatalf("follow = %d %s", res.StatusCode, res.Header)
	}
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 64<<20)
	return &follower{t: b.t, lines: lines}
}

// Reads updates until one brings the run to this point, or to the end of the stream if it is nil.
func (f *follower) until(there func() bool) {
	f.t.Helper()
	for there == nil || !there() {
		if !f.lines.Scan() {
			if there != nil || f.lines.Err() != nil {
				f.t.Fatalf("the stream ended: %v, with %+v", f.lines.Err(), f.runUpdate)
			}
			return
		}
		if id, ok := strings.CutPrefix(f.lines.Text(), "id: "); ok {
			f.id = id
		}
		text, ok := strings.CutPrefix(f.lines.Text(), "data: ")
		if !ok {
			continue
		}
		var update runUpdate
		if err := json.Unmarshal([]byte(text), &update); err != nil {
			f.t.Fatal(err)
		}
		if update.Run != nil {
			f.Run = update.Run
		}
		for _, one := range update.Events {
			f.all = append(f.all, one.Event)
			f.events = append(f.events, fmt.Sprint(one.Event["event"], one.Event["n"]))
		}
		f.Log += update.Log
	}
}

func TestMembersFollowARunLive(t *testing.T) {
	c := startTargeting(t)
	number := c.runNow(c.owner, "orders").Number
	live := c.member.follow(number, "")
	live.until(func() bool { return live.Run != nil && live.Run.State == "queued" })
	one := c.launcher(t, "one")
	run := one.claim().ID
	live.until(func() bool { return live.Run.State == "running" })
	one.start(run)
	live.until(func() bool { return live.Run.StartedAt != nil })
	one.write(run, 1, "connecting\n", input{"event": "extract", "n": 1}, input{"event": "extract", "n": 2})
	live.until(func() bool { return len(live.events) == 2 && live.Log == "connecting\n" })
	seen := live.id

	one.write(run, 2, "", input{"event": "load", "n": 3})
	one.write(run, 3, "loaded\n", input{"event": "result", "status": "ok", "result": input{"rows": 21}})
	one.finish(run, 0, "")
	live.until(nil)
	want := []string{"extract1", "extract2", "load3"}
	if !slices.Equal(live.events, want) || live.Log != "connecting\nloaded\n" || live.Run.State != "succeeded" || !reflect.DeepEqual(live.Run.Result, any(map[string]any{"rows": 21.0})) {
		t.Errorf("followed = %+v %q", live.runUpdate, live.events)
	}

	late := c.owner.follow(number, "")
	late.until(nil)
	if !slices.Equal(late.events, want) || late.Log != live.Log || late.Run.State != "succeeded" {
		t.Errorf("after its end, the run = %+v %q", late.runUpdate, late.events)
	}
	resumed := c.owner.follow(number, seen)
	resumed.until(nil)
	if !slices.Equal(resumed.events, want[2:]) || resumed.Log != "loaded\n" || resumed.Run.State != "succeeded" {
		t.Errorf("from %s on, the run = %+v %q", seen, resumed.runUpdate, resumed.events)
	}
	mustBe(t, c.owner.send("GET", projectRun{Number: number}.path()+"/follow", http.Header{"Last-Event-ID": {"x"}}), 422, "", "")
}

func TestWhoMayNoLongerReadARunStopsFollowingIt(t *testing.T) {
	c, one, run := startRunning(t)
	member := c.member.follow(run.number(), "")
	signedOut := c.signIn(t, ana)
	gone := signedOut.follow(run.number(), "")
	for _, live := range []*follower{member, gone} {
		live.until(func() bool { return live.Run != nil })
	}
	signedOut.signOut()
	mustPass(t, c.owner.removeMember("sales", c.member.mustBeSignedIn().ID))
	one.write(run.ID, 1, "secret\n")
	for name, live := range map[string]*follower{"a former member": member, "a user who signed out": gone} {
		if live.until(nil); live.Log != "" {
			t.Errorf("%s read %q", name, live.Log)
		}
	}
}

func TestBatchThatComesAgainCountsOnce(t *testing.T) {
	c, one, run := startRunning(t)
	for range 2 {
		one.write(run.ID, 1, "a\n", input{"event": "extract", "n": 1}, input{"event": "extract", "n": 2})
	}
	one.write(run.ID, 2, "b\n", input{"event": "load", "n": 3})
	one.write(run.ID, 1, "a\n", input{"event": "extract", "n": 1}, input{"event": "extract", "n": 2})
	one.finish(run.ID, 1, "")
	read := c.member.follow(run.number(), "")
	if read.until(nil); !slices.Equal(read.events, []string{"extract1", "extract2", "load3"}) || read.Log != "a\nb\n" {
		t.Errorf("events = %q, log = %q", read.events, read.Log)
	}
}

func TestOutputIsKeptWhateverCharactersItHolds(t *testing.T) {
	c, one, run := startRunning(t)
	one.write(run.ID, 1, "a\x00b é 漢\n", input{"event": "extract", "n": "\x00é"})
	one.write(run.ID, 2, "", input{"event": "result", "status": "error", "error": "no\x00pe", "result": input{"name": "\x00"}})
	one.finish(run.ID, 1, "")
	read := c.member.follow(run.number(), "")
	if read.until(nil); read.Log != "a\uFFFDb é 漢\n" || !slices.Equal(read.events, []string{"extract\x00é"}) || read.Run.Error != "no\uFFFDpe" {
		t.Errorf("followed = %+v %q", read.runUpdate, read.events)
	}
}

func TestLogIsCutAtFiveMegabytes(t *testing.T) {
	c, one, run := startRunning(t)
	const most = 5 << 20
	// The limit falls inside a character.
	part := strings.Repeat("é", 1<<20-1) + "\n"
	one.write(run.ID, 1, part)
	one.write(run.ID, 2, part)
	if c.owner.run(run.number()).LogCut {
		t.Error("the log is cut before its limit")
	}
	one.write(run.ID, 3, part)
	one.write(run.ID, 4, "the end\n", input{"event": "load", "n": 1})
	one.finish(run.ID, 1, "")
	read := c.member.follow(run.number(), "")
	read.until(nil)
	if !read.Run.LogCut || len(read.Log) > most || len(read.Log) < most-1 || !strings.HasPrefix(part+part+part, read.Log) {
		t.Errorf("the log has %d bytes, and that it was cut is %t", len(read.Log), read.Run.LogCut)
	}
	if read.Run.Error != "" || !slices.Equal(read.events, []string{"load1"}) {
		t.Errorf("error = %q, events = %q", read.Run.Error, read.events)
	}
}

func TestEventsAreCutAtFiveMegabytes(t *testing.T) {
	c, one, run := startRunning(t)
	large := strings.Repeat("x", 2<<20)
	for n := range 4 {
		one.write(run.ID, n+1, "", input{"event": "extract", "n": n, "text": large})
	}
	one.write(run.ID, 5, "", input{"event": "result", "status": "ok"})
	one.finish(run.ID, 0, "")
	read := c.member.follow(run.number(), "")
	if read.until(nil); !slices.Equal(read.events, []string{"extract0", "extract1"}) || !read.Run.EventsCut || read.Run.State != "succeeded" {
		t.Errorf("events = %q, and that they were cut is %t; the run %s", read.events, read.Run.EventsCut, read.Run.State)
	}
}

func TestResultOfMoreThan64KilobytesIsNotKept(t *testing.T) {
	c := startTargeting(t)
	one := c.launcher(t, "one")
	for size, kept := range map[int]bool{64<<10 - 2: true, 64<<10 - 1: false} {
		c.runNow(c.owner, "orders")
		run := one.claim()
		text := strings.Repeat("x", size)
		one.write(run.ID, 1, "", input{"event": "result", "status": "ok", "result": text})
		one.finish(run.ID, 0, "")
		got := c.member.run(run.number())
		if got.State != "succeeded" || got.ResultCut == kept || (got.Result == text) != kept {
			t.Errorf("with a result of %d bytes, the run %s and cut is %t", size+2, got.State, got.ResultCut)
		}
	}
}
