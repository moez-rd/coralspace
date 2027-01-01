---
title: dlt
sidebar_position: 1
---

# dlt

[dlt](https://dlthub.com/docs) loads data from a source into Iceberg tables. It is the default tool for ingestion.

**Connects as:** [Run](../index.md#how-a-tool-connects).

An [ingestion](../../ingestions-and-transformations.md) names a PostgreSQL connection to read from and a namespace to
write to. Each run loads the whole of each table, and reports the rows per table.

## Parameters

| Parameter | Holds |
|---|---|
| Tables | The tables or views to load, such as `public.orders`. Without a schema, `public` is meant |
| Write mode | What becomes of the rows that the table in the catalog has, as below |

| Write mode | Rows with a new key | Rows with a known key | Rows that the source no longer has |
|---|---|---|---|
| `append`, the default | Added | Added again | Kept |
| `replace` | Written | Written | Gone |
| `upsert` | Added | Replaced | Kept |
| `insert-only` | Added | Left as they are | Kept |

- **Another run of `append` loads every row again**, also one that you start because the last one failed after it had
  loaded some of the tables. Where duplicates matter, use `upsert` with a primary key, or `replace`.
- `upsert` and `insert-only` tell rows apart by the primary key in PostgreSQL. A table without one is refused, and so is
  a view.

## The grant

The service account needs `write` on the namespace or its catalog, since dlt keeps files of its own beside the tables:
`write` on single tables is not enough. Without it, the run fails and says so.

## Tables and columns

Names become lowercase with `_`: `"OrderItems"` is loaded as `order_items`. Two tables that would get the same name are
refused. If a table of the list cannot be found or is refused, none is loaded.

| PostgreSQL | Iceberg |
|---|---|
| `smallint`, `int`, `bigint` | `long` |
| `real`, `double precision` | `double` |
| `numeric(p, s)` up to 38 digits | `decimal(p, s)` |
| `numeric` without a precision | `decimal(38, 9)` |
| `boolean`, `date`, `time`, `timestamp`, `timestamptz`, `bytea` | The same, as `boolean`, `date`, `time`, `timestamp`, `timestamptz`, `binary` |
| Arrays | `string`, as JSON |
| Any other, such as `text`, `uuid`, `jsonb`, `interval` or an enum | `string`, as PostgreSQL writes it |

Values that do not fit fail the run rather than change: a `numeric` with more than 9 decimals, `NaN`, or a date or
timestamp `infinity`. Load a view that casts them.

When the source changes, the table follows: a new column is added, one that is gone stays and is empty in new rows, and a
`numeric` can get more digits before the point. Any other change of a type fails the run. Drop the table in the catalog
and load it again, or load it from a view under another name.

## Limits

- Each table is written from memory. If a run is out of memory, raise its memory.
- `append` and `replace` change a table in one commit. `upsert` and `insert-only` commit every 1,000 rows, so they are
  slow for large tables, and a run that fails leaves those it has written. Another run completes them.

## Try it

The example in `examples/source-postgres/` is a PostgreSQL with the data of a small shop, which stands for a database of
yours. The Compose profile `demo` starts it:

```sh
docker compose --profile demo up --build
```

| | |
|---|---|
| Host, port | `source-postgres`, 5432 |
| Database | `shop` |
| User | `shop_reader`, password `shop-reader-secret` |
| sslmode | `disable` |

Its tables are `customers` (100 rows), `products` (8), `orders` (1,000) and `order_items` (3,000).
