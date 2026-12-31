set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

# `just console <recipe>`
mod console

# `just website <recipe>`
mod website

# Build the platform's image, coralspace:dev
images:
    docker build --platform linux/amd64 --tag coralspace:dev .

# Go tests with a throwaway PostgreSQL; takes arguments of `go test`
test *args:
    bun scripts/test.ts {{ args }}

# gofmt, go vet and golangci-lint
check:
    go vet ./...
    golangci-lint run

# Generate internal/db/sqlc from the schema and the queries
sqlc:
    go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0 generate

# Delete the platform's database and start again with an empty one
[working-directory: 'deploy/compose']
db-reset:
    docker compose rm --stop --force serve postgres
    docker volume rm --force coralspace_postgres
    docker compose up --build --detach --wait serve postgres
