package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/catalog"
)

type TableSummary struct {
	Name    string    `json:"name" doc:"1 to 128 lowercase letters, digits and _. Unique in the namespace."`
	Current *Snapshot `json:"current,omitempty" doc:"What the table holds now. Missing before the first write."`
}

type Snapshot struct {
	WrittenAt time.Time `json:"writtenAt"`
	Operation string    `json:"operation" doc:"append, overwrite, replace or delete. Empty if the writer did not say."`
	AddedRows *int64    `json:"addedRows" doc:"Null if the writer did not say."`
	Rows      *int64    `json:"rows" doc:"Null if the writer did not say, and while files that delete rows make the count too high."`
	Bytes     *int64    `json:"bytes" doc:"The size of the snapshot's files. Null if the writer did not say."`
}

type Table struct {
	TableSummary
	UUID      string     `json:"uuid"`
	CreatedAt time.Time  `json:"createdAt" doc:"When the catalog got the table."`
	Level     string     `json:"level" enum:"read,write" doc:"What the user may do with the table."`
	Columns   []Column   `json:"columns"`
	Snapshots []Snapshot `json:"snapshots" doc:"The newest first."`
}

type Column struct {
	Name     string `json:"name"`
	Type     string `json:"type" doc:"As SQL on the platform names it."`
	Required bool   `json:"required"`
}

type ofNamespace struct {
	Project   string `path:"project" doc:"The project's name."`
	Catalog   string `path:"catalog" doc:"The catalog's name."`
	Namespace string `path:"namespace" doc:"The namespace's name."`
}

type ofTable struct {
	Project   string `path:"project" doc:"The project's name."`
	Catalog   string `path:"catalog" doc:"The catalog's name."`
	Namespace string `path:"namespace" doc:"The namespace's name."`
	Table     string `path:"table" doc:"The table's name."`
}

func tableRoutes(api huma.API, catalogs *catalog.Catalogs) {
	tags := []string{"Tables"}

	register(api, huma.Operation{
		OperationID: "list-tables",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/catalogs/{catalog}/namespaces/{namespace}/tables",
		Summary:     "List a namespace's tables",
		Description: "Lists the tables that the user may read. Clients create them through the Iceberg REST catalog.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofNamespace) (*body[[]TableSummary], error) {
		listed, err := catalogs.Tables(ctx, userOf(ctx), input.Project, input.Catalog, input.Namespace)
		if err != nil {
			return nil, err
		}
		answer := make([]TableSummary, len(listed))
		for i, one := range listed {
			answer[i] = TableSummary{one.Name, (*Snapshot)(one.Current)}
		}
		return &body[[]TableSummary]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-table",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/catalogs/{catalog}/namespaces/{namespace}/tables/{table}",
		Summary:     "Read a table's schema and snapshots",
		Description: "To a user who may not read it, the table does not exist.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofTable) (*body[Table], error) {
		found, err := catalogs.Table(ctx, userOf(ctx), input.Project, input.Catalog, input.Namespace, input.Table)
		if err != nil {
			return nil, err
		}
		answer := Table{
			TableSummary: TableSummary{found.Name, (*Snapshot)(found.Current)},
			UUID:         found.UUID,
			CreatedAt:    found.CreatedAt,
			Level:        string(found.Level),
			Columns:      make([]Column, len(found.Columns)),
			Snapshots:    make([]Snapshot, len(found.Snapshots)),
		}
		for i, column := range found.Columns {
			answer.Columns[i] = Column(column)
		}
		for i, snapshot := range found.Snapshots {
			answer.Snapshots[i] = Snapshot(snapshot)
		}
		return &body[Table]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID: "drop-table",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/catalogs/{catalog}/namespaces/{namespace}/tables/{table}",
		Summary:     "Drop a table",
		Description: "Takes write on the table. Deletes its files, and the grants on it. There is no undrop.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *ofTable) (*struct{}, error) {
		return nil, catalogs.DropTable(ctx, userOf(ctx), input.Project, input.Catalog, input.Namespace, input.Table)
	})
}
