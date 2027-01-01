package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A launcher as serve sees it. It starts nothing: each test says what becomes of its runs.
type launcher struct {
	t        *testing.T
	platform platform
	name     string
}

// In MiB, more than the runs of any test take.
const plenty = 1024 * 1024

func (p platform) launcher(t *testing.T, name string) launcher { return launcher{t, p, name} }

// A run as launchers know it. Everyone else knows it by its number in the project.
type runID int64

type claimed struct {
	ID        runID
	Container struct {
		Image            string
		MemoryMiB        int `json:"memory_mib"`
		TimeLimitSeconds int `json:"time_limit_seconds"`
	}
	Spec map[string]any
}

func (c claimed) number() int64 { return int64(c.Spec["run"].(map[string]any)["number"].(float64)) }

func (c claimed) path() string { return projectRun{Number: c.number()}.path() }

func (c claimed) token() string { return c.Spec["catalog"].(map[string]any)["token"].(string) }

type namespaceKey struct {
	Endpoint, Region, Bucket, Prefix string
	PathStyle                        bool      `json:"path_style"`
	AccessKeyID                      string    `json:"access_key_id"`
	SecretAccessKey                  string    `json:"secret_access_key"`
	SessionToken                     string    `json:"session_token"`
	ExpiresAt                        time.Time `json:"expires_at"`
}

func (c claimed) namespaceKey(t *testing.T) namespaceKey {
	t.Helper()
	text, err := json.Marshal(c.Spec["namespace_key"])
	if err != nil {
		t.Fatal(err)
	}
	var key *namespaceKey
	if err := json.Unmarshal(text, &key); err != nil || key == nil {
		t.Fatalf("namespace key = %s", text)
	}
	return *key
}

type work struct {
	Run    *claimed
	Cancel []runID
}

func (l launcher) request(ctx context.Context, path, token string, body any) *http.Request {
	l.t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		l.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.platform.launcherURL+"/launchers/"+l.name+path, bytes.NewReader(text))
	if err != nil {
		l.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func (l launcher) send(path string, body any) answer {
	l.t.Helper()
	got, _ := do(l.t, http.DefaultClient, l.request(l.t.Context(), path, launcherToken, body))
	return got
}

func (l launcher) work(freeMemory int, cancelling ...runID) work {
	l.t.Helper()
	got := l.send("/work", input{"free_memory_mib": freeMemory, "cancelling": cancelling})
	var given work
	if got.status != http.StatusOK || json.Unmarshal([]byte(got.body), &given) != nil {
		l.t.Fatalf("work = %d %s", got.status, got.body)
	}
	return given
}

func (l launcher) claim() claimed {
	l.t.Helper()
	given := l.work(plenty)
	if given.Run == nil {
		l.t.Fatalf("work = %+v, want a run", given)
	}
	return *given.Run
}

// Nil if it would have to wait.
func (l launcher) claimSoon() *claimed {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(l.t.Context(), time.Second)
	defer cancel()
	res, err := http.DefaultClient.Do(l.request(ctx, "/work", launcherToken, input{"free_memory_mib": plenty}))
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	if err != nil {
		l.t.Error(err)
		return nil
	}
	defer func() { _ = res.Body.Close() }()
	var given work
	if err := json.NewDecoder(res.Body).Decode(&given); err != nil {
		l.t.Error(err)
	}
	return given.Run
}

func (l launcher) mustWait(freeMemory int, cancelling ...runID) {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(l.t.Context(), 300*time.Millisecond)
	defer cancel()
	res, err := http.DefaultClient.Do(l.request(ctx, "/work", launcherToken, input{"free_memory_mib": freeMemory, "cancelling": cancelling}))
	if err == nil {
		_ = res.Body.Close()
		l.t.Fatalf("work = %d, want to wait", res.StatusCode)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		l.t.Fatal(err)
	}
}

func (l launcher) try(run runID, what string, report input) answer {
	l.t.Helper()
	return l.send(fmt.Sprintf("/runs/%d/%s", run, what), report)
}

func (l launcher) report(run runID, what string, report input) {
	l.t.Helper()
	if got := l.try(run, what, report); got.status != http.StatusNoContent {
		l.t.Fatalf("%s = %d %s", what, got.status, got.body)
	}
}

func (l launcher) start(run runID) {
	l.t.Helper()
	l.report(run, "started", input{"container_id": "c0ffee", "image_id": "sha256:1a2b"})
}

func (l launcher) write(run runID, number int, log string, events ...input) {
	l.t.Helper()
	sent := []input{}
	for _, event := range events {
		sent = append(sent, input{"at": time.Now(), "event": event})
	}
	l.report(run, "output", input{"number": number, "events": sent, "log": log})
}

func (l launcher) finish(run runID, exitCode int, stopped string) {
	l.t.Helper()
	l.report(run, "finished", input{"exit_code": exitCode, "stopped": stopped})
}

func (l launcher) mustHold(run runID) {
	l.t.Helper()
	l.report(run, "lease", input{})
}

func (l launcher) mustNotHold(run runID) {
	l.t.Helper()
	for what, report := range map[string]input{
		"lease": {}, "started": {"image_id": "sha256:1a2b"}, "output": {"number": 99, "log": "late"}, "finished": {"exit_code": 0},
	} {
		if got := l.try(run, what, report); got.status != http.StatusNotFound {
			l.t.Errorf("%s = %d %s, want 404", what, got.status, got.body)
		}
	}
}

func TestLauncherAPITakesOnlyTheLaunchersToken(t *testing.T) {
	c := startTargeting(t)
	c.runNow(c.owner, "orders")
	one := c.launcher(t, "one")
	for name, token := range map[string]string{
		"no token": "", "another token": "launcher-toke", "a token of a service account": c.token(t, c.owner.createSecret("sales", c.loader.ID)),
	} {
		if got, _ := do(t, http.DefaultClient, one.request(t.Context(), "/work", token, input{"free_memory_mib": plenty})); got.status != http.StatusUnauthorized {
			t.Errorf("with %s = %d %s", name, got.status, got.body)
		}
	}
	if got := request(t, http.MethodPost, c.url+"/launchers/one/work"); got.status == http.StatusOK || got.status == http.StatusUnauthorized {
		t.Errorf("at the public address = %d %s", got.status, got.body)
	}
	one.claim()
}

func TestLauncherAPIRefusesWhatItCannotRead(t *testing.T) {
	c := startTargeting(t)
	c.runNow(c.owner, "orders")
	one := c.launcher(t, "one")
	run := one.claim().ID
	for name, got := range map[string]answer{
		"an event without a name":   one.try(run, "output", input{"number": 1, "events": []input{{"event": input{"table": "orders"}}}}),
		"an event that is a text":   one.try(run, "output", input{"number": 1, "events": []input{{"event": "started"}}}),
		"another reason to stop it": one.try(run, "finished", input{"exit_code": 1, "stopped": "boredom"}),
		"a text for a number":       one.try(run, "finished", input{"exit_code": "1"}),
	} {
		if got.status != http.StatusBadRequest {
			t.Errorf("%s = %d %s", name, got.status, got.body)
		}
	}
	if got := one.send("/runs/first/lease", input{}); got.status != http.StatusNotFound {
		t.Errorf("a run without a number = %d %s", got.status, got.body)
	}
	one.mustHold(run)
}
