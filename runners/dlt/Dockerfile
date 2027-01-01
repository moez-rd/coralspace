# syntax=docker/dockerfile:1

# Built from the folder above, which holds what the runners share.

FROM python:3.13-slim-trixie AS packages
COPY --from=ghcr.io/astral-sh/uv:0.13.0 /uv /bin/uv
WORKDIR /app
COPY dlt/pyproject.toml dlt/uv.lock ./
ENV UV_LINK_MODE=copy UV_COMPILE_BYTECODE=1 UV_PYTHON_DOWNLOADS=never
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen --no-dev

FROM packages AS test-packages
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen

FROM python:3.13-slim-trixie AS runner
ENV PATH=/app/.venv/bin:$PATH HOME=/tmp PYTHONUNBUFFERED=1
WORKDIR /app
COPY contract.py ./
COPY dlt/runner/ runner/
USER 65532:65532
ENTRYPOINT ["python", "-m", "runner"]

FROM runner AS test
COPY --from=test-packages /app/.venv .venv
COPY dlt/pyproject.toml ./
COPY tests/ dlt/tests/ tests/
ENTRYPOINT ["sh", "-c", "ruff check --no-cache && ruff format --no-cache --check && python -m pytest -q -p no:cacheprovider"]

FROM runner
COPY --from=packages /app/.venv .venv
