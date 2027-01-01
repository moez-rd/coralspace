//go:build cgo && duckdb_arrow

package query_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/moez-rd/coralspace/internal/sql"
)

// The result as serve makes it of what query answers.
func (q queries) result(l lake, text string, rowLimit int) (sql.Result, error) {
	q.t.Helper()
	address, err := url.Parse(q.url)
	if err != nil {
		q.t.Fatal(err)
	}
	reading := sql.New(l.platform.catalogs, l.platform.tokens, sql.Settings{URL: address, TimeLimit: time.Minute, PerPrincipal: 9, PerProject: 9})
	return reading.Run(q.t.Context(), l.platform.owner, l.name, text, rowLimit)
}

func (q queries) mustResult(l lake, text string) (columns []sql.Column, rows [][]any) {
	q.t.Helper()
	got, err := q.result(l, text, 1000)
	if err != nil {
		q.t.Fatalf("%s: %v", text, err)
	}
	if err := json.Unmarshal(got.Rows, &rows); err != nil {
		q.t.Fatalf("%s: %v", text, err)
	}
	return got.Columns, rows
}

func TestEveryTypeKeepsItsNameAndItsExactValue(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	const all = `(SELECT * REPLACE (time_tz::TIMETZ AS time_tz), 9007199254740993 AS past_exact, sum(1) OVER () AS total,
		INTERVAL '-1 month -2 days -3.5 seconds' AS back, 0::DECIMAL(9,2) AS nothing, '{"a": 9007199254740993}'::JSON AS json,
		'2026-12-30 10:10:00.25+07'::TIMESTAMPTZ AS at, '-0044-03-15 12:00:00'::TIMESTAMP AS ides, '24:00:00'::TIME AS midnight,
		'-5'::BIGNUM AS below, '23:59:59.5-05:30'::TIMETZ AS west, 'infinity'::DATE AS never
		FROM test_all_types())`
	columns, rows := q.mustResult(sales, "FROM "+all)
	_, types := q.mustResult(sales, "SELECT typeof(COLUMNS(*)) FROM "+all+" LIMIT 1")
	_, texts := q.mustResult(sales, "SELECT COLUMNS(*)::VARCHAR FROM "+all)
	if len(rows) != 3 || len(texts) != 3 {
		t.Fatalf("%d and %d rows", len(rows), len(texts))
	}
	for i, column := range columns {
		want := types[0][i].(string)
		switch {
		case strings.HasPrefix(want, "ENUM("):
			want = "ENUM"
		case want == "TUPLE(INTEGER, VARCHAR)":
			want = "STRUCT(element1 INTEGER, element2 VARCHAR)"
		case want == "STRUCT":
			want = "STRUCT()"
		}
		// It quotes a name that is also a word of SQL.
		want = strings.ReplaceAll(want, "\"name\"", "name")
		if column.Type != want {
			t.Errorf("the type of %s = %s, want %s", column.Name, column.Type, want)
		}
		for row := range rows {
			got, want := rows[row][i], texts[row][i]
			if want == nil || got == nil {
				if got != want {
					t.Errorf("%s = %v, want %v", column.Name, got, want)
				}
				continue
			}
			written := fmt.Sprint(got)
			switch number := got.(type) {
			case float64:
				if strings.HasPrefix(column.Type, "FLOAT") || column.Type == "DOUBLE" {
					continue
				}
				written = fmt.Sprintf("%.0f", number)
			case []any, map[string]any:
				continue
			}
			// Its bytes, where DuckDB writes the shape.
			if column.Type == "GEOMETRY" {
				continue
			}
			expected := want.(string)
			if strings.Contains(column.Type, "TIME ZONE") || column.Type == "TIMESTAMPTZ_NS" {
				expected = withMinutes(expected)
			}
			if written != expected {
				t.Errorf("%s %s = %q, want %q", column.Name, column.Type, written, expected)
			}
		}
	}
}

// DuckDB leaves the minutes of an offset out when they are 0. Browsers do not read such a time.
func withMinutes(written string) string {
	at := strings.LastIndexAny(written, "+-")
	if at > 0 && len(written)-at == 3 {
		return written + ":00"
	}
	return written
}

func TestNestedValuesAreExactToo(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	for text, want := range map[string]string{
		"SELECT [9007199254740993, NULL]":   `["9007199254740993",null]`,
		"SELECT [1.50, 2]::DECIMAL(4,2)[2]": `["1.50","2.00"]`,
		"SELECT {'id': 1, 'at': DATE '2026-12-30', 'big': 170141183460469231731687303715884105727}": `{"id":1,"at":"2026-12-30","big":"170141183460469231731687303715884105727"}`,
		"SELECT MAP {1: 'a', 2: NULL}":                         `{"1":"a","2":null}`,
		"SELECT MAP {'x \"y\"': [true]}":                       `{"x \"y\"":[true]}`,
		"SELECT union_value(num := 2)":                         `2`,
		"SELECT ['nan'::DOUBLE, '-inf', 0.1]":                  `["nan","-inf",0.1]`,
		"SELECT 0.1::FLOAT":                                    `0.1`,
		"SELECT [uuid '6c19057c-940c-48f3-81fc-16e64cfb6b92']": `["6c19057c-940c-48f3-81fc-16e64cfb6b92"]`,
		"SELECT {'a': 9007199254740993}::VARIANT":              `"{\"a\":9007199254740993}"`,
	} {
		got, err := q.result(sales, text, 100)
		if err != nil || string(got.Rows) != "[["+want+"]]" {
			t.Errorf("%s = %s, %v, want %s", text, got.Rows, err, want)
		}
	}
}

func TestLargeValuesFillAResultUpToItsLimit(t *testing.T) {
	t.Parallel()
	p := startPlatform(t)
	sales := p.project("sales")
	q := startQueries(t, p.settings())
	for name, value := range map[string]string{
		"text":    "repeat('x', 200000) || range",
		"a list":  "[repeat('x', 100000) || range, NULL, repeat('y', 100000)]",
		"a field": "{'note': repeat('x', 200000), 'id': range}",
		"a map":   "MAP {range: repeat('x', 200000)}",
	} {
		got, err := q.result(sales, "SELECT range, "+value+" FROM range(1000)", 1000)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var rows [][]any
		if err := json.Unmarshal(got.Rows, &rows); err != nil {
			t.Fatal(err)
		}
		if got.Reached != sql.ByteLimit || len(rows) < 330 || len(rows) > 336 || rows[300][0] != 300.0 || !strings.Contains(fmt.Sprint(rows[300][1]), "300") {
			t.Errorf("%s: %d rows, limit reached: %q", name, len(rows), got.Reached)
		}
	}
}
