//go:build cgo && duckdb_arrow

package querytest

/*
#cgo CXXFLAGS: -std=c++17
void coralspace_throw_on_thread(void);
*/
import "C"

// Lets a C++ exception escape on a thread of its own, as a fault of DuckDB can. Here, since no test file may use cgo.
func ThrowOnThread() { C.coralspace_throw_on_thread() }
