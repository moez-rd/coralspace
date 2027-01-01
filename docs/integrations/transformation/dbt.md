---
title: dbt
sidebar_position: 1
---

# dbt

[dbt](https://docs.getdbt.com) builds tables from other tables with SQL models. It is the default tool for
transformation.

**Connects as:** [Run](../index.md#how-a-tool-connects).

The models live in a Git repository of yours, reached through a connection. A
[transformation](../../ingestions-and-transformations.md) names the repository, a branch or tag, the folder of the dbt
project and the namespace to build in. Each run clones the repository anew and reports the commit that it ran, and how
many models, tests and other nodes ended in each status. It fails when one of them does.

## Parameters

| Parameter | Holds |
|---|---|
| Command | `build` (default), `run` or `test` |
| Select | The models to take, as for dbt's `--select`. All of them if empty |

## The project

- **Make tables, not views.** A catalog has no views, and dbt makes one of each model unless told otherwise. Set
  `table` for the whole project in `dbt_project.yml`, and `incremental` where you need it. `ephemeral` models, seeds,
  snapshots and tests work too.

  ```yaml
  models:
    +materialized: table
  ```

- **Names are lowercase**, with digits and `_`, as all [names of tables](../../catalogs.md#tables) are.
- **Sources** are tables of the same catalog, named by their namespace:

  ```yaml
  sources:
    - name: raw
      tables:
        - name: orders
  ```

- **No `profiles.yml`** is needed: each run has its own, and ignores the profile that the project names. In a run,
  `target.name` is `coralspace`.
- A model with a `schema` of its own goes to another namespace: with `schema: daily`, a transformation into `marts` builds
  it in `marts_daily`.
- Packages in `packages.yml` or `dependencies.yml` are installed before each run. They must be public. Git submodules
  are not cloned.

## Grants

The service account needs `read` on the sources and `write` on the namespace or its catalog.

A run drops a `table` model and creates it anew. [Grants](../../grants.md) go by name, so readers keep theirs. For a
moment they do not find the table, and if the model fails, it stays away until a run succeeds. An `incremental` model
keeps its table, so use one where others read during runs.

## Incremental models

| `incremental_strategy` | Rows with a known `unique_key` |
|---|---|
| `append` | Added again |
| `merge` | Replaced |
| `delete+insert` | Replaced, in two commits: in between, readers miss them |

To build one from nothing, drop its table and run again.

## Limits

DuckDB runs the models, in the container of the run. What does not fit in memory goes to the disk, but a large sort or join
can still fail with `Out of Memory Error`, or the run is stopped for it. Then raise its memory.

## Develop models on your own computer

dbt on your computer can work on the same catalog, before you push. It signs in with a service account and builds into a
namespace of your own. The data that the models read passes through your computer, and what you run there does not show in
the console.

1. An owner creates a [service account](../../service-accounts.md) for you alone, and gives it `read` on the sources, such
   as `lake.raw`, and `write` on your namespace, such as `lake.dev_ana`. The namespace need not exist yet.
2. Install the versions that runs have:

   ```sh
   pip install "dbt-core==1.12.*" dbt-duckdb==1.12.0 duckdb==2.0.1
   ```

3. Put this in `~/.dbt/profiles.yml`. `shop` is the `profile` in your `dbt_project.yml`, `sales` the project on
   Coralspace, `lake` the catalog:

   ```yaml
   shop:
     target: dev
     outputs:
       dev:
         type: duckdb
         path: ":memory:"
         database: lake
         schema: dev_ana
         extensions: [httpfs, avro, iceberg]
         settings:
           http_keep_alive: true
         secrets:
           - type: iceberg
             name: coralspace
             client_id: "{{ env_var('CORALSPACE_CLIENT_ID') }}"
             client_secret: "{{ env_var('DBT_ENV_SECRET_CORALSPACE') }}"
             oauth2_server_uri: http://127.0.0.1:8080/oauth/token
         attach:
           - path: sales/lake
             type: iceberg
             alias: lake
             secret: coralspace
             options:
               uri: http://127.0.0.1:8080/iceberg
             capabilities:
               supports_rename: false
               supports_drop_cascade: false
               supports_transactions: false
   ```

4. Set `CORALSPACE_CLIENT_ID` and `DBT_ENV_SECRET_CORALSPACE` to the account's client id and secret, and run
   `dbt build`. dbt keeps variables with the prefix `DBT_ENV_SECRET_` out of its log.

**Coralspace on a server.** dbt reaches both `serve` and the built-in storage, which publish their ports on the server
itself only. Lead both to your computer, and the profile stays as it is:

```sh
ssh -N -L 8080:127.0.0.1:8080 -L 9000:127.0.0.1:9000 you@server
```

## Try it

`examples/dbt-shop/` in Coralspace's repository is a dbt project for the [example shop](../ingestion/dlt.md#try-it). Load
the shop's four tables into the namespace `raw` first. Then create a Git connection to
`https://github.com/moez-rd/coralspace.git`, without a token, and a transformation with the path `examples/dbt-shop` into
`marts`.

| Table | Holds | Rows |
|---|---|---|
| `order_totals`, incremental | Each order with what it came to | 1,000 |
| `daily_sales` | The orders of each day, without the cancelled ones | 209 |
| `customer_sales` | Each customer with their orders, without the cancelled ones | 100 |
