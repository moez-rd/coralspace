package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/tool"
)

const (
	// A launcher that does not renew it for this long is taken for dead, and its runs for lost.
	lease      = time.Minute
	leaseCheck = time.Second
	// Well within what a launcher waits for an answer.
	keyTimeout = 10 * time.Second
)

// The launcher does not hold the run: it has ended, was deleted, or is another's. What is left of it must be stopped.
var errNotHeld = errors.New("this launcher does not hold the run")

type Work struct {
	// Nil if none was free.
	Run *Claimed `json:"run,omitempty"`
	// The runs it holds and must stop.
	Cancel []int64 `json:"cancel,omitempty"`
}

type Claimed struct {
	// Counts the runs of all projects. It must not reach the container: a tool could tell from it how busy others are.
	ID        int64     `json:"id"`
	Container Container `json:"container"`
	// For the container's standard input, as it is: docs/run-contract.md.
	Spec json.RawMessage `json:"spec"`
	// What the spec holds of them. The launcher keeps them out of the log and the events.
	Secrets []string `json:"secrets"`
}

type Container struct {
	Image            string `json:"image"`
	MemoryMiB        int32  `json:"memory_mib"`
	TimeLimitSeconds int32  `json:"time_limit_seconds"`
}

// Fails the runs whose launchers fell silent, until the context ends. Then it lets go of those who wait for a change.
func (r *Runs) Watch(ctx context.Context) {
	defer close(r.stopping)
	tick := time.NewTicker(leaseCheck)
	defer tick.Stop()
	// While serve or the database was away, no launcher could renew its lease. Each gets the time of one to do so.
	patient := r.now().Add(lease)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if r.now().Before(patient) {
			continue
		}
		lost, err := r.database.FailLostRuns(ctx, r.now())
		if err != nil {
			slog.ErrorContext(ctx, "look for lost runs", "error", err)
			patient = r.now().Add(lease)
			continue
		}
		for _, one := range lost {
			slog.WarnContext(ctx, "run lost: its launcher did not renew the lease", "run", one.ID, "launcher", *one.Launcher)
			r.changed.ring()
		}
	}
}

// Waits up to the given time for work. The launcher names the cancels that it knows of, and how much memory it has free, in MiB.
func (r *Runs) work(ctx context.Context, launcher string, freeMemory int32, knownCancels []int64, wait time.Duration) (Work, error) {
	over := time.NewTimer(wait)
	defer over.Stop()
	held := int64(-1)
	for {
		// Before the reading, so that no change falls between the two.
		changed := r.changed.next()
		holds, err := r.database.CountRunsOf(ctx, launcher)
		if err != nil {
			return Work{}, fmt.Errorf("count the runs of launcher %s: %w", launcher, err)
		}
		if holds < held {
			// One of its runs has ended, so it has more memory free than it said.
			return Work{}, nil
		}
		held = holds
		cancels, err := r.database.ListCancelsFor(ctx, sqlc.ListCancelsForParams{Launcher: launcher, Known: knownCancels})
		if err != nil {
			return Work{}, fmt.Errorf("list the cancels for launcher %s: %w", launcher, err)
		}
		if len(cancels) > 0 {
			return Work{Cancel: cancels}, nil
		}
		claimed, err := r.claim(ctx, launcher, freeMemory)
		if err != nil || claimed != nil {
			return Work{Run: claimed}, err
		}
		select {
		case <-changed:
		case <-over.C:
			return Work{}, nil
		case <-r.stopping:
			return Work{}, nil
		case <-ctx.Done():
			return Work{}, ctx.Err()
		}
	}
}

// The next run, or nil if none may start.
func (r *Runs) claim(ctx context.Context, launcher string, freeMemory int32) (*Claimed, error) {
	row, spec, err := r.claimNext(ctx, launcher, freeMemory)
	if err != nil || spec == nil {
		return nil, err
	}
	id := row.Run.ID
	// The log names a run by its id from here on. This line tells which one that is in the console.
	slog.InfoContext(ctx, "run claimed", "run", id, "project", row.Project, "number", row.Run.Number, "launcher", launcher)
	if spec.Target.Kind == tool.Ingestion {
		// After the claim: a storage that answers slowly must not hold up the runs of other projects.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keyTimeout)
		spec.NamespaceKey, err = r.namespaceKey(ctx, row.Run)
		cancel()
	}
	if err != nil {
		slog.ErrorContext(ctx, "a run cannot start", "run", id, "project", row.Project, "number", row.Run.Number, "error", err)
		return nil, r.report(context.WithoutCancel(ctx), launcher, id, func(queries *sqlc.Queries, _ sqlc.Run) error {
			return r.end(ctx, queries, id, Failed, NotStarted, nil, "")
		})
	}
	text, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("write the spec of run %d: %w", id, err)
	}
	return &Claimed{id, Container{row.Run.Image, row.Run.MemoryMib, row.Run.TimeLimitSeconds}, text, spec.secrets()}, nil
}

// The spec is nil if none may start. It is without the namespace key.
func (r *Runs) claimNext(ctx context.Context, launcher string, freeMemory int32) (sqlc.GetClaimedRunRow, *Spec, error) {
	// Not the lock of a project: a change holds it while it waits for the project's storage, and would hold up the runs
	// of all projects. Nor another lock in the database: who waits there keeps a connection, and the one that holds it
	// needs a second for the run token.
	r.claiming.Lock()
	defer r.claiming.Unlock()
	var claimed *Spec
	var row sqlc.GetClaimedRunRow
	failed := false
	err := r.database.Tx(ctx, func(queries *sqlc.Queries) error {
		id, err := queries.ClaimRun(ctx, sqlc.ClaimRunParams{Launcher: launcher, Now: r.now(), LeaseExpiresAt: r.now().Add(lease), FreeMemoryMib: freeMemory})
		if errors.Is(err, db.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim a run: %w", err)
		}
		if row, err = queries.GetClaimedRun(ctx, id); err != nil {
			return fmt.Errorf("read run %d: %w", id, err)
		}
		spec, err := r.spec(ctx, queries, row)
		if err != nil {
			// A run that cannot start must not hold up those behind it. If the database is why, this fails too, and the
			// run stays in the queue.
			slog.ErrorContext(ctx, "a run cannot start", "run", id, "project", row.Project, "number", row.Run.Number, "error", err)
			failed = true
			return r.end(ctx, queries, id, Failed, NotStarted, nil, "")
		}
		claimed = &spec
		return nil
	})
	if err != nil {
		return sqlc.GetClaimedRunRow{}, nil, err
	}
	if claimed != nil || failed {
		r.changed.ring()
	}
	return row, claimed, nil
}

func (r *Runs) renew(ctx context.Context, launcher string, id int64) error {
	renewed, err := r.database.RenewLease(ctx, sqlc.RenewLeaseParams{ID: id, Launcher: launcher, LeaseExpiresAt: r.now().Add(lease)})
	return held(renewed, err)
}

func (r *Runs) started(ctx context.Context, launcher string, id int64, imageID string) error {
	started, err := r.database.StartRun(ctx, sqlc.StartRunParams{ID: id, Launcher: launcher, Now: r.now(), ImageID: imageID})
	if err := held(started, err); err != nil {
		return err
	}
	r.changed.ring()
	return nil
}

func held(changed int64, err error) error {
	if err == nil && changed == 0 {
		return errNotHeld
	}
	return err
}

func (r *Runs) end(ctx context.Context, queries *sqlc.Queries, id int64, state State, reason Reason, exitCode *int32, toolError string) error {
	ended := sqlc.EndRunParams{ID: id, State: string(state), ExitCode: exitCode, EndedAt: new(r.now())}
	if reason != "" {
		ended.Reason = new(string(reason))
	}
	if toolError != "" {
		ended.Error = &toolError
	}
	if err := queries.EndRun(ctx, ended); err != nil {
		return fmt.Errorf("end run %d: %w", id, err)
	}
	return nil
}
