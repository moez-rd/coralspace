---
title: dlt
sidebar_position: 1
---

# dlt

[dlt](https://dlthub.com/docs) loads data from a source into Iceberg tables. It is the default tool for ingestion.

**Connects as:** [Run](../index.md#how-a-tool-connects).

An ingestion names a connection to read from and a namespace to write to. Each run acts as a service account, so it
writes only where that account has a grant.
