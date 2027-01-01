---
title: Integrations
sidebar_position: 1
---

# Integrations

Coralspace owns the catalog, orchestration, governance and security. Ingestion, transformation and storage are done by
tools you choose inside the application. Each tool has a page of its own here.

| Type | Integrations |
|---|---|
| Ingestion | [dlt](ingestion/dlt.md) (default) |
| Transformation | [dbt](transformation/dbt.md) (default) |
| Storage | [RustFS](storage/rustfs.md) (default), [S3](storage/s3.md) |

Defaults are integrations like any other, and you can replace each.

## How a tool connects

- **Run**: the platform starts the tool in a container, and keeps its result and log. The operator
  [declares these tools](../tools.md), and each keeps the [run contract](../run-contract.md).
- **Connected**: the tool runs elsewhere, and reads and writes tables through the Iceberg REST API. It signs in with a
  [service account](../service-accounts.md#connecting-an-iceberg-client), as
  [dbt on your own computer](transformation/dbt.md#develop-models-on-your-own-computer) does.

Storage is neither: the catalog keeps its tables there, and hands each tool short-lived keys for the tables it may use.
