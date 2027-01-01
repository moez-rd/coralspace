package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow/array"
)

// What the image of a tool made of a run spec.
type toolRun struct {
	events   []map[string]any
	log      string
	exitCode int
}

func (r toolRun) result() map[string]any { return r.events[len(r.events)-1] }

func (r toolRun) mustSucceed(t *testing.T, result map[string]any) {
	t.Helper()
	want := map[string]any{"event": "result", "status": "ok", "result": result}
	if r.exitCode != 0 || !reflect.DeepEqual(r.result(), want) {
		t.Fatalf("exit code %d, result = %v, want %v, log:\n%s", r.exitCode, r.result(), want, r.log)
	}
}

func (r toolRun) mustFail(t *testing.T, reason string) {
	t.Helper()
	said, _ := r.result()["error"].(string)
	if r.exitCode != 1 || r.result()["status"] != "error" || !strings.Contains(said, reason) {
		t.Errorf("exit code %d, result = %v, want the error %q, log:\n%s", r.exitCode, r.result(), reason, r.log)
	}
}

// The address in a container of what listens on loopback here.
func inContainer(t *testing.T, address string) string {
	t.Helper()
	at, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	at.Host = "serve:" + at.Port()
	return at.String()
}

func (c targeting) leadToServe(spec map[string]any) {
	c.t().Helper()
	spec["catalog"].(map[string]any)["uri"] = inContainer(c.t(), c.url) + "/iceberg"
}

func runImage(t *testing.T, image string, spec map[string]any, secrets ...string) toolRun {
	t.Helper()
	text, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var limits struct {
		Limits struct {
			Memory int `json:"memory_mib"`
		}
	}
	if err := json.Unmarshal(text, &limits); err != nil {
		t.Fatal(err)
	}
	memory := fmt.Sprintf("%dm", limits.Limits.Memory)
	code, output, log := inImage(t, string(text), "--memory", memory, "--memory-swap", memory, "--cpus", "2", image)
	made := toolRun{log: log, exitCode: code}
	for line := range strings.Lines(output) {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%q on the standard output: %v", line, err)
		}
		made.events = append(made.events, event)
	}
	if len(made.events) == 0 {
		t.Fatalf("exit code %d without an event: %s", made.exitCode, made.log)
	}
	for _, secret := range secrets {
		if strings.Contains(output+log, secret) {
			t.Errorf("the secret %q is in the events or the log", secret)
		}
	}
	return made
}

// More at once could take all the memory of the machine.
var containers = make(chan struct{}, 4)

// The container shares the network of Docker's machine, so it reaches what listens on loopback here.
func inImage(t *testing.T, stdin string, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	containers <- struct{}{}
	defer func() { <-containers }()
	address := "127.0.0.1"
	if runtime.GOOS != "linux" {
		// Docker's machine is a virtual one, and this leads from there to the one that runs the test.
		address = "host-gateway"
	}
	args = append([]string{"run", "--rm", "--interactive", "--network", "host", "--add-host", "serve:" + address}, args...)
	container := exec.CommandContext(t.Context(), "docker", args...)
	var out, log bytes.Buffer
	container.Stdin, container.Stdout, container.Stderr = strings.NewReader(stdin), &out, &log
	_ = container.Run()
	return container.ProcessState.ExitCode(), out.String(), log.String()
}

// Each row as JSON, with the columns in the order of their names.
func (c catalogClient) mustHold(t *testing.T, path string, want ...string) {
	t.Helper()
	if got := c.rowsOf(t, path); !slices.Equal(got, want) {
		t.Errorf("rows of %s =\n%s\nwant\n%s", path, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (c catalogClient) rowsOf(t *testing.T, path string) []string {
	t.Helper()
	loaded, err := c.inGo().LoadTable(t.Context(), strings.Split(path, "."))
	if err != nil {
		t.Fatal(err)
	}
	found, err := loaded.Scan().ToArrowTable(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer found.Release()
	var got []string
	for reader := array.NewTableReader(found, 0); reader.Next(); {
		text, err := reader.RecordBatch().MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		var rows []json.RawMessage
		if err := json.Unmarshal(text, &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			got = append(got, string(row))
		}
	}
	slices.Sort(got)
	return got
}
