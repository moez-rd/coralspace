package sql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/apache/arrow-go/v18/arrow/ipc"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/query"
)

const (
	// Of a result as JSON.
	maxBytes = 64 << 20
	// What query may take beyond the time limit: it waits up to 10 s for a place, and ends the query itself.
	queryGrace = 20 * time.Second
	maxReason  = 64 << 10
)

type Settings struct {
	// Where serve reaches query.
	URL       *url.URL
	TimeLimit time.Duration
	// How many run at once.
	PerPrincipal, PerProject int
}

// The SQL of users, which query runs.
type Queries struct {
	catalogs *catalog.Catalogs
	tokens   *access.Tokens
	settings Settings
	client   http.Client
	mu       sync.Mutex
	// How many run now, by the id of a user and by that of a project.
	running map[uuid.UUID]int
}

type Limit string

const (
	RowLimit  Limit = "rows"
	ByteLimit Limit = "bytes"
)

type Result struct {
	Columns []Column
	// A JSON array with an array for each row.
	Rows json.RawMessage
	// Why there are more rows than these. Empty if there are none.
	Reached Limit
	Took    time.Duration
}

type Column struct {
	Name string
	Type string
}

type Outcome string

const (
	succeeded Outcome = "succeeded"
	broken    Outcome = "error"
	Busy      Outcome = "busy"
	// The statement is not one that may run.
	Refused Outcome = "refused"
	// A fault of the SQL.
	Failed    Outcome = "failed"
	TimeLimit Outcome = "time limit"
	Cancelled Outcome = "cancelled"
)

// Why there is no result, for the user alone: the reason may quote the SQL and the data, which no log may hold.
type Failure struct {
	Outcome Outcome
	Reason  string
}

func (f *Failure) Error() string { return f.Reason }

func New(catalogs *catalog.Catalogs, tokens *access.Tokens, settings Settings) *Queries {
	return &Queries{
		catalogs: catalogs, tokens: tokens, settings: settings,
		// Without the proxy of the environment: it is for what lies outside.
		client:  http.Client{Transport: &http.Transport{DisableCompression: true}},
		running: map[uuid.UUID]int{},
	}
}

// Runs one SELECT as the user. Ending the context ends the query.
func (q *Queries) Run(ctx context.Context, user access.User, projectName, text string, rowLimit int) (Result, error) {
	in, readable, err := q.catalogs.ForQuery(ctx, user, projectName)
	if err != nil {
		return Result{}, err
	}
	wanted := query.Request{
		ID: uuid.New().String(), SQL: text, TimeLimitSeconds: int((q.settings.TimeLimit + time.Second - 1) / time.Second), Catalogs: readable,
	}
	started := time.Now()
	result, rows, err := q.run(ctx, user.ID, in.ID, wanted, rowLimit)
	result.Took = time.Since(started)
	if err != nil && ctx.Err() != nil {
		err = &Failure{Cancelled, "the request was closed"}
	}

	outcome := succeeded
	log := slog.With("query", wanted.ID, "principal", user.ID, "project", in.ID, "duration", result.Took.Round(time.Millisecond), "rows", rows)
	if failure, ok := errors.AsType[*Failure](err); ok {
		outcome = failure.Outcome
	} else if err != nil {
		log.ErrorContext(ctx, "SQL ended", "outcome", broken, "error", err)
		return Result{}, err
	}
	log.InfoContext(ctx, "SQL ended", "outcome", outcome)
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func (q *Queries) run(ctx context.Context, user, project uuid.UUID, wanted query.Request, rowLimit int) (Result, int, error) {
	if err := q.take(user, project); err != nil {
		return Result{}, 0, err
	}
	defer q.free(user, project)
	// At the end it also closes the connection, which ends a query that has more rows.
	ctx, cancel := context.WithTimeoutCause(ctx, q.settings.TimeLimit+queryGrace, &Failure{TimeLimit, fmt.Sprintf("the query took longer than its time limit of %s", q.settings.TimeLimit)})
	defer cancel()
	result, rows, err := q.ask(ctx, user, project, wanted, rowLimit)
	if late, ok := errors.AsType[*Failure](context.Cause(ctx)); ok && err != nil {
		err = late
	}
	return result, rows, err
}

func (q *Queries) take(user, project uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if most := q.settings.PerPrincipal; q.running[user] >= most {
		return &Failure{Busy, fmt.Sprintf("you already run %s, the most that one user can at once; try again when one has ended", queries(most))}
	}
	if most := q.settings.PerProject; q.running[project] >= most {
		return &Failure{Busy, fmt.Sprintf("the project already runs %s, the most that it can at once; try again soon", queries(most))}
	}
	q.running[user]++
	q.running[project]++
	return nil
}

func queries(n int) string {
	if n == 1 {
		return "1 query"
	}
	return strconv.Itoa(n) + " queries"
}

func (q *Queries) free(user, project uuid.UUID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, id := range []uuid.UUID{user, project} {
		if q.running[id]--; q.running[id] == 0 {
			delete(q.running, id)
		}
	}
}

func (q *Queries) ask(ctx context.Context, user, project uuid.UUID, wanted query.Request, rowLimit int) (result Result, rows int, err error) {
	token, err := q.tokens.IssueToQuery(ctx, project, user, q.settings.TimeLimit)
	if err != nil {
		return Result{}, 0, err
	}
	body, err := json.Marshal(wanted)
	if err != nil {
		return Result{}, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.settings.URL.JoinPath("query").String(), bytes.NewReader(body))
	if err != nil {
		return Result{}, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := q.client.Do(req)
	if err != nil {
		return Result{}, 0, fmt.Errorf("reach query: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		reason, err := io.ReadAll(io.LimitReader(res.Body, maxReason))
		if err != nil {
			return Result{}, 0, fmt.Errorf("read why query has no rows: %w", err)
		}
		return Result{}, 0, explain(res.StatusCode, strings.TrimSpace(string(reason)))
	}

	stream, err := ipc.NewReader(res.Body)
	if err != nil {
		return Result{}, 0, fmt.Errorf("read the rows of query: %w", err)
	}
	defer stream.Release()
	for _, field := range stream.Schema().Fields() {
		result.Columns = append(result.Columns, Column{field.Name, typeOf(field)})
	}
	list := rowList{limit: rowLimit}
	for result.Reached == "" && stream.Next() {
		result.Reached = list.add(stream.RecordBatch())
	}
	result.Rows = list.json()
	if result.Reached != "" {
		return result, list.count, nil
	}
	err = stream.Err()
	if err == nil {
		// The trailers come after the last bytes.
		_, err = io.Copy(io.Discard, res.Body)
	}
	if err != nil {
		return Result{}, list.count, fmt.Errorf("read the rows of query: %w", err)
	}
	if status := res.Trailer.Get(query.StatusTrailer); status != "" {
		code, _ := strconv.Atoi(status)
		reason, err := url.PathUnescape(res.Trailer.Get(query.ErrorTrailer))
		if err != nil {
			return Result{}, list.count, fmt.Errorf("read why query has no more rows: %w", err)
		}
		return Result{}, list.count, explain(code, reason)
	}
	return result, list.count, nil
}

func explain(status int, reason string) error {
	switch status {
	case http.StatusForbidden:
		return &Failure{Refused, reason}
	case http.StatusBadRequest:
		return &Failure{Failed, reason}
	case http.StatusServiceUnavailable:
		return &Failure{Busy, reason}
	case http.StatusGatewayTimeout:
		return &Failure{TimeLimit, reason}
	}
	return fmt.Errorf("query answered %d: %s", status, reason)
}
