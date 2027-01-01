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

**Status:** early development.

## Run

Needs Docker Engine 28 or newer, with Compose.

```sh
cd deploy/compose
cp .env.example .env
docker compose up --build
```

On Linux, first set `CORALSPACE_DOCKER_GID` in `.env`, as [Run](docs/run.md) says.

Open <http://127.0.0.1:8080> and sign in as `alice`, password `alice`.

## Docs

- [Introduction](docs/index.md)
- [Run](docs/run.md)
- [Configuration](docs/configuration.md)
- [Sign-in](docs/sign-in.md)
- [Projects](docs/projects.md)
- [Catalogs](docs/catalogs.md)
- [Develop](docs/develop.md)
- [Integrations](docs/integrations/index.md)

## License

[Apache-2.0](LICENSE)
