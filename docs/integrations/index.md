---
title: Integrations
sidebar_position: 1
---

# Integrations

Coralspace owns the catalog, orchestration, governance and security. Ingestion, transformation, compute and storage
are done by tools you choose inside the application. Each tool that can be connected gets a guide here.

| Part | Default | Others, for example |
|---|---|---|
| Ingestion | dlt | Airbyte |
| Transformation | dbt | SQLMesh |
| Storage | RustFS (S3-compatible) | AWS S3 |

Defaults are integrations like any other, and you can replace each. Serving is built in: a REST API on the tables,
and one on tables copied into PostgreSQL. Data can also go downstream to other systems, such as ClickHouse, through
integrations.

No guide is written yet.
