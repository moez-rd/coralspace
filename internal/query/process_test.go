//go:build cgo && duckdb_arrow

package query_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/query"
	"github.com/moez-rd/coralspace/internal/query/querytest"
)

func TestEscapedExceptionEndsTheProcess(t *testing.T) {
	if os.Getenv("CORALSPACE_TEST_THROW") != "" {
		query.ExitOnEscapedException()
		querytest.ThrowOnThread()
		time.Sleep(time.Minute)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	process := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	process.Env = append(os.Environ(), "CORALSPACE_TEST_THROW=1")
	var said bytes.Buffer
	process.Stderr = &said
	_ = process.Run()
	if code := process.ProcessState.ExitCode(); code != 134 || !strings.Contains(said.String(), "a C++ exception escaped: St13runtime_error") {
		t.Errorf("exit code %d: %s", code, said.String())
	}
}

// Not with other tests at once, as it measures the whole process.
func TestResultLargerThanTheMemoryStreams(t *testing.T) {
	p := startPlatform(t)
	sales := p.project("sales")
	settings := p.settings()
	settings.Memory, settings.MemoryPerQuery, settings.TempSize = 640, 256, 256
	q := startQueries(t, settings)
	// Starts the measure of the peak anew.
	if err := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0o600); err != nil {
		t.Fatal(err)
	}
	const rows = 200_000_000
	if got := q.ask(sales, fmt.Sprintf("SELECT range, range * 2 AS twice FROM range(%d)", rows)); !got.whole || got.count != rows {
		t.Errorf("answer = %d %q after %d rows", got.status, got.reason, got.count)
	}
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatal(err)
	}
	var peak int
	for line := range strings.Lines(string(status)) {
		if _, err := fmt.Sscanf(line, "VmHWM: %d kB", &peak); err == nil {
			break
		}
	}
	if peak == 0 || peak > 700*1024 {
		t.Errorf("for 3 GiB of rows, the process held %d MiB", peak/1024)
	}
	t.Logf("the process held %d MiB", peak/1024)
}
