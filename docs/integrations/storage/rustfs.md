---
title: RustFS
sidebar_position: 1
---

# RustFS

[RustFS](https://docs.rustfs.com) is S3-compatible object storage. It comes with the platform as its built-in storage,
open to every project, and is the default for new catalogs.

There is nothing to set up: each catalog gets a bucket of its own, which goes when the catalog is deleted.

A RustFS of your own, outside the platform, is registered like any other [S3 storage](s3.md).
