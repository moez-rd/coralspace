package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/query"
)

// Stands for query. It keeps what it was asked.
type fakeQuery struct {
	t      *testing.T
	mu     sync.Mutex
	asked  []query.Request
	tokens []string
	answer func(w http.ResponseWriter, r *http.Request)
	// Gets a value when serve has closed a request before its end.
	closed chan struct{}
}

func (f *fakeQuery) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var wanted query.Request
	if err := json.NewDecoder(r.Body).Decode(&wanted); err != nil || r.Method != http.MethodPost || r.URL.Path != "/query" {
		f.t.Errorf("query got %s %s: %v", r.Method, r.URL, err)
	}
	// The server notices a closed connection only after the end of the body.
	_, _ = io.Copy(io.Discard, r.Body)
	f.mu.Lock()
	f.asked = append(f.asked, wanted)
	f.tokens = append(f.tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	answer := f.answer
	f.mu.Unlock()
	answer(w, r)
	if r.Context().Err() != nil {
		f.closed <- struct{}{}
	}
}

func (f *fakeQuery) mustClose() {
	f.t.Helper()
	select {
	case <-f.closed:
	case <-time.After(time.Second):
		f.t.Error("the request to query is still open after a second")
	}
}

var ids = arrow.NewSchema([]arrow.Field{{Name: "id", Type: arrow.PrimitiveTypes.Int64}}, nil)

// Streams batches with these rows, each row a JSON object.
func streamed(schema *arrow.Schema, batches ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Trailer", query.StatusTrailer+", "+query.ErrorTrailer)
		stream := ipc.NewWriter(w, ipc.WithSchema(schema))
		for _, batch := range batches {
			record, _, err := array.RecordFromJSON(memory.DefaultAllocator, schema, strings.NewReader(batch))
			if err != nil {
				panic(err)
			}
			if stream.Write(record) != nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
		}
		_ = stream.Close()
	}
}

func numbered(from, to int) string {
	var all []string
	for id := from; id < to; id++ {
		all = append(all, fmt.Sprintf(`{"id": %d}`, id))
	}
	return "[" + strings.Join(all, ",") + "]"
}

// Streams without an end.
func endless(w http.ResponseWriter, r *http.Request) {
	record, _, err := array.RecordFromJSON(memory.DefaultAllocator, ids, strings.NewReader(numbered(0, 2048)))
	if err != nil {
		panic(err)
	}
	stream := ipc.NewWriter(w, ipc.WithSchema(ids))
	for r.Context().Err() == nil {
		if stream.Write(record) != nil || http.NewResponseController(w).Flush() != nil {
			<-r.Context().Done()
		}
	}
}

func silentUntilClosed(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

type sqlResult struct {
	Columns      []struct{ Name, Type string }
	Rows         [][]any
	LimitReached string
	DurationMs   *int64
}

func (b *browser) trySQL(project string, body input) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/sql", body, nil)
}

func (b *browser) runSQL(body input) sqlResult {
	b.t.Helper()
	var result sqlResult
	if got := b.call("POST", "/api/projects/sales/sql", body, &result); got.status != http.StatusOK {
		b.t.Fatalf("run SQL = %d %s", got.status, got.body)
	}
	return result
}

// Ana owns sales, and Budi is its member. No catalog is there.
func startAsking(t *testing.T, s settings) (f *fakeQuery, platform platform, owner, member *browser) {
	t.Helper()
	f = &fakeQuery{t: t, answer: streamed(ids, numbered(1, 3)), closed: make(chan struct{}, 10)}
	s.query, s.platformAdmins = f, []string{"citra@example.test"}
	platform = start(t, s)
	admin := platform.signIn(t, citra)
	owner, member = platform.signIn(t, ana), platform.signIn(t, budi)
	admin.create("sales", "ana@example.test")
	owner.addMember("sales", "budi@example.test", "member")
	return f, platform, owner, member
}

func TestMemberRunsASelect(t *testing.T) {
	f, platform, owner, member := startAsking(t, settings{queryTimeLimit: 90 * time.Second})
	_, budi := member.me()
	result := member.runSQL(input{"sql": "SELECT id FROM lake.raw.orders"})
	if got := fmt.Sprint(result.Columns, result.Rows); got != "[{id BIGINT}] [[1] [2]]" || result.LimitReached != "" {
		t.Errorf("result = %s", got)
	}
	if result.DurationMs == nil {
		t.Error("the result does not say how long it took")
	}
	if got := f.asked[0]; got.SQL != "SELECT id FROM lake.raw.orders" || got.TimeLimitSeconds != 90 || got.ID == "" {
		t.Errorf("query was asked %+v", got)
	}
	keys, err := platform.tokens.PublicKeys(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if bearer, err := access.ReadQueryToken(f.tokens[0], keys, time.Now()); err != nil || bearer.Principal.ID.String() != budi.ID {
		t.Errorf("the token is that of %+v: %v", bearer, err)
	}

	owner.runSQL(input{"sql": "SELECT 1"})
	if f.asked[1].ID == f.asked[0].ID || f.tokens[1] == f.tokens[0] {
		t.Error("two queries have the same id or token")
	}
}

func TestOnlyMembersRunSQL(t *testing.T) {
	f, platform, owner, _ := startAsking(t, settings{})
	if got := platform.signIn(t, citra).trySQL("sales", input{"sql": "SELECT 1"}); got.status != http.StatusNotFound {
		t.Errorf("a platform admin = %d %s", got.status, got.body)
	}
	if got := platform.browser(t).trySQL("sales", input{"sql": "SELECT 1"}); got.status != http.StatusUnauthorized {
		t.Errorf("signed out = %d %s", got.status, got.body)
	}
	for name, body := range map[string]input{
		"another row limit": {"sql": "SELECT 1", "rowLimit": 5000},
		"no SQL":            {"rowLimit": 100},
		"too long":          {"sql": strings.Repeat("x", 100_001)},
	} {
		if got := owner.trySQL("sales", body); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d %s", name, got.status, got.body)
		}
	}
	if len(f.asked) > 0 {
		t.Errorf("query was asked %+v", f.asked)
	}
}

func TestSQLCanNameTheCatalogsThatItsUserMayRead(t *testing.T) {
	f := &fakeQuery{t: t, answer: streamed(ids)}
	storage := startRustFS(t)
	platform := start(t, settings{platformAdmins: []string{"citra@example.test"}, storage: storage.forServe(t), query: f})
	admin, owner, member := platform.signIn(t, citra), platform.signIn(t, ana), platform.signIn(t, budi)
	for _, project := range []string{"sales", "finance"} {
		admin.create(project, "ana@example.test")
		owner.createCatalog(project, "lake")
	}
	owner.createCatalog("sales", "archive")
	id := owner.addMember("sales", "budi@example.test", "member").ID
	catalogs := func(who *browser) string {
		t.Helper()
		who.runSQL(input{"sql": "SELECT 1"})
		var named []string
		buckets := map[string]bool{}
		for _, one := range f.asked[len(f.asked)-1].Catalogs {
			named = append(named, one.Name+"="+one.Warehouse)
			buckets[one.Bucket] = one.Bucket != ""
		}
		if len(buckets) != len(named) || buckets[""] {
			t.Errorf("the buckets are %v", buckets)
		}
		return strings.Join(named, " ")
	}
	if got := catalogs(owner); got != "archive=sales/archive lake=sales/lake" {
		t.Errorf("an owner's = %q", got)
	}
	if got := catalogs(member); got != "" {
		t.Errorf("without a grant = %q", got)
	}
	owner.give("sales", id, "read", "lake.raw.orders")
	if got := catalogs(member); got != "lake=sales/lake" {
		t.Errorf("with a grant on a table = %q", got)
	}
}

func TestResultEndsAtItsRowLimit(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	for limit, body := range map[int]input{
		100:    {"sql": "FROM big", "rowLimit": 100},
		1_000:  {"sql": "FROM big"},
		10_000: {"sql": "FROM big", "rowLimit": 10_000},
	} {
		f.answer = endless
		if got := owner.runSQL(body); len(got.Rows) != limit || got.LimitReached != "rows" {
			t.Errorf("%d rows, limit reached: %q, want %d", len(got.Rows), got.LimitReached, limit)
		}
		f.mustClose()
	}
	f.answer = streamed(ids, numbered(0, 60), numbered(60, 100))
	if got := owner.runSQL(input{"sql": "FROM big", "rowLimit": 100}); len(got.Rows) != 100 || got.LimitReached != "" {
		t.Errorf("of as many rows as the limit: %d rows, limit reached: %q", len(got.Rows), got.LimitReached)
	}
	f.answer = streamed(ids, numbered(0, 60), numbered(60, 101))
	if got := owner.runSQL(input{"sql": "FROM big", "rowLimit": 100}); len(got.Rows) != 100 || got.LimitReached != "rows" {
		t.Errorf("of one row more: %d rows, limit reached: %q", len(got.Rows), got.LimitReached)
	}
}

func TestResultWithoutRowsHasItsColumns(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	f.answer = streamed(ids)
	got := owner.trySQL("sales", input{"sql": "SELECT id FROM none"})
	if !strings.Contains(got.body, `"columns":[{"name":"id","type":"BIGINT"}],"rows":[],`) || strings.Contains(got.body, "limitReached") {
		t.Errorf("result = %s", got.body)
	}
}

func TestResultEndsAtSixtyFourMegabytes(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	notes := arrow.NewSchema([]arrow.Field{{Name: "note", Type: arrow.BinaryTypes.String}}, nil)
	f.answer = func(w http.ResponseWriter, r *http.Request) {
		// So that each row, with its brackets and its comma, takes 1 MiB.
		streamed(notes, slicesOf(70, `[{"note": "`+strings.Repeat("x", 1<<20-5)+`"}]`)...)(w, r)
		<-r.Context().Done()
	}
	got := owner.runSQL(input{"sql": "FROM notes"})
	if len(got.Rows) != 64 || got.LimitReached != "bytes" {
		t.Errorf("%d rows, limit reached: %q", len(got.Rows), got.LimitReached)
	}
	f.mustClose()
}

func slicesOf(n int, one string) []string {
	all := make([]string, n)
	for i := range all {
		all[i] = one
	}
	return all
}

func TestValuesThatJSONWouldSpoilAreText(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		{Name: "amount", Type: &arrow.Decimal128Type{Precision: 12, Scale: 2}},
		{Name: "at", Type: &arrow.TimestampType{Unit: arrow.Microsecond, TimeZone: "UTC"}},
		{Name: "note", Type: arrow.BinaryTypes.String},
	}, nil)
	f.answer = streamed(schema, `[
		{"id": 9007199254740991, "amount": "10.50", "at": "2026-12-30T10:10:00.25Z", "note": "<a> & \"b\"\n"},
		{"id": 9007199254740992, "amount": "0.00", "at": "1969-12-31T23:59:59Z", "note": ""},
		{"id": -9223372036854775808, "amount": "-0.01", "at": "2026-12-30T00:00:00Z", "note": "é"},
		{"id": null, "amount": "1", "at": "2026-12-30T00:00:00Z", "note": "null"}
	]`)
	got := owner.trySQL("sales", input{"sql": "FROM orders"})
	var answer struct {
		Columns json.RawMessage
		Rows    json.RawMessage
	}
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil {
		t.Fatal(got.status, got.body)
	}
	if want := `[{"name":"id","type":"BIGINT"},{"name":"amount","type":"DECIMAL(12,2)"},{"name":"at","type":"TIMESTAMP WITH TIME ZONE"},{"name":"note","type":"VARCHAR"}]`; string(answer.Columns) != want {
		t.Errorf("columns = %s", answer.Columns)
	}
	want := `[[9007199254740991,"10.50","2026-12-30 10:10:00.25+00:00","<a> & \"b\"\n"],` +
		`["9007199254740992","0.00","1969-12-31 23:59:59+00:00",""],` +
		`["-9223372036854775808","-0.01","2026-12-30 00:00:00+00:00","é"],` +
		`[null,"1.00","2026-12-30 00:00:00+00:00","null"]]`
	if string(answer.Rows) != want {
		t.Errorf("rows = %s\nwant   %s", answer.Rows, want)
	}
}

func TestReasonWithoutAResultIsTheOneOfQuery(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	const ours = "the request failed; the log of serve says why"
	for status, want := range map[int]struct {
		status int
		reason string
	}{
		http.StatusForbidden:           {http.StatusForbidden, "said by query\nLINE 1: é"},
		http.StatusBadRequest:          {http.StatusBadRequest, "said by query\nLINE 1: é"},
		http.StatusServiceUnavailable:  {http.StatusServiceUnavailable, "said by query\nLINE 1: é"},
		http.StatusGatewayTimeout:      {http.StatusGatewayTimeout, "said by query\nLINE 1: é"},
		http.StatusUnauthorized:        {http.StatusInternalServerError, ours},
		http.StatusInternalServerError: {http.StatusInternalServerError, ours},
	} {
		for when, answer := range map[string]func(http.ResponseWriter, *http.Request){
			"before the first rows": func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "said by query\nLINE 1: é", status)
			},
			"after the first rows": func(w http.ResponseWriter, r *http.Request) {
				streamed(ids, numbered(0, 10))(w, r)
				w.Header().Set(query.StatusTrailer, fmt.Sprint(status))
				w.Header().Set(query.ErrorTrailer, url.PathEscape("said by query\nLINE 1: é"))
			},
		} {
			f.answer = answer
			mustBe(t, owner.trySQL("sales", input{"sql": "SELECT 1"}), want.status, want.reason, "")
			if t.Failed() {
				t.Fatalf("for %d %s", status, when)
			}
		}
	}
}

func TestQueryThatIsGoneFailsTheRequest(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request){
		"before the first rows": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"after the first rows": func(w http.ResponseWriter, r *http.Request) {
			streamed(ids, numbered(0, 10))(w, r)
			panic(http.ErrAbortHandler)
		},
		"with an answer that is not Arrow": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
	} {
		f.answer = answer
		if got := owner.trySQL("sales", input{"sql": "SELECT 1"}); got.status != http.StatusInternalServerError {
			t.Errorf("%s = %d %s", name, got.status, got.body)
		}
	}
	f.answer = streamed(ids)
	owner.runSQL(input{"sql": "SELECT 1"})
}

// Runs SQL that lasts until the function that it returns is called, as if the tab were closed.
func (b *browser) hold(f *fakeQuery) (closeTab func()) {
	b.t.Helper()
	f.mu.Lock()
	before := len(f.asked)
	f.answer = silentUntilClosed
	f.mu.Unlock()
	ctx, stop := context.WithCancel(b.t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.platform.url+"/api/projects/sales/sql", strings.NewReader(`{"sql": "SELECT 1"}`))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header = http.Header{"Origin": {b.platform.url}, "Content-Type": {"application/json"}}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if res, err := b.client.Do(req); err == nil {
			_ = res.Body.Close()
			b.t.Errorf("SQL that should go on = %s", res.Status)
		}
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		f.mu.Lock()
		arrived := len(f.asked) > before
		f.mu.Unlock()
		if arrived {
			break
		}
		if time.Now().After(deadline) {
			b.t.Fatal("the SQL did not reach query")
		}
	}
	return func() {
		stop()
		<-ended
	}
}

func TestClosedRequestEndsItsQuery(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{queriesPerPrincipal: 1})
	closeTab := owner.hold(f)
	closeTab()
	f.mustClose()
	f.answer = streamed(ids)
	owner.runSQL(input{"sql": "SELECT 1"})
}

func TestQueriesAtOnceHaveALimit(t *testing.T) {
	f, platform, owner, member := startAsking(t, settings{queriesPerPrincipal: 2, queriesPerProject: 3})
	platform.signIn(t, citra).create("finance", "ana@example.test")
	mustBeBusy := func(got page, reason string) {
		t.Helper()
		mustBe(t, got, http.StatusServiceUnavailable, reason, "")
	}
	first, second := owner.hold(f), owner.hold(f)
	const mine = "you already run 2 queries, the most that one user can at once; try again when one has ended"
	started := time.Now()
	mustBeBusy(owner.trySQL("sales", input{"sql": "SELECT 1"}), mine)
	mustBeBusy(owner.trySQL("finance", input{"sql": "SELECT 1"}), mine)
	if waited := time.Since(started); waited > time.Second {
		t.Errorf("the answer took %s", waited)
	}

	third := member.hold(f)
	mustBeBusy(member.trySQL("sales", input{"sql": "SELECT 1"}), "the project already runs 3 queries, the most that it can at once; try again soon")
	first()
	f.mustClose()
	fourth := member.hold(f)
	for _, closeTab := range []func(){second, third, fourth} {
		closeTab()
		f.mustClose()
	}
	f.answer = streamed(ids)
	owner.runSQL(input{"sql": "SELECT 1"})
	member.runSQL(input{"sql": "SELECT 1"})
}

type safeBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *safeBuffer) Write(line []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(line)
}

func (b *safeBuffer) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.text.Reset()
	return b.text.String()
}

func TestLogTellsOfSQLButNotWhatItSays(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	_, ana := owner.me()
	var logged safeBuffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(before)
	fails := func(status int) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "LINE 1: 'Budi Santoso'", status) }
	}
	for outcome, answer := range map[string]func(http.ResponseWriter, *http.Request){
		"succeeded":      streamed(ids, numbered(0, 3)),
		"failed":         fails(http.StatusBadRequest),
		"refused":        fails(http.StatusForbidden),
		"busy":           fails(http.StatusServiceUnavailable),
		`"time limit"`:   fails(http.StatusGatewayTimeout),
		"error":          func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"cancelled":      silentUntilClosed,
		"refused by API": nil,
	} {
		f.answer = answer
		switch outcome {
		case "refused by API":
			owner.trySQL("sales", input{"sql": "SELECT 'Budi Santoso'", "rowLimit": 7})
			if text := logged.take(); strings.Contains(text, "Santoso") {
				t.Errorf("the log tells what was asked: %s", text)
			}
			continue
		case "cancelled":
			owner.hold(f)()
			f.mustClose()
			time.Sleep(100 * time.Millisecond)
		default:
			owner.trySQL("sales", input{"sql": "SELECT 'Budi Santoso'"})
		}
		text, asked := logged.take(), f.asked[len(f.asked)-1]
		rows := "rows=0"
		if outcome == "succeeded" {
			rows = "rows=3"
		}
		for _, part := range []string{"query=" + asked.ID, "principal=" + ana.ID, "project=", "duration=", rows, "outcome=" + outcome} {
			if !strings.Contains(text, part) {
				t.Errorf("%s: the log lacks %s: %s", outcome, part, text)
			}
		}
		if strings.Contains(text, "Santoso") {
			t.Errorf("the log tells what was asked: %s", text)
		}
	}
}

func TestNestedValuesKeepTheirShape(t *testing.T) {
	f, _, owner, _ := startAsking(t, settings{})
	f.answer = streamed(arrow.NewSchema([]arrow.Field{
		{Name: "tags", Type: arrow.ListOf(arrow.PrimitiveTypes.Int64), Nullable: true},
		{Name: "line", Type: arrow.StructOf(arrow.Field{Name: "sku", Type: arrow.BinaryTypes.String}, arrow.Field{Name: "price", Type: &arrow.Decimal128Type{Precision: 4, Scale: 1}})},
	}, nil), `[{"tags": [1, null, 9007199254740993], "line": {"sku": "a", "price": "1.5"}}, {"tags": null, "line": {"sku": "b", "price": "2"}}]`)
	got := owner.runSQL(input{"sql": "FROM lines"})
	want := [][]any{
		{[]any{1.0, nil, "9007199254740993"}, map[string]any{"sku": "a", "price": "1.5"}},
		{nil, map[string]any{"sku": "b", "price": "2.0"}},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %v, want %v", got.Rows, want)
	}
	if got.Columns[0].Type != "BIGINT[]" || got.Columns[1].Type != "STRUCT(sku VARCHAR, price DECIMAL(4,1))" {
		t.Errorf("columns = %v", got.Columns)
	}
}
