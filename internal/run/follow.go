package run

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const (
	// A follower hears this often that the connection still stands, and is checked again.
	followBeat = 15 * time.Second
	// Of events, and of parts of the log, in one update.
	updateSize = 500
)

type Event struct {
	At    time.Time       `json:"at"`
	Event json.RawMessage `json:"event"`
}

// How far a follower has read.
type Position struct {
	Event, Log int32
}

// What is new since the last one. Nothing, if only time has passed.
type Update struct {
	// Nil if it is as before.
	Run      *Run
	Events   []Event
	Log      string
	Position Position
}

// Sends the run, its events and its log from the position on, then what is new, until the run has ended, serve stops or
// send fails.
func (r *Runs) Follow(ctx context.Context, member access.User, projectName string, number int64, from Position, send func(Update) error) error {
	var sent Run
	beat := time.NewTicker(followBeat)
	defer beat.Stop()
	for {
		// Before the reading, so that no change falls between the two.
		changed := r.changed.next()
		run, err := r.Get(ctx, member, projectName, number)
		if err != nil {
			return err
		}
		update, more, err := r.since(ctx, run.id, from)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(run, sent) {
			update.Run, sent = &run, run
		}
		if err := send(update); err != nil {
			return err
		}
		from = update.Position
		if more {
			continue
		}
		if run.State.Ended() {
			return nil
		}
		select {
		case <-changed:
		case <-beat.C:
		case <-r.stopping:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (r *Runs) since(ctx context.Context, id int64, from Position) (update Update, more bool, err error) {
	update.Position = from
	events, err := r.database.ListRunEvents(ctx, sqlc.ListRunEventsParams{RunID: id, Sequence: from.Event, Limit: updateSize})
	if err != nil {
		return Update{}, false, fmt.Errorf("read the events of run %d: %w", id, err)
	}
	for _, row := range events {
		update.Events = append(update.Events, Event{row.At, row.Event})
		update.Position.Event = row.Sequence
	}
	log, err := r.database.ListRunLog(ctx, sqlc.ListRunLogParams{RunID: id, Sequence: from.Log, Limit: updateSize})
	if err != nil {
		return Update{}, false, fmt.Errorf("read the log of run %d: %w", id, err)
	}
	var text strings.Builder
	for _, row := range log {
		text.WriteString(row.Text)
		update.Position.Log = row.Sequence
	}
	update.Log = text.String()
	return update, len(events) == updateSize || len(log) == updateSize, nil
}

// Wakes those who wait for a change of any run. All changes pass through serve, which is one process.
type bell struct {
	mu   sync.Mutex
	rung chan struct{}
}

func newBell() *bell { return &bell{rung: make(chan struct{})} }

// Closed by the next ring.
func (b *bell) next() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rung
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	close(b.rung)
	b.rung = make(chan struct{})
}
