package e2e_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	dbtImage = "coralspace-dbt:dev"
	dltImage = "coralspace-dlt:dev"
)

// The platform that scripts/e2e.ts started.
type platform struct {
	project, url, toolImage string
	isolated                bool
}

func running(t *testing.T) platform {
	t.Helper()
	p := platform{
		os.Getenv("CORALSPACE_E2E_PROJECT"), os.Getenv("CORALSPACE_E2E_URL"), os.Getenv("CORALSPACE_E2E_TOOL_IMAGE"),
		os.Getenv("CORALSPACE_E2E_ISOLATED") == "true",
	}
	if p.url == "" {
		t.Skip("needs the whole platform: run `just e2e`")
	}
	return p
}

type input = map[string]any

// A user signed in through the identity provider, as a browser does it.
type user struct {
	platform
	email  string
	client *http.Client
}

var loginForm = regexp.MustCompile(`<form id="kc-form-login"[^>]* action="([^"]+)"`)

func (p platform) signIn(t *testing.T, name string) user {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	u := user{p, name + "@example.test", &http.Client{Jar: jar}}
	page := u.send(t, http.MethodGet, p.url+"/auth/login", nil)
	form := loginForm.FindSubmatch(page.body)
	if form == nil {
		t.Fatalf("the identity provider shows no form: %d %s", page.status, page.body)
	}
	fields := url.Values{"username": {name}, "password": {name}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, html.UnescapeString(string(form[1])), strings.NewReader(fields.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	u.do(t, req)
	var me struct{ Email string }
	u.must(t, http.StatusOK, http.MethodGet, "/me", nil, &me)
	if me.Email != u.email {
		t.Fatalf("signed in as %q, want %q", me.Email, u.email)
	}
	return u
}

type answer struct {
	status int
	body   []byte
}

func (a answer) String() string { return fmt.Sprintf("%d %s", a.status, a.body) }

func (u user) do(t *testing.T, req *http.Request) answer {
	t.Helper()
	res, err := u.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{res.StatusCode, body}
}

func (u user) send(t *testing.T, method, address string, body any) answer {
	t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, address, bytes.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", u.url)
	return u.do(t, req)
}

func (u user) api(t *testing.T, method, path string, body any) answer {
	t.Helper()
	return u.send(t, method, u.url+"/api"+path, body)
}

func (u user) must(t *testing.T, status int, method, path string, body, into any) {
	t.Helper()
	got := u.api(t, method, path, body)
	if got.status != status {
		t.Fatalf("%s %s = %s, want %d", method, path, got, status)
	}
	if into == nil {
		return
	}
	if err := json.Unmarshal(got.body, into); err != nil {
		t.Fatalf("%s %s = %s: %v", method, path, got, err)
	}
}

// A project, as its owner works in it.
type project struct {
	user
	name string
	// As many as query.queries_per_project, past which the project is busy.
	queries chan struct{}
}

func (u user) in(name string) project { return project{u, name, make(chan struct{}, 2)} }

func (p project) path(path string) string { return "/projects/" + p.name + path }

func (p project) create(t *testing.T, kind string, body input) {
	t.Helper()
	p.must(t, http.StatusCreated, http.MethodPost, p.path("/"+kind), body, nil)
}

type account struct{ id, secret string }

// Each grant is a level and an object, such as "write lake.raw".
func (p project) account(t *testing.T, name string, grants ...string) account {
	t.Helper()
	var made struct {
		Account struct{ ID string }
		Secret  string
	}
	p.must(t, http.StatusCreated, http.MethodPost, p.path("/service-accounts"), input{"name": name}, &made)
	a := account{made.Account.ID, made.Secret}
	for _, grant := range grants {
		p.grant(t, a, grant)
	}
	return a
}

// Returns the id of the grant.
func (p project) grant(t *testing.T, to account, grant string) string {
	t.Helper()
	level, object, _ := strings.Cut(grant, " ")
	var made struct{ ID string }
	p.must(t, http.StatusOK, http.MethodPost, p.path("/grants"),
		input{"principal": input{"kind": "service_account", "id": to.id}, "level": level, "object": object}, &made)
	return made.ID
}

func (p platform) token(t *testing.T, of account) string {
	t.Helper()
	res, err := http.PostForm(p.url+"/oauth/token", url.Values{
		"grant_type": {"client_credentials"}, "client_id": {of.id}, "client_secret": {of.secret},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var made struct {
		Token string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&made); err != nil || made.Token == "" {
		t.Fatalf("token = %d, %v", res.StatusCode, err)
	}
	return made.Token
}

func (p platform) catalog(t *testing.T, token, path string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, p.url+"/iceberg/v1/"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return user{client: http.DefaultClient}.do(t, req)
}

// The path of a warehouse's objects in the catalog.
func (p platform) prefix(t *testing.T, token, warehouse string) string {
	t.Helper()
	got := p.catalog(t, token, "config?warehouse="+url.QueryEscape(warehouse))
	var config struct{ Overrides struct{ Prefix string } }
	if err := json.Unmarshal(got.body, &config); err != nil || config.Overrides.Prefix == "" {
		t.Fatalf("configuration of %s = %s", warehouse, got)
	}
	return config.Overrides.Prefix
}

type sqlAnswer struct {
	status int
	// JSON, an array for each row.
	rows   string
	reason string
}

func (p project) sql(t *testing.T, text string) sqlAnswer {
	t.Helper()
	p.queries <- struct{}{}
	defer func() { <-p.queries }()
	got := p.api(t, http.MethodPost, p.path("/sql"), input{"sql": text, "rowLimit": 10000})
	var body struct {
		Rows   json.RawMessage
		Detail string
	}
	if err := json.Unmarshal(got.body, &body); err != nil {
		t.Fatalf("%s = %s: %v", text, got, err)
	}
	return sqlAnswer{got.status, string(body.Rows), body.Detail}
}

func (p project) mustGive(t *testing.T, sql, rows string) {
	t.Helper()
	if got := p.sql(t, sql); got.status != http.StatusOK || got.rows != rows {
		t.Errorf("%s in %s = %+v, want %s", sql, p.name, got, rows)
	}
}

type run struct {
	State, Reason, Error string
	Number               int
	Result               json.RawMessage
}

type follower struct {
	t      *testing.T
	lines  *bufio.Scanner
	run    run
	events []map[string]any
	log    strings.Builder
}

// The target is the path of an ingestion or a transformation.
func (p project) start(t *testing.T, target string) *follower {
	t.Helper()
	var started run
	p.must(t, http.StatusCreated, http.MethodPost, p.path(target+"/runs"), nil, &started)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/api%s/runs/%d/follow", p.url, p.path(""), started.Number), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 64<<20)
	return &follower{t: t, lines: lines, run: started}
}

// Returns the first event of this name, or nil if the run ends without it.
func (f *follower) until(event string) map[string]any {
	f.t.Helper()
	for f.lines.Scan() {
		text, ok := strings.CutPrefix(f.lines.Text(), "data: ")
		if !ok {
			continue
		}
		var update struct {
			Run    *run
			Events []struct{ Event map[string]any }
			Log    string
		}
		if err := json.Unmarshal([]byte(text), &update); err != nil {
			f.t.Fatal(err)
		}
		if update.Run != nil {
			f.run = *update.Run
		}
		f.log.WriteString(update.Log)
		for _, one := range update.Events {
			f.events = append(f.events, one.Event)
			if one.Event["event"] == event {
				return one.Event
			}
		}
	}
	if err := f.lines.Err(); err != nil {
		f.t.Fatal(err)
	}
	return nil
}

func (f *follower) end() run {
	f.t.Helper()
	f.until("")
	return f.run
}

func (f *follower) mustSucceed(result string) {
	f.t.Helper()
	var got, want any
	ended := f.end()
	_ = json.Unmarshal(ended.Result, &got)
	_ = json.Unmarshal([]byte(result), &want)
	if ended.State != "succeeded" || fmt.Sprint(got) != fmt.Sprint(want) {
		f.t.Fatalf("run = %s %s %s, result = %s, want %s, log:\n%s", ended.State, ended.Reason, ended.Error, ended.Result, result, f.log.String())
	}
}

func docker(t *testing.T, stdin string, args ...string) (output string, err error) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "docker", args...)
	command.Stdin = strings.NewReader(stdin)
	all, err := command.CombinedOutput()
	return string(all), err
}

func mustDocker(t *testing.T, args ...string) string {
	t.Helper()
	output, err := docker(t, "", args...)
	if err != nil {
		t.Fatalf("docker %q: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(output)
}

func (p platform) container(service string) string { return p.project + "-" + service + "-1" }

// The container shares the network of Docker's machine, so it reaches only what a computer outside the platform does.
// What this test itself serves, it finds at the host `test`.
func outside(t *testing.T, image, stdin string, env map[string]string, command ...string) (output string, err error) {
	t.Helper()
	address := "127.0.0.1"
	if runtime.GOOS != "linux" {
		// Docker's machine is a virtual one, and this leads from there to the one that runs the test.
		address = "host-gateway"
	}
	args := []string{"run", "--rm", "--interactive", "--network", "host", "--add-host", "test:" + address, "--entrypoint", command[0]}
	for name, value := range env {
		args = append(args, "--env", name+"="+value)
	}
	return docker(t, stdin, append(append(args, image), command[1:]...)...)
}

// What becomes of a connection to each host and port, from the container that the arguments of docker start or enter:
// "open", "refused" or why it found no way.
func connect(t *testing.T, in []string, targets ...string) map[string]string {
	t.Helper()
	const script = `for target in "$@"; do {
		said=$(timeout 15 nc -v -w 3 "${target%:*}" "${target##*:}" </dev/null 2>&1)
		# It says nothing when the connection is refused.
		case $said in *" open"*) said=open ;; "") said=refused ;; esac
		echo "$target ${said##*: }"
	} & done; wait`
	found := map[string]string{}
	for line := range strings.Lines(mustDocker(t, slices.Concat(in, []string{"sh", "-c", script, "sh"}, targets)...)) {
		target, said, _ := strings.Cut(strings.TrimSpace(line), " ")
		found[target] = said
	}
	return found
}

// "refused" comes from a machine that was reached, so it does not count as out of reach.
func mustNotReach(t *testing.T, found map[string]string, target, what string) {
	t.Helper()
	said, asked := found[target]
	if !asked || said == "open" || said == "refused" {
		t.Errorf("%s at %s: %q, want it out of reach", what, target, said)
	}
}

func mustReach(t *testing.T, found map[string]string, target, what string) {
	t.Helper()
	if found[target] != "open" {
		t.Errorf("%s at %s: %q, want it open", what, target, found[target])
	}
}

func (p platform) address(t *testing.T, service, network string) string {
	t.Helper()
	return mustDocker(t, "inspect", "--format", fmt.Sprintf(`{{(index .NetworkSettings.Networks "%s_%s").IPAddress}}`, p.project, network), p.container(service))
}

func eventually(t *testing.T, what string, there func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !there(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 10 s: %s", what)
		}
	}
}
