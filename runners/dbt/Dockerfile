# syntax=docker/dockerfile:1

# Built from the folder above, which holds what the runners share.

FROM python:3.13-slim-trixie AS packages
COPY --from=ghcr.io/astral-sh/uv:0.13.0 /uv /bin/uv
WORKDIR /app
COPY dbt/pyproject.toml dbt/uv.lock ./
ENV UV_LINK_MODE=copy UV_COMPILE_BYTECODE=1 UV_PYTHON_DOWNLOADS=never
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen --no-dev

FROM packages AS test-packages
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen

FROM packages AS extensions
RUN .venv/bin/python -c "import duckdb; db = duckdb.connect(config={'extension_directory': '/app/extensions'}); [db.install_extension(name) for name in ('httpfs', 'avro', 'iceberg')]"

FROM python:3.13-slim-trixie AS runner
RUN apt-get update && apt-get install --yes --no-install-recommends ca-certificates git && rm -rf /var/lib/apt/lists/*
ENV PATH=/app/.venv/bin:$PATH HOME=/tmp PYTHONUNBUFFERED=1
WORKDIR /app
COPY contract.py ./
COPY dbt/runner/ runner/
# Its own, so that the code of a project can install others.
COPY --from=extensions --chown=65532:65532 /app/extensions extensions
USER 65532:65532
ENTRYPOINT ["python", "-m", "runner"]

FROM runner AS test
COPY --from=test-packages /app/.venv .venv
COPY dbt/pyproject.toml ./
COPY tests/ dbt/tests/ tests/
ENTRYPOINT ["sh", "-c", "ruff check --no-cache && ruff format --no-cache --check && python -m pytest -q -p no:cacheprovider"]

FROM runner
COPY --from=packages /app/.venv .venv
