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
project and the namespace to build in. Each run acts as a service account, so it reads and writes only where that
account has a grant.

## Parameters

| Parameter | Holds |
|---|---|
| Command | `build` (default), `run` or `test` |
| Select | The models to take, as for dbt's `--select`. All of them if empty |
