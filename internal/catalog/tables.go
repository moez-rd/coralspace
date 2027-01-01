package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/table"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/storage"
)

const (
	maxMetadataFile = 64 << 20
	// Storage deletes a thousand files at a time, and a table can have a million.
	dropTimeout = 10 * time.Minute
)

var (
	// Also for one that the caller may not read, who must not learn that it exists.
	ErrNoTable    error = &icebergError{"there is no such table", "NoSuchTableException", http.StatusNotFound}
	ErrMayNotDrop error = &icebergError{"dropping a table takes write on it", "ForbiddenException", http.StatusForbidden}

	errTableExists   = &icebergError{"the namespace has a table of this name", "AlreadyExistsException", http.StatusConflict}
	errMayNotAdd     = &icebergError{"creating, registering or renaming a table takes write on its namespace", "ForbiddenException", http.StatusForbidden}
	errNoSchema      = badRequest("a table needs a schema")
	errLocationTaken = badRequest("the location lies inside another table's, or around it")
	errStays         = badRequest("a table stays in its namespace")
)

type savedTable struct {
	namespace, name string
	location        string
	// Empty for a staged table, which is not saved.
	metadataLocation string
	metadata         []byte
}

func (s savedTable) store(ctx context.Context, files storage.Files) error {
	file := folderAt(s.metadataLocation)
	return files.Write(ctx, file.Bucket, file.Path, s.metadata)
}

func (in opened) table(namespace, name string) access.Object {
	return access.Object{Catalog: in.name, Namespace: namespace, Table: name}
}

func (in opened) mayRead(namespace, name string) bool {
	return project.CheckNameInCatalog(namespace) == nil && project.CheckNameInCatalog(name) == nil &&
		in.reach.Check(access.Read, in.table(namespace, name)) == access.Allowed
}

func (c *Catalogs) readTable(ctx context.Context, in opened, namespace, name string) (sqlc.GetTableRow, error) {
	if !in.mayRead(namespace, name) {
		return sqlc.GetTableRow{}, ErrNoTable
	}
	row, err := c.database.GetTable(ctx, sqlc.GetTableParams{CatalogID: in.id, Namespace: namespace, Name: name})
	if errors.Is(err, db.ErrNotFound) {
		return sqlc.GetTableRow{}, ErrNoTable
	}
	if err != nil {
		return sqlc.GetTableRow{}, fmt.Errorf("read table %s: %w", in.table(namespace, name), err)
	}
	return row, nil
}

func (c *Catalogs) mustHaveTable(ctx context.Context, in opened, namespace, name string) error {
	if !in.mayRead(namespace, name) {
		return ErrNoTable
	}
	exists, err := c.database.TableExists(ctx, sqlc.TableExistsParams{CatalogID: in.id, Namespace: namespace, Name: name})
	if err != nil {
		return fmt.Errorf("look for table %s: %w", in.table(namespace, name), err)
	}
	if !exists {
		return ErrNoTable
	}
	return nil
}

type tableName struct {
	Namespace []string `json:"namespace"`
	Name      string   `json:"name"`
}

func (c *Catalogs) listTables(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	namespace := r.PathValue("namespace")
	if _, err := c.readNamespace(ctx, in, namespace); err != nil {
		return nil, err
	}
	names, err := c.database.ListTables(ctx, sqlc.ListTablesParams{CatalogID: in.id, Namespace: namespace})
	if err != nil {
		return nil, fmt.Errorf("list the tables of namespace %s: %w", in.object(namespace), err)
	}
	listed := []tableName{}
	for _, name := range access.Readable(in.reach, names, func(name string) access.Object { return in.table(namespace, name) }) {
		listed = append(listed, tableName{[]string{namespace}, name})
	}
	return map[string][]tableName{"identifiers": listed}, nil
}

func (c *Catalogs) openToAdd(ctx context.Context, bearer access.Bearer, r *http.Request, name string) (opened, string, error) {
	if err := project.CheckNameInCatalog(name); err != nil {
		return opened{}, "", badRequest(err.Error())
	}
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return opened{}, "", err
	}
	namespace := r.PathValue("namespace")
	if _, err := c.readNamespace(ctx, in, namespace); err != nil {
		return opened{}, "", err
	}
	if in.reach.Check(access.Write, in.object(namespace)) != access.Allowed {
		return opened{}, "", errMayNotAdd
	}
	return in, namespace, nil
}

func (c *Catalogs) createTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted struct {
		Name          string                        `json:"name"`
		Location      string                        `json:"location"`
		Schema        *iceberg.Schema               `json:"schema"`
		PartitionSpec *iceberg.UnboundPartitionSpec `json:"partition-spec"`
		WriteOrder    *table.SortOrder              `json:"write-order"`
		StageCreate   bool                          `json:"stage-create"`
		Properties    iceberg.Properties            `json:"properties"`
	}
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	if wanted.Schema == nil {
		return nil, errNoSchema
	}
	in, namespace, err := c.openToAdd(ctx, bearer, r, wanted.Name)
	if err != nil {
		return nil, err
	}

	made := savedTable{namespace: namespace, name: wanted.Name, location: in.newLocation(namespace, wanted.Name)}
	if wanted.Location != "" {
		if made.location, err = in.checkLocation(namespace, wanted.Location); err != nil {
			return nil, err
		}
	}
	var spec *iceberg.PartitionSpec
	if wanted.PartitionSpec != nil {
		spec = &wanted.PartitionSpec.PartitionSpec
	}
	order := table.UnsortedSortOrder
	if wanted.WriteOrder != nil {
		order = *wanted.WriteOrder
	}
	metadata, err := table.NewMetadata(wanted.Schema, spec, order, made.location, wanted.Properties)
	if err != nil {
		return nil, badRequest("the table cannot be made: " + err.Error())
	}
	if made.metadata, err = write(metadata); err != nil {
		return nil, fmt.Errorf("write the metadata of table %s: %w", in.table(namespace, made.name), err)
	}
	if wanted.StageCreate {
		return c.addTable(ctx, bearer, in, made, func(context.Context, storage.Files) error { return nil })
	}
	made.metadataLocation = newMetadataLocation(made.location, "")
	return c.addTable(ctx, bearer, in, made, made.store)
}

func (c *Catalogs) registerTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted struct {
		Name             string `json:"name"`
		MetadataLocation string `json:"metadata-location"`
	}
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	in, namespace, err := c.openToAdd(ctx, bearer, r, wanted.Name)
	if err != nil {
		return nil, err
	}
	// Before the file is read: the project's user can read files that the caller may not.
	if err := in.checkPlace(namespace, wanted.MetadataLocation); err != nil {
		return nil, err
	}
	metadata, err := c.readMetadata(ctx, in, wanted.MetadataLocation)
	if err != nil {
		return nil, err
	}
	made := savedTable{namespace: namespace, name: wanted.Name, metadataLocation: wanted.MetadataLocation}
	if made.location, err = in.checkLocation(namespace, metadata.Location()); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(made.metadataLocation, made.location+"/") {
		return nil, badRequest("the metadata file lies outside the location that it gives the table, " + made.location)
	}
	if made.metadata, err = write(metadata); err != nil {
		return nil, fmt.Errorf("write the metadata of table %s: %w", in.table(namespace, made.name), err)
	}
	return c.addTable(ctx, bearer, in, made, func(context.Context, storage.Files) error { return nil })
}

func write(metadata table.Metadata) ([]byte, error) {
	text, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(text, &fields); err != nil {
		return nil, err
	}
	// iceberg-go writes null into a table of version 3 without a snapshot. Iceberg's REST API has only a number here, or
	// nothing.
	if string(fields["current-snapshot-id"]) == "null" {
		delete(fields, "current-snapshot-id")
	}
	return json.Marshal(fields)
}

func (c *Catalogs) readMetadata(ctx context.Context, in opened, location string) (table.Metadata, error) {
	files, err := c.storages.FilesOf(ctx, c.database.Queries, in.project, in.storage)
	if err != nil {
		return nil, err
	}
	file := folderAt(location)
	content, err := files.Read(ctx, file.Bucket, file.Path, maxMetadataFile)
	if errors.Is(err, storage.ErrNoFile) || errors.Is(err, storage.ErrFileTooLong) {
		return nil, badRequest(fmt.Sprintf("%s: %s", location, err))
	}
	if err != nil {
		return nil, err
	}
	metadata, err := table.ParseMetadataBytes(content)
	if err != nil || uuid.UUID(metadata.TableUUID()) == uuid.Nil() {
		return nil, badRequest(location + " is no metadata file of a table with a UUID")
	}
	return metadata, nil
}

// Saves the table, unless it is staged, and answers with a key for it. `store` puts its files in place.
func (c *Catalogs) addTable(ctx context.Context, bearer access.Bearer, in opened, made savedTable,
	store func(context.Context, storage.Files) error,
) (any, error) {
	ctx, cancel := toTheEnd(ctx)
	defer cancel()
	var answer loadedTable
	err := c.database.Tx(ctx, func(queries *sqlc.Queries) error {
		holder, err := in.lockNamespace(ctx, queries, made.namespace)
		if err != nil {
			return err
		}
		if err := in.mustBeFree(ctx, queries, holder, made); err != nil {
			return err
		}
		files, err := c.storages.FilesOf(ctx, queries, in.project, in.storage)
		if err != nil {
			return err
		}
		// Before the table is saved: a client that gets an error can then try again.
		if answer, err = load(ctx, files, bearer, in, made); err != nil {
			return err
		}
		if made.metadataLocation == "" {
			return nil
		}
		if err := in.create(ctx, queries, holder, made); err != nil {
			return err
		}
		return store(ctx, files)
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

func (in opened) lockNamespace(ctx context.Context, queries *sqlc.Queries, namespace string) (uuid.UUID, error) {
	id, err := queries.LockNamespace(ctx, sqlc.LockNamespaceParams{CatalogID: in.id, Name: namespace})
	if errors.Is(err, db.ErrNotFound) {
		return uuid.UUID{}, ErrNoNamespace
	}
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("lock namespace %s: %w", in.object(namespace), err)
	}
	return id, nil
}

// Holds as long as the namespace is locked.
func (in opened) mustBeFree(ctx context.Context, queries *sqlc.Queries, holder uuid.UUID, made savedTable) error {
	conflict, err := queries.FindTableConflict(ctx, sqlc.FindTableConflictParams{
		NamespaceID: holder, Name: made.name, Location: made.location,
	})
	switch {
	case err != nil:
		return fmt.Errorf("look for a table in the place of %s: %w", in.table(made.namespace, made.name), err)
	case conflict.NameTaken:
		return errTableExists
	case conflict.LocationTaken:
		return errLocationTaken
	}
	return nil
}

func (in opened) create(ctx context.Context, queries *sqlc.Queries, holder uuid.UUID, made savedTable) error {
	err := queries.CreateTable(ctx, sqlc.CreateTableParams{
		NamespaceID: holder, Name: made.name, Location: made.location,
		MetadataLocation: made.metadataLocation, Metadata: made.metadata,
	})
	if err != nil {
		return fmt.Errorf("save table %s: %w", in.table(made.namespace, made.name), err)
	}
	return nil
}

// Opens the place of a namespace and of all its tables.
type NamespaceKey struct {
	storage.Key
	Folder storage.Folder
}

// Nil if the bearer has no write on the namespace, which need not exist yet.
func (c *Catalogs) NamespaceKey(ctx context.Context, bearer access.Bearer, catalog, namespace string) (*NamespaceKey, error) {
	reach, err := access.ReachOf(ctx, c.database.Queries, bearer.Project, bearer.Principal, access.Member)
	if err != nil {
		return nil, err
	}
	if reach.Check(access.Write, access.Object{Catalog: catalog, Namespace: namespace}) != access.Allowed {
		return nil, nil
	}
	row, err := c.database.GetCatalog(ctx, sqlc.GetCatalogParams{ProjectID: bearer.Project, Name: catalog})
	if err != nil {
		return nil, fmt.Errorf("read catalog %q: %w", catalog, err)
	}
	files, err := c.storages.FilesOf(ctx, c.database.Queries, bearer.Project, row.StorageID)
	if err != nil {
		return nil, err
	}
	folder := storage.Folder{Bucket: row.Bucket, Path: namespace}
	key, err := files.Key(ctx, folder, access.Write, bearer)
	if err != nil {
		return nil, err
	}
	return &NamespaceKey{key, folder}, nil
}

type storageCredential struct {
	Prefix string            `json:"prefix"`
	Config map[string]string `json:"config"`
}

type loadedTable struct {
	MetadataLocation *string         `json:"metadata-location"`
	Metadata         json.RawMessage `json:"metadata"`
	// The key again, for clients that do not read storage-credentials.
	Config             map[string]string   `json:"config"`
	StorageCredentials []storageCredential `json:"storage-credentials"`
}

func load(ctx context.Context, files storage.Files, bearer access.Bearer, in opened, saved savedTable) (loadedTable, error) {
	credential, err := credentialFor(ctx, files, bearer, in, saved)
	if err != nil {
		return loadedTable{}, err
	}
	loaded := loadedTable{Metadata: saved.metadata, Config: credential.Config, StorageCredentials: []storageCredential{credential}}
	if saved.metadataLocation != "" {
		loaded.MetadataLocation = &saved.metadataLocation
	}
	return loaded, nil
}

func credentialFor(ctx context.Context, files storage.Files, bearer access.Bearer, in opened, saved savedTable) (storageCredential, error) {
	level := access.Read
	if in.reach.Check(access.Write, in.table(saved.namespace, saved.name)) == access.Allowed {
		level = access.Write
	}
	key, err := files.Key(ctx, folderAt(saved.location), level, bearer)
	if err != nil {
		return storageCredential{}, err
	}
	return storageCredential{saved.location, map[string]string{
		"s3.endpoint":                         key.Endpoint,
		"s3.path-style-access":                strconv.FormatBool(key.PathStyle),
		"s3.region":                           key.Region,
		"client.region":                       key.Region,
		"s3.access-key-id":                    key.AccessKeyID,
		"s3.secret-access-key":                key.SecretAccessKey,
		"s3.session-token":                    key.SessionToken,
		"s3.session-token-expires-at-ms":      strconv.FormatInt(key.Expires.UnixMilli(), 10),
		"client.refresh-credentials-endpoint": fmt.Sprintf("v1/%s/namespaces/%s/tables/%s/credentials", in.id, saved.namespace, saved.name),
	}}, nil
}

func (c *Catalogs) openTable(ctx context.Context, bearer access.Bearer, r *http.Request) (opened, savedTable, storage.Files, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return opened{}, savedTable{}, storage.Files{}, err
	}
	namespace, name := r.PathValue("namespace"), r.PathValue("table")
	row, err := c.readTable(ctx, in, namespace, name)
	if err != nil {
		return opened{}, savedTable{}, storage.Files{}, err
	}
	files, err := c.storages.FilesOf(ctx, c.database.Queries, in.project, in.storage)
	return in, savedTable{namespace, name, row.Location, row.MetadataLocation, row.Metadata}, files, err
}

func (c *Catalogs) loadTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, saved, files, err := c.openTable(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	return load(ctx, files, bearer, in, saved)
}

func (c *Catalogs) loadCredentials(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, saved, files, err := c.openTable(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	credential, err := credentialFor(ctx, files, bearer, in, saved)
	if err != nil {
		return nil, err
	}
	return map[string][]storageCredential{"storage-credentials": {credential}}, nil
}

func (c *Catalogs) tableExists(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	return nil, c.mustHaveTable(ctx, in, r.PathValue("namespace"), r.PathValue("table"))
}

func (c *Catalogs) renameTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	var wanted struct {
		Source      tableName `json:"source"`
		Destination tableName `json:"destination"`
	}
	if err := readJSON(r, &wanted); err != nil {
		return nil, err
	}
	if len(wanted.Source.Namespace) != 1 || !slices.Equal(wanted.Source.Namespace, wanted.Destination.Namespace) {
		return nil, errStays
	}
	if err := project.CheckNameInCatalog(wanted.Destination.Name); err != nil {
		return nil, badRequest(err.Error())
	}
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	namespace, name := wanted.Source.Namespace[0], wanted.Source.Name
	if err := c.mustHaveTable(ctx, in, namespace, name); err != nil {
		return nil, err
	}
	if in.reach.Check(access.Write, in.object(namespace)) != access.Allowed {
		return nil, errMayNotAdd
	}
	return nil, c.database.Tx(ctx, func(queries *sqlc.Queries) error {
		holder, err := in.lockNamespace(ctx, queries, namespace)
		if err != nil {
			return err
		}
		renamed, err := queries.RenameTable(ctx, sqlc.RenameTableParams{NamespaceID: holder, Name: name, NewName: wanted.Destination.Name})
		if db.IsTaken(err, "tables_name") {
			return errTableExists
		}
		if err != nil {
			return fmt.Errorf("rename table %s: %w", in.table(namespace, name), err)
		}
		if renamed == 0 {
			return ErrNoTable
		}
		return nil
	})
}

func (c *Catalogs) dropTable(ctx context.Context, bearer access.Bearer, r *http.Request) (any, error) {
	in, err := c.open(ctx, bearer, r)
	if err != nil {
		return nil, err
	}
	// The grants stay: tools drop a table to make it again, and its readers keep their access.
	return nil, c.drop(ctx, in, r.PathValue("namespace"), r.PathValue("table"), func(context.Context, *sqlc.Queries) error { return nil })
}

// Deletes the table and its files. `also` runs in the same transaction.
func (c *Catalogs) drop(ctx context.Context, in opened, namespace, name string, also func(context.Context, *sqlc.Queries) error) error {
	if err := c.mustHaveTable(ctx, in, namespace, name); err != nil {
		return err
	}
	dropped := in.table(namespace, name)
	if in.reach.Check(access.Write, dropped) != access.Allowed {
		return ErrMayNotDrop
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dropTimeout)
	defer cancel()
	return c.database.Tx(ctx, func(queries *sqlc.Queries) error {
		// The files go before the transaction ends: until then nothing new can take their place, and when some are left,
		// the table is too, and can be dropped again.
		location, err := queries.DeleteTable(ctx, sqlc.DeleteTableParams{CatalogID: in.id, Namespace: namespace, Name: name})
		if errors.Is(err, db.ErrNotFound) {
			return ErrNoTable
		}
		if err == nil {
			err = also(ctx, queries)
		}
		var files storage.Files
		if err == nil {
			files, err = c.storages.FilesOf(ctx, queries, in.project, in.storage)
		}
		if err == nil {
			err = files.DeleteFolder(ctx, folderAt(location))
		}
		if err != nil {
			return fmt.Errorf("drop table %s: %w", dropped, err)
		}
		return nil
	})
}
