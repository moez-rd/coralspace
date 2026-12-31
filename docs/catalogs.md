---
title: Catalogs
sidebar_position: 5
---

# Catalogs

A catalog holds the namespaces and tables of a project. A table's full name starts with it: `lake.raw.orders`.

- Owners create and delete catalogs, in the console under **Catalogs**. A catalog needs only a name.
- Members see the catalogs that [grants](grants.md) let them read.
- A name takes 1 to 40 lowercase letters, digits and `_`, starts with a letter, is unique in the project and never
  changes. The name of a deleted catalog can be used again.
- Each catalog's files are kept apart from those of the others. Before a catalog is made, Coralspace writes, reads and
  deletes a test file. If that fails, no catalog is made, and the reason is in the log of `serve`.
- A catalog that holds a namespace is not deleted. Deleting one deletes any files left in it. Nothing brings them back.

## Namespaces

A namespace groups the tables of a catalog. Clients, such as [Spark](integrations/compute/spark.md), create and drop
namespaces through the Iceberg REST catalog; the console shows them, with who may reach them.

- A name takes 1 to 128 lowercase letters, digits and `_`, and is unique in the catalog.
- Namespaces have one level: `raw.shop` is refused.
- Only an empty namespace can be dropped.
- [Grants](grants.md#namespaces) say who may create, change and drop one.
