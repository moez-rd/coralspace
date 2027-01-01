package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"uuid"

	"github.com/apache/iceberg-go/table"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/project"
)

var (
	errChangesNoTable = badRequest("each change names one table: a namespace of one level, and a name")
	errCommitUnknown  = &icebergError{"the database did not confirm the commit, which may have landed; load the table to see",
		"CommitStateUnknownException", http.StatusServiceUnavailable}
)

func commitFailed(on access.Object, reason error) *icebergError {
	return &icebergError{fmt.Sprintf("%s: %s", on, reason), "CommitFailedException", http.StatusConflict}
}

func badChange(on access.Object, reason string) *icebergError {
	return badRequest(fmt.Sprintf("the change of %s cannot be made: %s", on, reason))
}

type tableChange struct {
	Identifier   tableName          `json:"identifier"`
	Requirements table.Requirements `json:"requirements"`
	Updates      table.Updates      `json:"updates"`
}

func (c *Catalogs) commitTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var change tableChange
	if err := readJSON(r, &change); err != nil {
		return nil, err
	}
	change.Identifier = tableName{[]string{r.PathValue("namespace")}, r.PathValue("table")}
	committed, err := c.commit(ctx, bearer, r, []tableChange{change})
	if err != nil {
		return nil, err
	}
	return struct {
		MetadataLocation string          `json:"metadata-location"`
		Metadata         json.RawMessage `json:"metadata"`
	}{committed[0].metadataLocation, committed[0].metadata}, nil
}

func (c *Catalogs) commitTransaction(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted struct {
		Changes []tableChange `json:"table-changes"`
	}
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	_, err := c.commit(ctx, bearer, r, wanted.Changes)
	return nil, err
}

func (c *Catalogs) commit(ctx context.Context, bearer access.Bearer, r *http.Request, changes []tableChange) ([]savedTable, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	for _, change := range changes {
		if err := in.mayMake(change); err != nil {
			return nil, err
		}
	}
	// Every commit locks its tables in this order, so no two wait for each other.
	slices.SortFunc(changes, func(a, b tableChange) int {
		return cmp.Or(strings.Compare(a.namespace(), b.namespace()), strings.Compare(a.name(), b.name()))
	})
	for i := 1; i < len(changes); i++ {
		if on := in.changed(changes[i]); on == in.changed(changes[i-1]) {
			return nil, badChange(on, "the commit changes it twice")
		}
	}

	ctx, cancel := toTheEnd(ctx)
	defer cancel()
	var committed []savedTable
	ready := false
	err = c.database.Tx(ctx, func(queries *sqlc.Queries) error {
		tables, err := c.change(ctx, queries, in, changes)
		committed, ready = tables, err == nil
		return err
	})
	if ready && err != nil {
		return nil, fmt.Errorf("commit to catalog %q: %w: %w", in.name, errCommitUnknown, err)
	}
	return committed, err
}

func (c *Catalogs) change(ctx context.Context, queries *sqlc.Queries, in opened, changes []tableChange) ([]savedTable, error) {
	found, err := in.lockTables(ctx, queries, changes)
	if err != nil {
		return nil, err
	}
	tables := make([]savedTable, len(changes))
	landed, err := haveLanded(changes, found)
	if err != nil {
		return nil, err
	}
	if landed {
		for i, one := range found {
			tables[i] = one.savedTable
		}
		return tables, nil
	}

	var changed []savedTable
	for i, change := range changes {
		if tables[i], err = in.apply(change, found[i]); err != nil {
			return nil, err
		}
		if tables[i].metadataLocation == found[i].metadataLocation {
			continue
		}
		if err := in.save(ctx, queries, found[i], tables[i]); err != nil {
			return nil, err
		}
		changed = append(changed, tables[i])
	}
	files, err := c.storages.FilesOf(ctx, queries, in.project, in.storage)
	if err != nil {
		return nil, err
	}
	// After every change was found good, so that a refused commit leaves no file.
	for _, one := range changed {
		if err := one.store(ctx, files); err != nil {
			return nil, err
		}
	}
	return tables, nil
}

// Of an identifier that mayMake has checked.
func (c tableChange) namespace() string { return c.Identifier.Namespace[0] }

func (c tableChange) name() string { return c.Identifier.Name }

func (in opened) changed(change tableChange) access.Object {
	return in.table(change.namespace(), change.name())
}

func (c tableChange) creates() bool {
	return slices.ContainsFunc(c.Requirements, func(one table.Requirement) bool {
		return one.GetType() == table.AssertCreate().GetType()
	})
}

func (in opened) mayMake(change tableChange) error {
	if len(change.Identifier.Namespace) != 1 {
		return errChangesNoTable
	}
	namespace, name := change.namespace(), change.name()
	if change.creates() {
		if err := project.CheckNameInCatalog(name); err != nil {
			return badRequest(err.Error())
		}
	}
	on := in.changed(change)
	switch {
	case !in.mayRead(namespace, name):
		return ErrNoTable
	case in.reach.Check(access.Write, on) != access.Allowed:
		return &icebergError{fmt.Sprintf("changing %s takes write on it", on), "ForbiddenException", http.StatusForbidden}
	case change.creates() && in.reach.Check(access.Write, in.object(namespace)) != access.Allowed:
		return errMayNotAdd
	}
	return nil
}

type lockedTable struct {
	savedTable
	id uuid.UUID
	// Nil when there is no such table yet. Then its namespace, the holder, is locked instead.
	current table.Metadata
	holder  uuid.UUID
}

func (in opened) lockTables(ctx context.Context, queries *sqlc.Queries, changes []tableChange) ([]lockedTable, error) {
	found := make([]lockedTable, len(changes))
	// Before any table, as a rename locks them, so that neither waits for the other.
	for i, change := range changes {
		if !change.creates() {
			continue
		}
		var err error
		if found[i].holder, err = in.lockNamespace(ctx, queries, change.namespace()); err != nil {
			return nil, err
		}
	}
	for i, change := range changes {
		found[i].savedTable = savedTable{namespace: change.namespace(), name: change.name()}
		row, err := queries.LockTable(ctx, sqlc.LockTableParams{CatalogID: in.id, Namespace: change.namespace(), Name: change.name()})
		if errors.Is(err, db.ErrNotFound) {
			if !change.creates() {
				return nil, ErrNoTable
			}
			continue
		}
		if err == nil {
			found[i].current, err = table.ParseMetadataBytes(row.Metadata)
		}
		if err != nil {
			return nil, fmt.Errorf("read table %s: %w", in.changed(change), err)
		}
		found[i].id = row.ID
		found[i].location, found[i].metadataLocation, found[i].metadata = row.Location, row.MetadataLocation, row.Metadata
	}
	return found, nil
}

// Whether this very commit was made before: a client that got no answer sends it again, and DuckDB deletes the files of
// one that is then refused. Its snapshots tell, as each has a random id. All changes landed with them, also those that
// add none.
func haveLanded(changes []tableChange, found []lockedTable) (bool, error) {
	landed := false
	for i, change := range changes {
		for _, update := range change.Updates {
			if update.Action() != table.UpdateAddSnapshot {
				continue
			}
			// iceberg-go does not export the update's type.
			var added struct{ Snapshot table.Snapshot }
			text, err := json.Marshal(update)
			if err == nil {
				err = json.Unmarshal(text, &added)
			}
			if err != nil {
				return false, fmt.Errorf("read a snapshot of a commit: %w", err)
			}
			if found[i].current == nil {
				return false, nil
			}
			same := found[i].current.SnapshotByID(added.Snapshot.SnapshotID)
			if same == nil || same.ManifestList != added.Snapshot.ManifestList {
				return false, nil
			}
			landed = true
		}
	}
	return landed, nil
}

func (in opened) apply(change tableChange, found lockedTable) (savedTable, error) {
	on := in.changed(change)
	for _, requirement := range change.Requirements {
		if err := requirement.Validate(found.current); err != nil {
			return savedTable{}, commitFailed(on, err)
		}
	}
	// Not from the metadata of an empty table, as iceberg-go's own catalogs do: its schema 0 has no columns, and a client
	// that adds its schema and then makes 0 the current one would get that.
	builder, err := table.NewMetadataBuilder(1)
	if found.current != nil {
		builder, err = table.MetadataBuilderFromBase(found.current, found.metadataLocation)
	}
	if err != nil {
		return savedTable{}, fmt.Errorf("change table %s: %w", on, err)
	}
	for _, update := range change.Updates {
		err := update.Apply(builder)
		if errors.Is(err, table.ErrCommitFailed) {
			// Another commit came first, to another branch.
			return savedTable{}, commitFailed(on, err)
		}
		if err != nil {
			return savedTable{}, badChange(on, err.Error())
		}
	}
	if found.current != nil && !builder.HasChanges() {
		return found.savedTable, nil
	}
	metadata, err := builder.Build()
	if err != nil {
		return savedTable{}, badChange(on, err.Error())
	}

	changed := found.savedTable
	switch {
	case uuid.UUID(metadata.TableUUID()) == uuid.Nil():
		return savedTable{}, badChange(on, "a table needs a UUID")
	case found.current == nil:
		if changed.location, err = in.checkLocation(found.namespace, metadata.Location()); err != nil {
			return savedTable{}, err
		}
	case metadata.TableUUID() != found.current.TableUUID():
		return savedTable{}, badChange(on, "its UUID never changes")
	case strings.TrimSuffix(metadata.Location(), "/") != found.location:
		// The table's key opens its location: its files would be out of reach, and another table's within it.
		return savedTable{}, badChange(on, "its location never changes")
	}
	if changed.metadata, err = write(metadata); err != nil {
		return savedTable{}, fmt.Errorf("write the metadata of table %s: %w", on, err)
	}
	// Build checks less than whoever reads the table, and metadata that nobody can read ends it.
	if _, err := table.ParseMetadataBytes(changed.metadata); err != nil {
		return savedTable{}, badChange(on, err.Error())
	}
	changed.metadataLocation = newMetadataLocation(changed.location, found.metadataLocation)
	return changed, nil
}

func (in opened) save(ctx context.Context, queries *sqlc.Queries, found lockedTable, changed savedTable) error {
	if found.current == nil {
		if err := in.mustBeFree(ctx, queries, found.holder, changed); err != nil {
			return err
		}
		return in.create(ctx, queries, found.holder, changed)
	}
	err := queries.SetTableMetadata(ctx, sqlc.SetTableMetadataParams{
		ID: found.id, MetadataLocation: changed.metadataLocation, Metadata: changed.metadata,
	})
	if err != nil {
		return fmt.Errorf("save table %s: %w", in.table(changed.namespace, changed.name), err)
	}
	return nil
}
