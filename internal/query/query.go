//go:build cgo && duckdb_arrow

package query

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/util"
	"github.com/duckdb/duckdb-go/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/memory"
)

const (
	longestWait = 10 * time.Second
	maxRequest  = 1 << 20
	// For the trailer, once the time limit has ended a query whose reader is slow.
	writeGrace = 5 * time.Second
	openAgain  = time.Second
	// Of what is sent at once, so that no reader has to hold much more than it wants. One row may be larger.
	pieceSize = 4 << 20
)

type Settings struct {
	CatalogURL, KeysURL *url.URL
	// The proxy by which DuckDB reaches all but the hosts in the environment variable NO_PROXY.
	Egress *url.URL
	// The CAs that DuckDB trusts.
	CAFile           string
	ExtensionsFolder string
	// Holds the temporary files of queries, and nothing else.
	TempFolder string
	// Of all queries together, and of one.
	Memory, MemoryPerQuery memory.Amount
	// The temporary files of one query.
	TempSize memory.Amount
}

func (s *Settings) ParseSizes(all, perQuery, temp string) error {
	for _, size := range []struct {
		key, text string
		into      *memory.Amount
	}{
		{"query.memory", all, &s.Memory},
		{"query.memory_per_query", perQuery, &s.MemoryPerQuery},
		{"query.temp_size", temp, &s.TempSize},
	} {
		var err error
		if *size.into, err = memory.Parse(size.text); err != nil {
			return fmt.Errorf("%s: %w", size.key, err)
		}
	}
	return nil
}

type Queries struct {
	settings Settings
	keys     *keys
	// Holds one value for each query that runs.
	slots chan struct{}
	ready chan *instance
	stop  context.CancelFunc
	fill  sync.WaitGroup
}

func New(ctx context.Context, settings Settings) (*Queries, error) {
	// A fifth is left for what DuckDB does not count, and for instances that wait for a query.
	slots := int(settings.Memory) * 8 / 10 / int(settings.MemoryPerQuery)
	if slots < 1 {
		return nil, fmt.Errorf("query.memory: %s is too little for a query with %s: a fifth is kept free", settings.Memory, settings.MemoryPerQuery)
	}
	if err := empty(settings.TempFolder); err != nil {
		return nil, fmt.Errorf("remove old temporary files: %w", err)
	}
	// Before any query comes: if this one does not open, none does.
	first, err := open(ctx, settings)
	if err != nil {
		return nil, err
	}
	q := &Queries{
		settings: settings,
		keys:     &keys{url: settings.KeysURL.String()},
		slots:    make(chan struct{}, slots),
		ready:    make(chan *instance, slots-1),
	}
	if err := q.keys.fetch(ctx); err != nil {
		slog.WarnContext(ctx, "no keys yet; the first query asks again", "error", err)
	}
	ctx, q.stop = context.WithCancel(context.WithoutCancel(ctx))
	q.fill.Go(func() { q.keepReady(ctx, first) })
	slog.InfoContext(ctx, "query is ready", "queries_at_once", slots, "memory_per_query", settings.MemoryPerQuery.String())
	return q, nil
}

// A process that was killed leaves its files behind.
func empty(folder string) error {
	old, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, one := range old {
		if err := os.RemoveAll(filepath.Join(folder, one.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (q *Queries) keepReady(ctx context.Context, next *instance) {
	for {
		select {
		case q.ready <- next:
		case <-ctx.Done():
			q.end(next)
			return
		}
		var err error
		for next, err = open(ctx, q.settings); err != nil; next, err = open(ctx, q.settings) {
			if ctx.Err() != nil {
				return
			}
			slog.ErrorContext(ctx, "no DuckDB for the next query", "error", err)
			select {
			case <-time.After(openAgain):
			case <-ctx.Done():
				return
			}
		}
	}
}

func (q *Queries) end(used *instance) {
	if err := used.close(); err != nil {
		slog.Error("close DuckDB", "error", err)
	}
}

// For when no query runs any more.
func (q *Queries) Close() {
	q.stop()
	q.fill.Wait()
	for {
		select {
		case one := <-q.ready:
			q.end(one)
		default:
			return
		}
	}
}

func (q *Queries) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("POST /query", q.answer)
	return mux
}

// Why a query has no rows, or not all.
type refusal struct {
	status  int
	outcome string
	reason  string
	// For the log alone, since it may tell of more than the user's own data.
	cause error
}

func (r *refusal) Error() string { return r.reason }

var errBusy = &refusal{status: http.StatusServiceUnavailable, outcome: "busy", reason: "every place for a query is taken; try again soon"}

// For what is no fault of the SQL.
func failed(cause error) *refusal {
	return &refusal{http.StatusInternalServerError, "error", "the query failed; the log of query says why", cause}
}

func (q *Queries) answer(w http.ResponseWriter, r *http.Request) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		unauthorized(w, "send the token of a query as a bearer token")
		return
	}
	bearer, err := q.keys.check(r.Context(), token)
	switch {
	case errors.Is(err, access.ErrBadToken), errors.Is(err, access.ErrUnknownKey):
		unauthorized(w, access.ErrBadToken.Error())
		return
	case err != nil:
		slog.ErrorContext(r.Context(), "check a token", "error", err)
		_ = answerRefusal(w, failed(err))
		return
	}
	// Read to its end, or the server does not notice when the connection closes.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		http.Error(w, "a query has at most 1 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	var wanted Request
	if err == nil {
		err = json.Unmarshal(body, &wanted)
	}
	if err == nil && wanted.TimeLimitSeconds < 1 {
		err = errors.New("time_limit_seconds is at least 1")
	}
	if err != nil {
		http.Error(w, "the request cannot be read: "+err.Error(), http.StatusBadRequest)
		return
	}

	started := time.Now()
	rows, err := q.run(w, r, token, wanted)
	// Never the SQL, nor DuckDB's reason, which quotes it: both may hold what only the user may see.
	log := slog.With("query", wanted.ID, "principal", bearer.Principal.ID, "project", bearer.Project,
		"duration", time.Since(started).Round(time.Millisecond), "rows", rows)
	refused, _ := errors.AsType[*refusal](err)
	switch {
	case refused == nil:
		log.InfoContext(r.Context(), "query ended", "outcome", "succeeded")
	case refused.cause == nil:
		log.InfoContext(r.Context(), "query ended", "outcome", refused.outcome)
	default:
		log.ErrorContext(r.Context(), "query ended", "outcome", refused.outcome, "error", refused.cause)
	}
}

func unauthorized(w http.ResponseWriter, reason string) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, reason, http.StatusUnauthorized)
}

func (q *Queries) run(w http.ResponseWriter, r *http.Request, token string, wanted Request) (rows int64, err error) {
	opened, err := q.take(r.Context())
	if err != nil {
		return 0, answerRefusal(w, explain(r.Context(), err, 0))
	}
	// The place is free only once the memory is.
	defer func() { <-q.slots }()
	defer q.end(opened)

	limit := time.Duration(wanted.TimeLimitSeconds) * time.Second
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	reader, err := q.start(ctx, opened, token, wanted)
	if err != nil {
		return 0, answerRefusal(w, explain(ctx, err, limit))
	}
	defer func() {
		// First: a reader that is released before its end runs the rest of the query.
		cancel()
		reader.Release()
	}()

	// DuckDB runs the query as its rows are read, so most of what can fail does so here.
	more := reader.Next()
	if err := reader.Err(); err != nil {
		return 0, answerRefusal(w, explain(ctx, err, limit))
	}
	control := http.NewResponseController(w)
	if err := control.SetWriteDeadline(time.Now().Add(limit + writeGrace)); err != nil {
		return 0, answerRefusal(w, explain(ctx, failed(err), limit))
	}
	// The deadline would hold for the next request too.
	w.Header().Set("Connection", "close")
	w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
	w.Header().Set("Trailer", StatusTrailer+", "+ErrorTrailer)
	stream := ipc.NewWriter(w, ipc.WithSchema(reader.Schema()))
	for ; more; more = reader.Next() {
		for piece := range pieces(reader.RecordBatch()) {
			err := stream.Write(piece)
			if err == nil {
				err = control.Flush()
			}
			if err != nil {
				// The reader is gone, or too slow for the time limit.
				cancel()
				return rows, explain(ctx, err, limit)
			}
			rows += piece.NumRows()
		}
	}
	if err := reader.Err(); err != nil {
		refused := explain(ctx, err, limit)
		w.Header().Set(StatusTrailer, strconv.Itoa(refused.status))
		w.Header().Set(ErrorTrailer, inTrailer(refused.reason))
		return rows, refused
	}
	// Its last bytes tell the reader that the result is whole.
	if err := stream.Close(); err != nil {
		cancel()
		return rows, explain(ctx, err, limit)
	}
	return rows, nil
}

// A header has one line, and the reasons of DuckDB have more. Go reads no trailers over 4 KiB.
func inTrailer(reason string) string {
	const longest = 1000
	if len(reason) > longest {
		reason = strings.ToValidUTF8(reason[:longest], "") + "…"
	}
	return url.PathEscape(reason)
}

func pieces(batch arrow.RecordBatch) iter.Seq[arrow.RecordBatch] {
	return func(yield func(arrow.RecordBatch) bool) {
		rows := batch.NumRows()
		step := max(1, rows*pieceSize/max(pieceSize, util.TotalRecordSize(batch)))
		for from := int64(0); from < rows; from += step {
			piece := batch.NewSlice(from, min(rows, from+step))
			goOn := yield(piece)
			piece.Release()
			if !goOn {
				return
			}
		}
	}
}

func answerRefusal(w http.ResponseWriter, refused *refusal) error {
	http.Error(w, refused.reason, refused.status)
	return refused
}

// Waits for a place, and for a DuckDB. The time limit of the query starts after it.
func (q *Queries) take(ctx context.Context) (*instance, error) {
	waiting, cancel := context.WithTimeoutCause(ctx, longestWait, errBusy)
	defer cancel()
	select {
	case q.slots <- struct{}{}:
	case <-waiting.Done():
		return nil, context.Cause(waiting)
	}
	select {
	case opened := <-q.ready:
		return opened, nil
	case <-waiting.Done():
		<-q.slots
		return nil, context.Cause(waiting)
	}
}

func (q *Queries) start(ctx context.Context, opened *instance, token string, wanted Request) (array.RecordReader, error) {
	catalogURL := q.settings.CatalogURL.String()
	if err := opened.lock(ctx, catalogURL, wanted.Catalogs); err != nil {
		return nil, failed(fmt.Errorf("lock DuckDB: %w", err))
	}
	if err := opened.check(ctx, wanted.SQL); err != nil {
		return nil, err
	}
	if err := opened.attach(ctx, catalogURL, token, wanted.Catalogs); err != nil {
		return nil, failed(fmt.Errorf("attach the catalogs: %w", err))
	}
	arrow, err := duckdb.NewArrowFromConn(opened.conn)
	if err != nil {
		return nil, failed(err)
	}
	return arrow.QueryContext(duckdb.WithStreamingResults(ctx), wanted.SQL)
}

func explain(ctx context.Context, err error, limit time.Duration) *refusal {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &refusal{status: http.StatusGatewayTimeout, outcome: "time limit", reason: fmt.Sprintf("the query took longer than its time limit of %s", limit)}
	}
	if ctx.Err() != nil {
		return &refusal{status: http.StatusBadRequest, outcome: "cancelled", reason: "the connection was closed"}
	}
	if refused, ok := errors.AsType[*refusal](err); ok {
		return refused
	}
	if errors.Is(err, errOnlySelect) {
		return &refusal{status: http.StatusForbidden, outcome: "refused", reason: err.Error()}
	}
	return &refusal{status: http.StatusBadRequest, outcome: "failed", reason: err.Error()}
}
