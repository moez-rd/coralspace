---
title: RustFS
sidebar_position: 1
---

# RustFS

[RustFS](https://docs.rustfs.com) is S3-compatible object storage. It comes with the platform as its built-in storage,
open to every project, and is the default for new catalogs.

There is nothing to set up: each catalog gets a bucket of its own, which goes when the catalog is deleted.

It has three addresses, under `storage.built_in` in `coralspace.yaml`:

| Key | For | As shipped |
|---|---|---|
| `endpoint` | `serve` and `query` | `http://rustfs-data:9000` |
| `runs_endpoint` | The containers of runs | `http://rustfs:9000` |
| `published_endpoint` | Engines outside | `http://127.0.0.1:9000` |

`rustfs-data` is a name in the network `data` only. Do not give `serve` the address of runs: it could then reach the
storage through the network of a run, and its requests would hang once that run has ended.

A RustFS of your own, outside the platform, is registered like any other [S3 storage](s3.md).
