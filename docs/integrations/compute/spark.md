---
title: Spark
sidebar_position: 1
---

# Spark

[Apache Spark](https://spark.apache.org/docs/latest/) processes tables on a cluster of your own.

**Connects as:** [Connected](../index.md#how-a-tool-connects).

Spark uses a catalog as an Iceberg REST catalog. It signs in with the client id and secret of a
[service account](../../service-accounts.md), and reaches the tables that account has a grant on.
