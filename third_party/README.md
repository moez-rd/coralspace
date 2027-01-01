# Third-party code

Copies of other projects, each unchanged. Never edit them here.

## duckdb-go

[duckdb/duckdb-go](https://github.com/duckdb/duckdb-go), MIT, at commit
`e253f13c2fded85cdfc053a9d96aed0edf696e75`. `go.mod` uses it through `replace`.

`query` needs its `WithStreamingResults`: without it, DuckDB holds a whole result in memory. No release up to
`v2.20001.0` has it, and `go.mod` cannot name the commit, since Go's module proxy and checksum database do not know it.

**Is there a release with it?** Check at the start of a work session, and tell the maintainer if there is one:

```sh
go list -m -versions github.com/duckdb/duckdb-go/v2
# For a version after v2.20001.0. 200: it has WithStreamingResults. 404: it has not.
curl -s -o /dev/null -w '%{http_code}\n' https://raw.githubusercontent.com/duckdb/duckdb-go/<version>/streaming.go
```

**To use the release:**

1. Delete this folder and its lines in `go.mod` (`replace`), `Dockerfile`, `.dockerignore` and `AGENTS.md`.
2. Run `go get github.com/duckdb/duckdb-go/v2@<version>` and `go mod tidy`.
3. Run `just test-query`. Its tests cover what the copy is here for: results larger than the memory, queries that are
   closed or run out of time, and what SQL may reach, which a newer DuckDB can change.
