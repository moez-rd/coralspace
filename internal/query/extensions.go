//go:build cgo && duckdb_arrow

package query

import (
	"context"
	"fmt"
	"net/url"

	"github.com/duckdb/duckdb-go/v2"
)

// Downloads DuckDB's extensions into the folder. DuckDB itself does it, so they fit its version, and loads each, which
// checks who signed it.
func FetchExtensions(ctx context.Context, folder string) error {
	options := url.Values{"extension_directory": {folder}, "autoinstall_known_extensions": {"false"}, "autoload_known_extensions": {"false"}}
	connector, err := duckdb.NewConnector("?"+options.Encode(), nil)
	if err != nil {
		return err
	}
	opened := &instance{connector: connector}
	if opened.conn, err = connector.Connect(ctx); err != nil {
		return err
	}
	defer func() { _ = opened.close() }()
	for _, extension := range extensions {
		if err := opened.run(ctx, "INSTALL "+extension, "LOAD "+extension); err != nil {
			return fmt.Errorf("fetch extension %s: %w", extension, err)
		}
	}
	return nil
}
