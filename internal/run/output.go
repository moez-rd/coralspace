package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const (
	mostLog    = 5 << 20
	mostEvents = 5 << 20
	mostResult = 64 << 10
	// Of a line that says why a tool failed.
	mostError = 2000

	resultEvent = "result"
)

// What a run wrote since the batch before.
type batch struct {
	// Counts up from 1. A launcher that got no answer sends the same batch again.
	Number int32   `json:"number"`
	Events []event `json:"events"`
	Log    string  `json:"log"`
}

type event struct {
	At    time.Time       `json:"at"`
	Event json.RawMessage `json:"event"`
}

type ending struct {
	// Empty if none ever started.
	ExitCode *int32 `json:"exit_code"`
	// Why the launcher, or the kernel, stopped it. Empty if it ended by itself.
	Stopped stopped `json:"stopped"`
}

type stopped string

const (
	notStopped          stopped = ""
	stoppedByCancel     stopped = "cancel"
	stoppedOverMemory   stopped = "out_of_memory"
	stoppedOverTime     stopped = "time_limit"
	stoppedWithLauncher stopped = "interrupted"
)

var (
	errNoEvent  = errors.New("an event is a JSON object with a string `event`")
	errNoEnding = errors.New("stopped is cancel, out_of_memory, time_limit or interrupted, or is left out")
)

func (r *Runs) write(ctx context.Context, launcher string, id int64, batch batch) error {
	return r.report(ctx, launcher, id, func(queries *sqlc.Queries, run sqlc.Run) error {
		if batch.Number <= run.LastBatch {
			return nil
		}
		run.LastBatch = batch.Number
		for _, one := range batch.Events {
			if err := keep(ctx, queries, &run, one); err != nil {
				return err
			}
		}
		if err := keepLog(ctx, queries, &run, batch.Log); err != nil {
			return err
		}
		if err := queries.SetRunOutput(ctx, sqlc.SetRunOutputParams{
			ID: run.ID, LastBatch: run.LastBatch, EventCount: run.EventCount, EventBytes: run.EventBytes, EventsCut: run.EventsCut,
			LogBytes: run.LogBytes, LogCut: run.LogCut, ResultOk: run.ResultOk, ResultError: run.ResultError, Result: run.Result,
			ResultCut: run.ResultCut,
		}); err != nil {
			return fmt.Errorf("save the output of run %d: %w", id, err)
		}
		return nil
	})
}

func (r *Runs) finish(ctx context.Context, launcher string, id int64, ending ending) error {
	return r.report(ctx, launcher, id, func(queries *sqlc.Queries, run sqlc.Run) error {
		state, reason, err := outcome(ending, run.ResultOk)
		if err != nil {
			return err
		}
		var toolError string
		if reason == ToolError {
			if toolError, err = lastError(ctx, queries, run); err != nil {
				return err
			}
		}
		return r.end(ctx, queries, id, state, reason, ending.ExitCode, toolError)
	})
}

func (r *Runs) report(ctx context.Context, launcher string, id int64, do func(*sqlc.Queries, sqlc.Run) error) error {
	err := r.database.Tx(ctx, func(queries *sqlc.Queries) error {
		run, err := queries.LockRunOf(ctx, sqlc.LockRunOfParams{ID: id, Launcher: launcher})
		if errors.Is(err, db.ErrNotFound) {
			return errNotHeld
		}
		if err != nil {
			return fmt.Errorf("read run %d: %w", id, err)
		}
		return do(queries, run)
	})
	if err == nil {
		r.changed.ring()
	}
	return err
}

// The result is nil if the tool gave none.
func outcome(ending ending, resultOK *bool) (State, Reason, error) {
	exitedWell := ending.ExitCode != nil && *ending.ExitCode == 0
	// What was to stop it came too late.
	if exitedWell && resultOK != nil && *resultOK {
		return Succeeded, "", nil
	}
	switch ending.Stopped {
	case stoppedByCancel:
		return Cancelled, "", nil
	case stoppedOverMemory:
		return Failed, OutOfMemory, nil
	case stoppedOverTime:
		return Failed, TimeLimit, nil
	case stoppedWithLauncher:
		return Failed, Interrupted, nil
	case notStopped:
		if exitedWell && resultOK == nil {
			return Failed, NoResult, nil
		}
		return Failed, ToolError, nil
	}
	return "", "", errNoEnding
}

func keep(ctx context.Context, queries *sqlc.Queries, run *sqlc.Run, one event) error {
	// PostgreSQL takes valid UTF-8 only.
	text := bytes.ToValidUTF8(one.Event, []byte("\uFFFD"))
	var said struct {
		Event  *string         `json:"event"`
		Status json.RawMessage `json:"status"`
		Error  json.RawMessage `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(text, &said); err != nil || said.Event == nil {
		return errNoEvent
	}
	if *said.Event == resultEvent {
		run.ResultOk = new(string(said.Status) == `"ok"`)
		run.ResultError = textOf(said.Error)
		run.Result, run.ResultCut = said.Result, len(said.Result) > mostResult
		if run.ResultCut || string(said.Result) == "null" {
			run.Result = nil
		}
		return nil
	}
	if run.EventsCut || run.EventBytes+int64(len(text)) > mostEvents {
		run.EventsCut = true
		return nil
	}
	run.EventCount++
	run.EventBytes += int64(len(text))
	if err := queries.AddRunEvent(ctx, sqlc.AddRunEventParams{RunID: run.ID, Sequence: run.EventCount, At: one.At, Event: text}); err != nil {
		return fmt.Errorf("save an event of run %d: %w", run.ID, err)
	}
	return nil
}

func keepLog(ctx context.Context, queries *sqlc.Queries, run *sqlc.Run, text string) error {
	if text == "" || run.LogCut {
		return nil
	}
	text = withoutNUL(text)
	if room := mostLog - int(run.LogBytes); len(text) > room {
		text, run.LogCut = cut(text, room), true
	}
	run.LogBytes += int64(len(text))
	if err := queries.AddRunLog(ctx, sqlc.AddRunLogParams{RunID: run.ID, Sequence: run.LastBatch, Text: text}); err != nil {
		return fmt.Errorf("save the log of run %d: %w", run.ID, err)
	}
	return nil
}

// What the result says, or else the last line of the log.
func lastError(ctx context.Context, queries *sqlc.Queries, run sqlc.Run) (string, error) {
	if run.ResultError != nil {
		return cut(*run.ResultError, mostError), nil
	}
	// The end of a log that was cut is not where the tool failed.
	if run.LogCut {
		return "", nil
	}
	parts, err := queries.ListRunLogEnd(ctx, sqlc.ListRunLogEndParams{RunID: run.ID, Limit: 10})
	if err != nil {
		return "", fmt.Errorf("read the log of run %d: %w", run.ID, err)
	}
	var end string
	for _, part := range parts {
		end = part + end
	}
	end = strings.TrimSpace(end)
	return cut(strings.TrimSpace(end[strings.LastIndexByte(end, '\n')+1:]), mostError), nil
}

// Nil for none. A tool may send something else than a text.
func textOf(value json.RawMessage) *string {
	if len(value) == 0 || string(value) == "null" {
		return nil
	}
	var text string
	if json.Unmarshal(value, &text) != nil {
		text = string(value)
	}
	if text = withoutNUL(strings.TrimSpace(text)); text == "" {
		return nil
	}
	return &text
}

// PostgreSQL keeps no NUL in a text.
func withoutNUL(text string) string { return strings.ReplaceAll(text, "\x00", "\uFFFD") }

func cut(text string, most int) string {
	if len(text) <= most {
		return text
	}
	for most > 0 && !utf8.RuneStart(text[most]) {
		most--
	}
	return text[:most]
}
