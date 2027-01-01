package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/memory"
)

// Why a memory quota is refused.
type QuotaError struct{ Reason string }

func (e *QuotaError) Error() string { return e.Reason }

// The memory for the runs of all projects.
type Memory struct {
	Total memory.Amount
	// The sum of all quotas.
	Given memory.Amount
}

// Negative if the operator has lowered the total below what is given.
func (m Memory) Left() memory.Amount { return m.Total - m.Given }

func (p *Projects) Memory(ctx context.Context, admin access.User) (Memory, error) {
	if !p.IsPlatformAdmin(admin) {
		return Memory{}, ErrAdminsOnly
	}
	return p.memory(ctx, p.database.Queries)
}

func (p *Projects) memory(ctx context.Context, queries *sqlc.Queries) (Memory, error) {
	given, err := queries.SumMemoryQuotas(ctx)
	if err != nil {
		return Memory{}, fmt.Errorf("add up the memory quotas: %w", err)
	}
	return Memory{p.totalMemory, memory.Amount(given)}, nil
}

// In one transaction with `also`, which gets the project and its new quota.
func (p *Projects) SetQuota(ctx context.Context, admin access.User, name, quota string,
	also func(*sqlc.Queries, uuid.UUID, memory.Amount) error,
) (Listed, error) {
	if !p.IsPlatformAdmin(admin) {
		return Listed{}, ErrAdminsOnly
	}
	wanted, err := parseQuota(quota)
	if err != nil {
		return Listed{}, err
	}
	var changed Listed
	err = p.database.Tx(ctx, func(queries *sqlc.Queries) error {
		if err := queries.LockMemoryQuotas(ctx); err != nil {
			return fmt.Errorf("lock the memory quotas: %w", err)
		}
		saved, err := queries.GetMemoryQuota(ctx, name)
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read the memory quota of project %q: %w", name, err)
		}
		if err := p.mustBeLeft(ctx, queries, memory.Amount(saved.MemoryQuotaMib), wanted); err != nil {
			return err
		}
		row, err := queries.SetMemoryQuota(ctx, sqlc.SetMemoryQuotaParams{ID: saved.ID, MemoryQuotaMib: int32(wanted)})
		// Deleted in the meantime.
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("change the memory quota of project %q: %w", name, err)
		}
		owners, err := access.Owners(ctx, queries)
		if err != nil {
			return err
		}
		changed = Listed{row.Name, row.DisplayName, owners[saved.ID], wanted, row.CreatedAt}
		return also(queries, saved.ID, wanted)
	})
	if err != nil {
		return Listed{}, err
	}
	return changed, nil
}

func parseQuota(text string) (memory.Amount, error) {
	quota, err := memory.ParseOrZero(strings.TrimSpace(text))
	if err != nil {
		return 0, &QuotaError{err.Error()}
	}
	return quota, nil
}

// Call it with the quotas locked. A quota may always go down, also while the operator has lowered the total below what
// is given.
func (p *Projects) mustBeLeft(ctx context.Context, queries *sqlc.Queries, from, to memory.Amount) error {
	if to <= from {
		return nil
	}
	all, err := p.memory(ctx, queries)
	if err != nil {
		return err
	}
	left := all.Left()
	switch {
	case left < 0:
		return &QuotaError{fmt.Sprintf("no quota can grow: the projects have %s together, and the platform has only %s for runs", all.Given, all.Total)}
	case to-from > left && from == 0:
		return &QuotaError{fmt.Sprintf("only %s of the platform's %s is left to give", left, all.Total)}
	case to-from > left:
		return &QuotaError{fmt.Sprintf("only %s of the platform's %s is left to give, so this quota can be %s at most", left, all.Total, from+left)}
	}
	return nil
}
