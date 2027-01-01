---
title: SQL
sidebar_position: 11
---

# SQL

Members query the tables of their project with SQL, in the console under **SQL** or through the API
(`POST /api/projects/{project}/sql`). The **Preview** tab of a table shows its first rows. The SQL is that of
[DuckDB](https://duckdb.org/docs/current/sql/introduction).

- A table is named from its catalog on, `lake.raw.orders`, so one query can join tables of several catalogs of the
  project.
- A query reads what the user may [read](grants.md), and so does an owner's. Any other table does not exist for it.
- **Only one SELECT runs.** `DESCRIBE`, `SHOW`, `SUMMARIZE` and `VALUES` count as one. SQL changes nothing, whatever the
  user's grants.

## Limits

| | |
|---|---|
| Rows | 100, 1,000 or 10,000, as chosen |
| Size of a result | 64 MB |
| Time | `query.time_limit`, 2 minutes at first. Waiting for a place does not count |
| At once | `query.queries_per_principal` for each user, `query.queries_per_project` for each project |

- A result that reaches the limit of rows or of size ends there, and says that more rows exist.
- A query past the limits at once is refused as busy right away. When all places of the platform are taken, it waits up
  to 10 seconds for one first.
- **Cancel**, or closing the tab, ends the query.

The limits are in `deploy/compose/coralspace.yaml`.

## Values

- Values are exact. In the API, what JSON numbers cannot hold is text: integers past 2^53, decimals, dates, times and
  timestamps, and the floats `nan`, `inf` and `-inf`.
- A timestamp with time zone is in UTC.
- **Download CSV** saves the rows shown, as shown. NULL is an empty field, and empty text is `""`.

## What is kept

- The console keeps the SQL of each project until the tab is closed.
- The logs say who ran a query, in which project, for how long, how many rows it gave and how it ended. They never hold
  the SQL.
