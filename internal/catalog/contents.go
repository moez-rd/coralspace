package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/table"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

// What a table holds since one write.
type Snapshot struct {
	WrittenAt time.Time
	Operation string
	// Each is nil when the writer did not say.
	AddedRows, Rows, Bytes *int64
}

type TableSummary struct {
	Name string
	// Nil before the first write.
	Current *Snapshot
}

type Column struct {
	Name     string
	Type     string
	Required bool
}

type Table struct {
	TableSummary
	UUID      string
	CreatedAt time.Time
	// What the user may do with it.
	Level   access.Level
	Columns []Column
	// The newest first.
	Snapshots []Snapshot
}

func (c *Catalogs) openAs(ctx context.Context, user access.User, projectName, name string) (opened, error) {
	in, reach, err := c.projects.Reach(ctx, user, projectName)
	if err != nil {
		return opened{}, err
	}
	if reach.Check(access.Read, access.Object{Catalog: name}) != access.Allowed {
		return opened{}, ErrNotFound
	}
	found, err := c.database.GetCatalog(ctx, sqlc.GetCatalogParams{ProjectID: in.ID, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return opened{}, ErrNotFound
	}
	if err != nil {
		return opened{}, fmt.Errorf("read catalog %q of project %q: %w", name, projectName, err)
	}
	return opened{found.ID, in.ID, name, found.StorageID, found.Bucket, reach}, nil
}

func (c *Catalogs) Namespaces(ctx context.Context, user access.User, projectName, name string) ([]string, error) {
	in, err := c.openAs(ctx, user, projectName, name)
	if err != nil {
		return nil, err
	}
	return c.namespacesIn(ctx, in)
}

func (c *Catalogs) Tables(ctx context.Context, user access.User, projectName, name, namespace string) ([]TableSummary, error) {
	in, err := c.openAs(ctx, user, projectName, name)
	if err != nil {
		return nil, err
	}
	if _, err := c.readNamespace(ctx, in, namespace); err != nil {
		return nil, err
	}
	rows, err := c.database.ListTablesWithSnapshot(ctx, sqlc.ListTablesWithSnapshotParams{CatalogID: in.id, Namespace: namespace})
	if err != nil {
		return nil, fmt.Errorf("list the tables of namespace %s: %w", in.object(namespace), err)
	}
	tables := make([]TableSummary, len(rows))
	for i, row := range rows {
		var current *table.Snapshot
		if row.Snapshot != nil {
			if err := json.Unmarshal(row.Snapshot, &current); err != nil {
				return nil, fmt.Errorf("read the snapshot of table %s: %w", in.table(namespace, row.Name), err)
			}
		}
		tables[i] = TableSummary{row.Name, describe(current)}
	}
	return access.Readable(in.reach, tables, func(one TableSummary) access.Object { return in.table(namespace, one.Name) }), nil
}

func (c *Catalogs) Table(ctx context.Context, user access.User, projectName, name, namespace, tableName string) (Table, error) {
	in, err := c.openAs(ctx, user, projectName, name)
	if err != nil {
		return Table{}, err
	}
	row, err := c.readTable(ctx, in, namespace, tableName)
	if err != nil {
		return Table{}, err
	}
	metadata, err := table.ParseMetadataBytes(row.Metadata)
	if err != nil {
		return Table{}, fmt.Errorf("read the metadata of table %s: %w", in.table(namespace, tableName), err)
	}
	found := Table{
		TableSummary: TableSummary{tableName, describe(metadata.CurrentSnapshot())},
		UUID:         metadata.TableUUID().String(),
		CreatedAt:    row.CreatedAt,
		Level:        access.Read,
	}
	if in.reach.Check(access.Write, in.table(namespace, tableName)) == access.Allowed {
		found.Level = access.Write
	}
	for _, field := range metadata.CurrentSchema().Fields() {
		found.Columns = append(found.Columns, Column{field.Name, sqlType(field.Type), field.Required})
	}
	for _, snapshot := range slices.Backward(metadata.Snapshots()) {
		found.Snapshots = append(found.Snapshots, *describe(&snapshot))
	}
	return found, nil
}

func (c *Catalogs) DropTable(ctx context.Context, user access.User, projectName, name, namespace, tableName string) error {
	in, err := c.openAs(ctx, user, projectName, name)
	if err != nil {
		return err
	}
	return c.drop(ctx, in, namespace, tableName, func(ctx context.Context, queries *sqlc.Queries) error {
		return access.TakeGrantsOnTable(ctx, queries, in.project, in.table(namespace, tableName))
	})
}

func describe(snapshot *table.Snapshot) *Snapshot {
	if snapshot == nil {
		return nil
	}
	described := &Snapshot{WrittenAt: time.UnixMilli(snapshot.TimestampMs)}
	if snapshot.Summary == nil {
		return described
	}
	count := func(key string) *int64 {
		n, err := strconv.ParseInt(snapshot.Summary.Properties[key], 10, 64)
		if err != nil {
			return nil
		}
		return &n
	}
	described.Operation = string(snapshot.Summary.Operation)
	described.AddedRows, described.Bytes = count("added-records"), count("total-files-size")
	// The total also counts the rows that delete files take away.
	if deletes := count("total-delete-files"); deletes == nil || *deletes == 0 {
		described.Rows = count("total-records")
	}
	return described
}

// The type as SQL on the platform names it.
func sqlType(of iceberg.Type) string {
	switch of := of.(type) {
	case iceberg.Int32Type:
		return "INTEGER"
	case iceberg.Int64Type:
		return "BIGINT"
	case iceberg.StringType:
		return "VARCHAR"
	case iceberg.TimestampTzType:
		return "TIMESTAMP WITH TIME ZONE"
	case iceberg.BinaryType, iceberg.FixedType:
		return "BLOB"
	case iceberg.DecimalType:
		return fmt.Sprintf("DECIMAL(%d,%d)", of.Precision(), of.Scale())
	case *iceberg.ListType:
		return sqlType(of.Element) + "[]"
	case *iceberg.MapType:
		return "MAP(" + sqlType(of.KeyType) + ", " + sqlType(of.ValueType) + ")"
	case *iceberg.StructType:
		fields := make([]string, len(of.FieldList))
		for i, field := range of.FieldList {
			fields[i] = field.Name + " " + sqlType(field.Type)
		}
		return "STRUCT(" + strings.Join(fields, ", ") + ")"
	}
	return strings.ToUpper(of.String())
}
