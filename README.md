<p align="center">
  <img src="assets/logo/icon.svg" width="128" alt="Coralspace logo">
</p>

<h1 align="center">Coralspace</h1>

<p align="center">A self-hosted data lakehouse platform.</p>

---

Coralspace is the foundation of a data lakehouse: catalog, table format, orchestration, governance and security. The tools
around it are your choice. Pick the tools for ingestion, transformation, serving, compute and storage inside the
application. Default tools are included, so it works from the start.

- **Own catalog.** Implements the Iceberg REST API and holds volumes beside tables.
- **Built-in engine.** DuckDB, and other engines by choice.
- **Integrations through a protocol.** Each tool that can be connected gets a guide in the docs.

**Status:** design stage. The platform starts and shows an empty console; there is no sign-in and no release yet.

## Run

Needs Docker Engine 28 or newer, with Compose.

```sh
cd deploy/compose
cp .env.example .env
docker compose up --build
```

The console is at <http://127.0.0.1:8080>. Settings are in `deploy/compose/coralspace.yaml` and `.env`.

## Develop

Needs Go, Bun, [just](https://just.systems), golangci-lint 2.16 or newer, and Docker. No C compiler. `just --list`
shows every recipe.

- `go test ./...` works without Docker and skips the tests that need PostgreSQL. `just test` runs them too.
- After a change of `internal/db/schema.sql` or `internal/db/queries/`, run `just sqlc`. `serve` then refuses the
  database it made before; `just db-reset` deletes that database and starts with an empty one.
- `just console dev` serves the console with live reload and passes `/api` on to `serve`.

## License

[Apache-2.0](LICENSE)
