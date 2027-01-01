# syntax=docker/dockerfile:1

FROM oven/bun:1.4.3 AS console
WORKDIR /src/console
COPY console/ ./
# One step: when the bundler's binary fails to download, `bun install` only warns, and Docker would keep that install.
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile && bun run build

# No `go mod download`: it would fetch DuckDB for every platform that there is.
FROM golang:1.27.2-trixie AS go
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/ third_party/
COPY cmd/ cmd/
COPY internal/ internal/

FROM go AS coralspace
COPY console/embed.go console/
COPY --from=console /src/console/dist/ console/dist/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/coralspace ./cmd/coralspace

FROM go AS query
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -tags duckdb_arrow -trimpath -ldflags="-s -w" -o /out/coralspace-query ./cmd/coralspace-query
RUN /out/coralspace-query fetch-extensions /out/extensions && mkdir /out/temp

FROM query AS query-tests
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go test -tags duckdb_arrow -c -o /out/query.test ./internal/query
ENV CORALSPACE_TEST_DUCKDB_EXTENSIONS=/out/extensions
ENTRYPOINT ["/out/query.test", "-test.timeout=10m"]

# No shell and no package manager. It keeps glibc and libstdc++ for DuckDB.
FROM gcr.io/distroless/cc-debian13:nonroot
COPY --from=coralspace /out/coralspace /coralspace
COPY --from=query /out/coralspace-query /coralspace-query
COPY --from=query /out/extensions /duckdb/extensions
COPY --from=query --chown=nonroot:nonroot /out/temp /duckdb/temp
ENTRYPOINT ["/coralspace"]
