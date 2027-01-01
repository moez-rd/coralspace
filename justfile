set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

# `just console <recipe>`
mod console

# `just website <recipe>`
mod website

# Build the platform's image, coralspace:dev, and those of its tools, such as coralspace-dlt:dev
images:
    docker build --platform linux/amd64 --tag coralspace:dev .
    docker build --platform linux/amd64 --tag coralspace-dlt:dev --file runners/dlt/Dockerfile runners
    docker build --platform linux/amd64 --tag coralspace-dbt:dev --file runners/dbt/Dockerfile runners

# Go tests with a throwaway PostgreSQL and RustFS; takes arguments of `go test`
test *args:
    bun scripts/test.ts {{ args }}

# Tests of `query`, in the image that builds it, since DuckDB needs cgo; takes arguments such as -run=Log
test-query *args:
    bun scripts/test-query.ts {{ args }}

# Lint and tests of the tools' runners, in their images
test-runners:
    docker build --platform linux/amd64 --target test --tag coralspace-dlt:tests --file runners/dlt/Dockerfile runners
    docker run --rm coralspace-dlt:tests
    docker build --platform linux/amd64 --target test --tag coralspace-dbt:tests --file runners/dbt/Dockerfile runners
    docker run --rm coralspace-dbt:tests

# The whole platform with its real tools, from sign-in to SQL. Needs the internet; takes arguments of `go test`
e2e *args: images
    bun scripts/e2e.ts {{ args }}

# gofmt, go vet and golangci-lint
check:
    go vet ./...
    golangci-lint run

# The same for the Go files that need DuckDB, which takes a C++ compiler
check-query:
    go vet -tags duckdb_arrow ./...
    golangci-lint run --build-tags duckdb_arrow

# Generate internal/db/sqlc from the schema and the queries
sqlc:
    go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0 generate

# Generate the platform API's OpenAPI document, and the console's client in console/src/api from it
openapi:
    go run ./cmd/coralspace openapi website/openapi.json
    bun install --cwd scripts/api-client --frozen-lockfile
    bun run --cwd scripts/api-client generate

# Delete the platform's database and the files in its storage, and start again with both empty
[working-directory: 'deploy/compose']
db-reset:
    docker compose rm --stop --force serve postgres rustfs
    docker volume rm --force coralspace_postgres coralspace_rustfs
    docker compose up --build --detach --wait serve postgres rustfs
