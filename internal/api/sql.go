package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/sql"
)

type SQLRequest struct {
	SQL      string `json:"sql" maxLength:"100000" doc:"One SELECT. DESCRIBE, SHOW, SUMMARIZE and VALUES count as one. It names a table as catalog.namespace.table."`
	RowLimit int    `json:"rowLimit,omitempty" enum:"100,1000,10000" default:"1000"`
}

type SQLResult struct {
	Columns      []SQLColumn `json:"columns"`
	Rows         sqlRows     `json:"rows" doc:"An array for each row, with a value for each column. Integers past 2^53, decimals, dates, times and timestamps are strings, and so are the floats nan, inf and -inf."`
	LimitReached sql.Limit   `json:"limitReached,omitempty" enum:"rows,bytes" doc:"Set if there are more rows than these. rows: the row limit was reached. bytes: 64 MB were."`
	DurationMs   int64       `json:"durationMs" doc:"How long it took, with the wait for its turn."`
}

type SQLColumn struct {
	Name string `json:"name" doc:"Two columns can have the same one."`
	Type string `json:"type" doc:"As SQL names it."`
}

type sqlRows json.RawMessage

func (r sqlRows) MarshalJSON() ([]byte, error) { return r, nil }

func (sqlRows) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeArray, Items: &huma.Schema{}}}
}

func sqlRoutes(api huma.API, queries *sql.Queries) {
	register(api, huma.Operation{
		OperationID: "run-sql",
		Method:      http.MethodPost,
		Path:        "/projects/{project}/sql",
		Summary:     "Run one SELECT",
		Description: "For the project's members. It reads what the user may read, in all catalogs of the project, and changes nothing. Closing the request cancels it.",
		Tags:        []string{"SQL"},
		Errors: []int{
			http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
			http.StatusServiceUnavailable, http.StatusGatewayTimeout,
		},
	}, func(ctx context.Context, input *struct {
		Project string `path:"project" doc:"The project's name."`
		Body    SQLRequest
	}) (*body[SQLResult], error) {
		result, err := queries.Run(ctx, userOf(ctx), input.Project, input.Body.SQL, input.Body.RowLimit)
		if err != nil {
			return nil, err
		}
		answer := SQLResult{
			Columns: make([]SQLColumn, len(result.Columns)), Rows: sqlRows(result.Rows),
			LimitReached: result.Reached, DurationMs: result.Took.Milliseconds(),
		}
		for i, column := range result.Columns {
			answer.Columns[i] = SQLColumn(column)
		}
		return &body[SQLResult]{answer}, nil
	})
}
