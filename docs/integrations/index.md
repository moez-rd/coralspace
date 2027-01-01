---
title: Integrations
sidebar_position: 1
---

# Integrations

Coralspace owns the catalog, orchestration, governance and security. Ingestion, transformation, compute and storage
are done by tools you choose inside the application. Each tool has a page of its own here.

| Type | Integrations |
|---|---|
| Ingestion | [dlt](ingestion/dlt.md) (default) |
| Transformation | [dbt](transformation/dbt.md) (default) |
| Compute | [Spark](compute/spark.md) |
| Storage | [RustFS](storage/rustfs.md) (default), [S3](storage/s3.md) |

Defaults are integrations like any other, and you can replace each. Serving is built in: a REST API on the tables,
and one on tables copied into PostgreSQL. Data can also go downstream to other systems, such as ClickHouse, through
integrations.

## How a tool connects

- **Run**: the platform starts the tool in a container, on a schedule or by hand, and keeps its result and log. The
  operator [declares these tools](../tools.md).
- **Connected**: the tool runs elsewhere, and reads and writes tables through the Iceberg REST API.

Storage is neither: the catalog keeps its tables there, and hands each tool short-lived keys for the tables it may use.
