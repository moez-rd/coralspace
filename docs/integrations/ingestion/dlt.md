---
title: dlt
sidebar_position: 1
---

# dlt

[dlt](https://dlthub.com/docs) loads data from a source into Iceberg tables. It is the default tool for ingestion.

**Connects as:** [Run](../index.md#how-a-tool-connects).

An [ingestion](../../ingestions-and-transformations.md) names a PostgreSQL connection to read from and a namespace to
write to. Each run acts as a service account, so it writes only where that account has a grant.

## Parameters

| Parameter | Holds |
|---|---|
| Tables | The tables to load, such as `public.orders` |
| Write mode | `append` (default), `replace`, `upsert` or `insert-only`. With `append`, a run that is repeated loads its rows again. For `upsert`, a table needs a primary key |
