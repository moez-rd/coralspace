# syntax=docker/dockerfile:1

FROM oven/bun:1.4.3 AS console
WORKDIR /src/console
COPY console/ ./
# One step: when the bundler's binary fails to download, `bun install` only warns, and Docker would keep that install.
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile && bun run build

FROM golang:1.27.2-trixie AS coralspace
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY console/embed.go console/
COPY --from=console /src/console/dist/ console/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/coralspace ./cmd/coralspace

# No shell and no package manager. It keeps glibc and libstdc++ for DuckDB.
FROM gcr.io/distroless/cc-debian13:nonroot
COPY --from=coralspace /out/coralspace /coralspace
ENTRYPOINT ["/coralspace"]
