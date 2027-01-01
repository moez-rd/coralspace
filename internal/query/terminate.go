//go:build cgo && duckdb_arrow

package query

/*
#cgo CXXFLAGS: -std=c++17
void coralspace_exit_on_escaped_exception(void);
*/
import "C"

// Without it, an exception that DuckDB lets escape can leave the process hanging, and Docker restarts only one that
// ends. It names the exception in the log and ends with 134, as an abort does.
func ExitOnEscapedException() { C.coralspace_exit_on_escaped_exception() }
