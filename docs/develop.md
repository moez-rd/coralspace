---
title: Develop
sidebar_position: 14
---

# Develop

Needs Go, Bun, [just](https://just.systems), golangci-lint 2.16 or newer, and Docker. No C compiler. `just --list`
shows every recipe.

- `go test ./...` works without Docker and skips the tests that need PostgreSQL, RustFS or Docker itself. `just test` runs
  them too, against throwaway containers, and builds `tests/tool`, the tool that the launcher's test runs, and the
  images of dlt and dbt.
- `just e2e` tests the whole platform with its real tools: two projects that load, build and query, what each can reach, and
  commits whose answer is lost. It starts `deploy/compose` with the profile `demo` as the project `coralspace-e2e`, on ports
  of its own, so it runs beside your platform. CI does not run it.
  - It needs the internet: the transformations clone `examples/dbt-shop` from GitHub, at the tag that `tests/e2e` names. To
    test another branch or tag, set `CORALSPACE_E2E_SHOP_REF`.
  - That the internal networks do not reach the host is tested only on Docker Engine, since Kiri has no gateway mode
    `isolated`.
  - With `CORALSPACE_E2E_KEEP=1`, the platform stays afterwards, to look at. The next `just e2e` removes it.
- The images of the tools are in `runners/`. `just images` builds them and the platform's; `just test-runners` lints and
  tests the runner in each. `runners/contract.py` is what they share of the [run contract](run-contract.md).
- `query` has DuckDB built in, through cgo. Its Go files need the build tag `duckdb_arrow`, so that all else builds
  without a C compiler. `just test-query` tests them in the image that builds them. `just check-query` lints them, and
  needs a C++ compiler. The DuckDB client is a [copy](https://github.com/moez-rd/coralspace/tree/main/third_party).
- After a change of `internal/db/schema.sql` or `internal/db/queries/`, run `just sqlc`. `serve` then refuses the
  database it made before; `just db-reset` deletes it, with the files of its catalogs, and starts empty.
- After a change of the platform API, run `just openapi`. It writes the OpenAPI document and the console's client.
- `just website dev` serves these docs with live reload. It makes the reference of the platform API from the OpenAPI
  document, into `website/api/`, which Git ignores.
- `just console dev` serves the console with live reload at <http://127.0.0.1:5173> and passes `/api` and `/auth` on
  to `serve`. Sign-in needs `CORALSPACE_SERVE_PUBLIC_URL=http://127.0.0.1:5173` in `deploy/compose/.env`, since
  `serve` takes changes only from the console at its public URL.
