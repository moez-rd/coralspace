package run

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/project"
)

// What holds up a queued run.
type Wait struct {
	// The run of the same target before it. 0 if it waits for memory.
	Run int64
}

// The memory of a project's runs.
type Memory struct {
	Quota memory.Amount
	// What its running runs may take, whatever they use of it.
	InUse memory.Amount
}

func (r *Runs) Memory(ctx context.Context, member access.User, projectName string) (Memory, error) {
	in, err := r.projects.Get(ctx, member, projectName)
	if err != nil {
		return Memory{}, err
	}
	inUse, err := r.database.GetMemoryInUse(ctx, in.ID)
	if err != nil {
		return Memory{}, fmt.Errorf("add up the memory of the runs of project %s: %w", in.Name, err)
	}
	return Memory{in.MemoryQuota, memory.Amount(inUse)}, nil
}

// A lower quota stops no running run. A queued one that it is too small for fails: it would hold up the project forever.
func (r *Runs) SetQuota(ctx context.Context, admin access.User, projectName, quota string) (project.Listed, error) {
	changed, err := r.projects.SetQuota(ctx, admin, projectName, quota, func(queries *sqlc.Queries, in uuid.UUID, quota memory.Amount) error {
		err := queries.FailRunsOverQuota(ctx, sqlc.FailRunsOverQuotaParams{ProjectID: in, MemoryQuotaMib: int32(quota), Now: r.now()})
		if err != nil {
			return fmt.Errorf("fail the runs over the memory quota of project %q: %w", projectName, err)
		}
		return nil
	})
	if err != nil {
		return project.Listed{}, err
	}
	r.changed.ring()
	return changed, nil
}

// What a run may take.
func (c checked) memory() memory.Amount {
	if own := c.limits.Memory; own != nil {
		return *own
	}
	return c.tool.Memory
}

func (c checked) mustFit(in project.Project) error {
	wanted := c.memory()
	switch {
	case in.MemoryQuota == 0:
		return &RefusedError{"memory", fmt.Sprintf("a run takes %s, and the memory quota of the project is 0: ask a platform admin for more", wanted)}
	case wanted > in.MemoryQuota:
		return &RefusedError{"memory", fmt.Sprintf("a run takes %s, and the memory quota of the project is %s", wanted, in.MemoryQuota)}
	}
	return nil
}

// Sets what the queued ones of these runs wait for, by the rules of ClaimRun.
func findWaits(ctx context.Context, queries *sqlc.Queries, in project.Project, runs []Summary) error {
	if !slices.ContainsFunc(runs, func(run Summary) bool { return run.State == Queued }) {
		return nil
	}
	active, err := queries.ListActiveRuns(ctx, in.ID)
	if err != nil {
		return fmt.Errorf("list the queued and running runs of project %s: %w", in.Name, err)
	}
	waits := waitsOf(active, in.MemoryQuota)
	for i, run := range runs {
		if wait, ok := waits[run.Number]; ok && run.State == Queued {
			runs[i].WaitsFor = &wait
		}
	}
	return nil
}

// By the number of the run. The active runs are in the order of their numbers.
func waitsOf(active []sqlc.ListActiveRunsRow, quota memory.Amount) map[int64]Wait {
	var taken memory.Amount
	for _, run := range active {
		if State(run.State) == Running {
			taken += memory.Amount(run.MemoryMib)
		}
	}
	waits := map[int64]Wait{}
	before := map[uuid.UUID]int64{}
	for _, run := range active {
		if State(run.State) == Queued {
			if earlier, ok := before[run.TargetID]; ok {
				waits[run.Number] = Wait{Run: earlier}
			} else if taken += memory.Amount(run.MemoryMib); taken > quota {
				waits[run.Number] = Wait{}
			}
		}
		before[run.TargetID] = run.Number
	}
	return waits
}
