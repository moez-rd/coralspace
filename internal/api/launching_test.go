package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/db/dbtest"
	launchers "github.com/moez-rd/coralspace/internal/launcher"
)

// The way from a launcher to serve.
type road struct {
	url    *url.URL
	closed atomic.Bool
	// Changes the work that serve gives, as one that was broken into could. Nil leaves it.
	change atomic.Pointer[func(container map[string]any)]
}

func (p platform) road(t *testing.T) *road {
	t.Helper()
	to, err := url.Parse(p.launcherURL)
	if err != nil {
		t.Fatal(err)
	}
	r := &road{}
	proxy := httputil.NewSingleHostReverseProxy(to)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) }
	proxy.ModifyResponse = func(res *http.Response) error {
		change := r.change.Load()
		if change == nil || res.StatusCode != http.StatusOK {
			return nil
		}
		var work map[string]any
		if err := json.NewDecoder(res.Body).Decode(&work); err != nil {
			return err
		}
		if run, ok := work["run"].(map[string]any); ok {
			(*change)(run["container"].(map[string]any))
		}
		changed, err := json.Marshal(work)
		res.Body = io.NopCloser(bytes.NewReader(changed))
		res.Header.Del("Content-Length")
		res.ContentLength = int64(len(changed))
		return err
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if r.closed.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		proxy.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)
	if r.url, err = url.Parse(server.URL); err != nil {
		t.Fatal(err)
	}
	return r
}

type launching struct {
	targeting
	road   *road
	docker *fakeDocker
	// Returns once the launcher has stopped.
	stop func()
}

func launcherSettings(r *road) launchers.Settings {
	return launchers.Settings{
		Name: "test", ServeURL: r.url, Token: launcherToken, Images: []string{"example.test/copier", "example.test/modeler"},
		Networks: []string{"test_runs"}, RunSubnets: netip.MustParsePrefix("10.9.0.0/24"),
		MaxMemory: 4 * 1024, TotalMemory: 8 * 1024, MaxCPUs: 1.5, MaxProcesses: 100, RenewEvery: 100 * time.Millisecond,
	}
}

func startLaunching(t *testing.T, change func(*launchers.Settings, *fakeDocker)) launching {
	t.Helper()
	c := startTargeting(t)
	l := launching{targeting: c, road: c.road(t), docker: newFakeDocker(t)}
	settings := launcherSettings(l.road)
	if change != nil {
		change(&settings, l.docker)
	}
	l.stop = launch(t, settings, l.docker)
	return l
}

func launch(t *testing.T, settings launchers.Settings, docker launchers.Runtime) (stop func()) {
	t.Helper()
	one, err := launchers.New(settings, docker)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		one.Run(ctx)
	}()
	stop = func() {
		cancel()
		<-stopped
	}
	t.Cleanup(stop)
	return stop
}

func (l launching) mustLeaveNothing() {
	l.docker.t.Helper()
	for range 50 {
		if containers, networks := l.docker.left(); len(containers)+len(networks) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	containers, networks := l.docker.left()
	l.docker.t.Errorf("left behind: %q %q", containers, networks)
}

func (l launching) run() (projectRun, *fakeContainer) {
	l.docker.t.Helper()
	run := l.runNow(l.owner, "orders")
	return run, l.docker.next()
}

func TestContainerOfARunKeepsToTheLaunchersBounds(t *testing.T) {
	l := startLaunching(t, nil)
	l.owner.saveTarget("POST", ingestions, anIngestion(input{"memory": "1 GiB"}))
	for name, test := range map[string]struct {
		asked any
		want  int
	}{
		"what serve asks":        {1024, 1024},
		"more than the bound":    {1 << 20, 4096},
		"no limit at all":        {0, 4096},
		"less than nothing":      {-1, 4096},
		"exactly what one gets ": {4096, 4096},
	} {
		t.Run(name, func(t *testing.T) {
			l.road.change.Store(new(func(container map[string]any) {
				container["memory_mib"] = test.asked
				container["user"], container["privileged"], container["networks"] = "root", true, []string{"host"}
			}))
			run, one := l.run()
			got := one.Container
			if int(got.Memory) != test.want || got.CPUs != 1.5 || got.Processes != 100 {
				t.Errorf("limits = %s, %v CPUs, %d processes", got.Memory, got.CPUs, got.Processes)
			}
			if got.User != "65532:65532" || !slices.Equal(got.DropCapabilities, []string{"ALL"}) || !slices.Equal(got.SecurityOptions, []string{"no-new-privileges"}) {
				t.Errorf("container = %+v", got)
			}
			if !slices.Equal(one.network.joined, []string{"test_runs"}) {
				t.Errorf("its network reaches %q", one.network.joined)
			}
			one.succeed()
			l.owner.mustBecome(run.Number, "succeeded")
		})
	}
}

func TestEachRunIsInANetworkOfItsOwn(t *testing.T) {
	l := startLaunching(t, nil)
	_, first := l.run()
	l.runNow(l.owner, "customers")
	second := l.docker.next()
	if first.Network == second.Network || first.network.subnet.Overlaps(second.network.subnet) {
		t.Errorf("networks = %+v and %+v", first.network, second.network)
	}
	for _, one := range []*fakeContainer{first, second} {
		if !netip.MustParsePrefix("10.9.0.0/24").Contains(one.network.subnet.Addr()) || one.network.subnet.Bits() != 28 {
			t.Errorf("subnet = %s", one.network.subnet)
		}
		// The labels name the run to the operator. A tool could tell from its own names how many runs others have.
		id := one.Labels["coralspace.run"]
		if id == "" || one.network.labels["coralspace.run"] != id {
			t.Errorf("labels = %q and %q", one.Labels, one.network.labels)
		}
		if !strings.HasPrefix(one.Name, "coralspace-run-") || one.Name != one.network.name || strings.HasSuffix(one.Name, "-"+id) {
			t.Errorf("run %s is in container %s and network %s", id, one.Name, one.network.name)
		}
		one.succeed()
	}
	l.mustLeaveNothing()
}

func TestOnlyImagesOfAllowedRepositoriesAreStarted(t *testing.T) {
	l := startLaunching(t, func(s *launchers.Settings, _ *fakeDocker) { s.Images = []string{"example.test/copier", "tool"} })
	for asked, id := range map[string]string{
		"example.test/copier:1.2":           "id of example.test/copier:1.2",
		"example.test/copier":               "id of example.test/copier:latest",
		"docker.io/library/tool:2":          "id of tool:2",
		"example.test/copier/more:1.2":      "",
		"example.test/copierer:1.2":         "",
		"other.test/copier:1.2":             "",
		"copier:1.2":                        "",
		"other.test/tool:2":                 "",
		"":                                  "",
		"sha256:" + strings.Repeat("a", 64): "",
		strings.Repeat("a", 64):             "",
	} {
		t.Run(asked, func(t *testing.T) {
			l.road.change.Store(new(func(container map[string]any) { container["image"] = asked }))
			if id == "" {
				run := l.runNow(l.owner, "orders")
				if got := l.owner.mustBecome(run.Number, "failed not_started"); got.ExitCode != nil || got.ImageID != "" || got.Error != "" {
					t.Errorf("run = %+v", got)
				}
				l.docker.mustStartNone()
				return
			}
			run, one := l.run()
			one.succeed()
			if got := l.owner.mustBecome(run.Number, "succeeded"); one.Image != id || got.ImageID != id {
				t.Errorf("image = %q, of the run %q", one.Image, got.ImageID)
			}
		})
	}
}

func TestToolReadsTheRunSpecAndIsHeard(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	var spec struct {
		Contract int
		Run      struct{ Number int64 }
		Tool     struct{ Name string }
	}
	if err := json.Unmarshal([]byte(one.input), &spec); err != nil || spec.Contract != 1 || spec.Run.Number != run.Number || spec.Tool.Name != "copier" {
		t.Errorf("standard input = %s", one.input)
	}
	for _, internal := range []string{`"id":` + one.Labels["coralspace.run"] + ",", "secrets"} {
		if strings.Contains(one.input, internal) {
			t.Errorf("standard input holds %s: %s", internal, one.input)
		}
	}

	live := l.member.follow(run.Number, "")
	live.until(func() bool { return live.Run != nil && live.Run.State == "running" })
	wrote := time.Now()
	one.logs("connecting\nhalf a li")
	one.says(`{"event": "load", "n": 1}`)
	live.until(func() bool { return len(live.events) == 1 && strings.Contains(live.Log, "half a li") })
	if behind := time.Since(wrote); behind > time.Second {
		t.Errorf("the log is %s behind", behind)
	}
	for _, line := range []string{"plain words", `{"n": 2}`, `{"event": 3}`, `["event"]`, `{"event": "load"`, "", "  "} {
		one.says(line)
	}
	one.says(`{"event": "result", "status": "error", "error": "first"}`)
	one.says(`{"event": "load", "n": 2}` + "\r")
	_, _ = io.WriteString(one.stdout, `{"event": "result", "status": "ok", "result": {"rows": 12345678901234567890}}`)
	one.logs("bye")
	one.end(launchers.Exit{})
	live.until(nil)
	if want := []string{"load1", "load2"}; !slices.Equal(live.events, want) {
		t.Errorf("events = %q, want %q", live.events, want)
	}
	want := "connecting\nhalf a li\nstdout: plain words\nstdout: {\"n\": 2}\nstdout: {\"event\": 3}\nstdout: [\"event\"]\nstdout: {\"event\": \"load\"\nbye"
	if live.Log != want {
		t.Errorf("log = %q, want %q", live.Log, want)
	}
	if live.Run.State != "succeeded" || live.Run.ExitCode == nil || *live.Run.ExitCode != 0 {
		t.Errorf("run = %+v", live.Run)
	}
	l.mustLeaveNothing()
}

func TestSecretsOfTheRunSpecAreMasked(t *testing.T) {
	l := startLaunching(t, nil)
	const password = `p@ss "w/rd" é`
	user := "odd_" + strings.ToLower(rand.Text())
	server := os.Getenv("CORALSPACE_TEST_DATABASE_URL")
	dbtest.Exec(t, server, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", user, password))
	t.Cleanup(func() { dbtest.Exec(t, server, "DROP ROLE "+user) })
	mustPass(t, l.owner.changeConnection("shop", input{"postgres": l.postgres(input{"user": user}), "secret": password}))
	run, one := l.run()
	var spec struct {
		Catalog    struct{ Token string }
		Connection struct{ Secret string }
		Key        struct {
			Secret  string `json:"secret_access_key"`
			Session string `json:"session_token"`
		} `json:"namespace_key"`
	}
	if err := json.Unmarshal([]byte(one.input), &spec); err != nil {
		t.Fatal(err)
	}
	secret, token := spec.Connection.Secret, spec.Catalog.Token
	if secret != password || token == "" || spec.Key.Secret == "" || spec.Key.Session == "" {
		t.Fatalf("spec = %s", one.input)
	}
	almost := strings.TrimSuffix(secret, "é")
	one.logs("with " + secret + " and " + token + ", " + spec.Key.Secret + ", " + spec.Key.Session + ", ")
	// A write can end anywhere.
	for _, part := range []string{"in parts ", secret[:3], secret[3:], " " + token[:20], token[20:] + "\n"} {
		one.logs(part)
		time.Sleep(450 * time.Millisecond)
	}
	one.logs("postgres://reader:" + url.QueryEscape(secret) + "@db, almost " + almost + "\n")
	one.says("words with " + secret)
	quoted, _ := json.Marshal(map[string]any{"event": "load", "n": 1, "with": "a " + secret, token: []string{secret}})
	one.says(string(quoted))
	var escaped strings.Builder
	for _, char := range secret {
		_, _ = fmt.Fprintf(&escaped, `\u%04x`, char)
	}
	one.says(`{"event": "load", "n": 2, "with": "` + escaped.String() + `"}`)
	one.says(`{"event": "result", "status": "error", "error": "cannot use ` + escaped.String() + `"}`)
	one.end(launchers.Exit{Code: 1})
	got := l.owner.mustBecome(run.Number, "failed tool_error")
	if got.Error != "cannot use ***" {
		t.Errorf("error = %q", got.Error)
	}
	page := l.member.call("GET", run.path()+"/follow", nil, nil).body
	for _, kept := range []string{secret + `"`, url.QueryEscape(secret) + "@", token, spec.Key.Secret, spec.Key.Session} {
		if strings.Contains(page, kept) {
			t.Errorf("%q is in %s", kept, page)
		}
	}
	live := l.member.follow(run.Number, "")
	live.until(nil)
	want := "with *** and ***, ***, ***, in parts *** ***\npostgres://reader:***@db, almost " + almost + "\nstdout: words with ***\n"
	if live.Log != want {
		t.Errorf("log = %q, want %q", live.Log, want)
	}
	if want := []string{"load1", "load2"}; !slices.Equal(live.events, want) {
		t.Errorf("events = %q", live.events)
	}
}

func TestTimeLimitHoldsWhileServeIsUnreachable(t *testing.T) {
	l := startLaunching(t, nil)
	l.owner.saveTarget("POST", ingestions, anIngestion(input{"timeLimit": "2s"}))
	run, one := l.run()
	l.owner.mustBecome(run.Number, "running")
	l.road.closed.Store(true)
	one.logs("written meanwhile\n")
	one.mustBeStopped()
	l.mustLeaveNothing()
	if got := l.owner.run(run.Number); got.State != "running" {
		t.Errorf("serve knows already: %+v", got)
	}
	l.road.closed.Store(false)
	if got := l.owner.mustBecome(run.Number, "failed time_limit"); got.ExitCode == nil || *got.ExitCode != 143 {
		t.Errorf("run = %+v", got)
	}
	live := l.owner.follow(run.Number, "")
	live.until(nil)
	if live.Log != "written meanwhile\n" {
		t.Errorf("log = %q", live.Log)
	}
}

func TestCancelledRunIsStoppedAndRemoved(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	l.owner.getRun("POST", run.path()+"/cancel")
	one.mustBeStopped()
	l.owner.mustBecome(run.Number, "cancelled")
	l.mustLeaveNothing()
}

func TestRunIsCancelledWhileItsImageIsPulled(t *testing.T) {
	l := startLaunching(t, func(_ *launchers.Settings, docker *fakeDocker) { docker.pull = make(chan struct{}) })
	run := l.runNow(l.owner, "orders")
	l.owner.mustBecome(run.Number, "running")
	l.owner.getRun("POST", run.path()+"/cancel")
	if got := l.owner.mustBecome(run.Number, "cancelled"); got.StartedAt != nil {
		t.Errorf("run = %+v", got)
	}
	l.docker.mustStartNone()
}

func TestRunOutOfMemorySaysSo(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	one.end(launchers.Exit{Code: 137, OutOfMemory: true})
	l.owner.mustBecome(run.Number, "failed out_of_memory")
}

func TestRunsOfALauncherThatStopsAreInterrupted(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	l.stop()
	one.mustBeStopped()
	if containers, networks := l.docker.left(); len(containers)+len(networks) > 0 {
		t.Errorf("left behind: %q %q", containers, networks)
	}
	if got := l.owner.run(run.Number); got.State != "failed" || got.Reason != "interrupted" {
		t.Errorf("run = %+v", got)
	}
}

func TestLauncherRemovesWhatEarlierRunsLeft(t *testing.T) {
	mine, others := map[string]string{"coralspace.run": "7", "coralspace.launcher": "test"}, map[string]string{"coralspace.run": "7", "coralspace.launcher": "other"}
	l := startLaunching(t, func(_ *launchers.Settings, docker *fakeDocker) {
		for i, labels := range []map[string]string{mine, others} {
			network, _ := docker.CreateNetwork(t.Context(), "old", netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 8, byte(i), 0}), 24), labels)
			_, _ = docker.CreateContainer(t.Context(), launchers.Container{Network: network, Labels: labels})
		}
	})
	_, one := l.run()
	one.succeed()
	for range 50 {
		containers, networks := l.docker.left()
		if slices.Equal(containers, []string{"container-4"}) && slices.Equal(networks, []string{"network-3"}) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	containers, networks := l.docker.left()
	t.Errorf("left: %q %q", containers, networks)
}

func TestRunsTogetherKeepToTheTotalMemory(t *testing.T) {
	l := startLaunching(t, func(s *launchers.Settings, _ *fakeDocker) { s.TotalMemory = 4 * 1024 })
	for _, name := range []string{"a", "b", "c"} {
		l.runWith(name, "2 GiB")
	}
	first, _ := l.docker.next(), l.docker.next()
	l.docker.mustStartNone()
	first.succeed()
	// At once, not with the launcher's next request.
	l.docker.next()
}

func TestRunThatWouldTakeMoreThanIsFreeIsNotStarted(t *testing.T) {
	l := startLaunching(t, func(s *launchers.Settings, _ *fakeDocker) { s.TotalMemory = 4 * 1024 })
	l.run()
	l.road.change.Store(new(func(container map[string]any) { container["memory_mib"] = 4096 }))
	l.owner.mustBecome(l.runNow(l.owner, "customers").Number, "failed not_started")
	l.docker.mustStartNone()
}

func TestLauncherRenewsTheLeaseOfItsRuns(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	for range 4 {
		l.clock.advance(50 * time.Second)
		time.Sleep(1200 * time.Millisecond)
	}
	if got := l.owner.run(run.Number); got.State != "running" {
		t.Errorf("run = %+v", got)
	}
	one.succeed()
	l.owner.mustBecome(run.Number, "succeeded")
}

func TestRunThatServeGaveUpIsStopped(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	l.road.closed.Store(true)
	// serve waits a minute after its start before it gives up any.
	time.Sleep(1500 * time.Millisecond)
	l.clock.advance(3 * time.Minute)
	l.owner.mustBecome(run.Number, "failed lost")
	l.road.closed.Store(false)
	one.mustBeStopped()
	l.mustLeaveNothing()
	if got := l.owner.run(run.Number); got.Reason != "lost" {
		t.Errorf("run = %+v", got)
	}
}

func TestMuchOutputIsCutNotLost(t *testing.T) {
	l := startLaunching(t, nil)
	run, one := l.run()
	l.road.closed.Store(true)
	// Three bytes each, so that no part may end inside one. And control characters, which take six bytes in JSON.
	for range 8 * 32 {
		one.logs(strings.Repeat("é€\x01", 32<<10/6))
	}
	one.says(`{"event": "load", "n": 1, "text": "` + strings.Repeat("x", 2<<20) + `"}`)
	for range 12 {
		one.says(`{"event": "load", "n": 2, "text": "` + strings.Repeat("<", 500<<10) + `"}`)
	}
	one.says(`{"event": "result", "status": "ok", "result": "` + strings.Repeat("r", 100<<10) + `"}`)
	one.end(launchers.Exit{})
	l.road.closed.Store(false)
	got := l.owner.mustBecome(run.Number, "succeeded")
	if !got.LogCut || !got.EventsCut || !got.ResultCut {
		t.Errorf("run = %+v", got)
	}
	live := l.owner.follow(run.Number, "")
	live.until(nil)
	if strings.Contains(live.Log, "\uFFFD") || !strings.HasPrefix(live.Log, "é€\x01é€") || len(live.Log) < 5<<20-10 {
		t.Errorf("log of %d bytes", len(live.Log))
	}
	if len(live.events) != 10 || slices.Contains(live.events, "load1") {
		t.Errorf("events = %q", live.events)
	}
}

func TestLauncherThatWasSetWrongIsRefused(t *testing.T) {
	for name, change := range map[string]func(*launchers.Settings){
		"launcher.images":      func(s *launchers.Settings) { s.Images = []string{"example.test/copier:1.2"} },
		"launcher.run_subnets": func(s *launchers.Settings) { s.RunSubnets = netip.MustParsePrefix("10.9.0.0/29") },
	} {
		settings := launcherSettings(&road{url: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}})
		change(&settings)
		if _, err := launchers.New(settings, newFakeDocker(t)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("error = %v, want one that names %s", err, name)
		}
	}
}

func TestLauncherIsHealthyWhileServeAnswers(t *testing.T) {
	c := startTargeting(t)
	r := c.road(t)
	one, err := launchers.New(launcherSettings(r), newFakeDocker(t))
	if err != nil {
		t.Fatal(err)
	}
	become := func(healthy bool) {
		t.Helper()
		for range 50 {
			if (one.Health(t.Context()) == nil) == healthy {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Errorf("healthy is not %v: %v", healthy, one.Health(t.Context()))
	}
	become(false)
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		one.Run(ctx)
		close(stopped)
	}()
	become(true)
	stop()
	<-stopped
	r.closed.Store(true)
	ctx, stop = context.WithCancel(t.Context())
	defer stop()
	go one.Run(ctx)
	become(false)
}
