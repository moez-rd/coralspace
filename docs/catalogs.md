---
title: Catalogs
sidebar_position: 5
---

# Catalogs

A catalog holds the namespaces and tables of a project. A table's full name starts with it: `lake.raw.orders`.

- Owners create and delete catalogs, in the console under **Catalogs**. A catalog needs only a name.
- Its files go to the [built-in storage](integrations/storage/rustfs.md), unless **Advanced** picks an
  [S3 storage](integrations/storage/s3.md) that the project has registered. This never changes.
- Members see the catalogs that [grants](grants.md) let them read.
- A name takes 1 to 40 lowercase letters, digits and `_`, starts with a letter, is unique in the project and never
  changes. The name of a deleted catalog can be used again. `main`, `memory`, `system` and `temp` are refused, since
  DuckDB has its own.
- Each catalog's files are kept apart from those of the others. Before a catalog is made, Coralspace writes, reads and
  deletes a test file. If that fails, no catalog is made. The console shows the reason if the storage is a registered
  one; for the built-in storage it is in the log of `serve`.
- A catalog that holds a namespace is not deleted. Deleting one deletes any files left in it, and nothing brings them
  back. In registered storage, the bucket and the files left in it stay.

## Namespaces

A namespace groups the tables of a catalog. Clients, such as [Spark](integrations/compute/spark.md), create and drop
namespaces through the Iceberg REST catalog; the console shows them, with who may reach them.

- A name takes 1 to 128 lowercase letters, digits and `_`, and is unique in the catalog.
- Namespaces have one level: `raw.shop` is refused.
- Only an empty namespace can be dropped.
- [Grants](grants.md#namespaces-and-tables) say who may create, change and drop one.

## Tables

Clients create, register, rename and drop tables through the same Iceberg REST catalog. The console shows a table's
columns, snapshots and size, and who may reach it.

- A name follows the rules of a namespace's, and is unique in the namespace.
- A table can be renamed inside its namespace only. Its UUID and its location never change.
- Each table's files lie in a place of their own. A client may choose it, inside the place of the namespace and apart
  from every other table's. A table can be registered when its files are already there.
- **Dropping a table deletes its files**, whether or not the client asks to purge them. Nothing brings them back.
- [Grants](grants.md#namespaces-and-tables) say who may do what.

## Writing to tables

A client first writes new files into the storage, then sends a commit, which makes them part of the table.

- A commit changes one table, or several of the same catalog. Either all of it lands or nothing does.
- Many clients can write to one table at once. A commit based on a state of the table that another one has changed since
  is refused as a conflict, and changes nothing. Clients that append rows usually try again on their own.
- A client that got no answer can send the same commit again: if it added rows and had landed, it does not land twice.

## Storage keys

A client reads and writes files in the storage itself, never through Coralspace. With each table it loads, it gets keys
that open only that table's files: to read them, or with `write` on the table, to change them too. Clients that know the
Iceberg REST catalog use and renew them on their own. The run of an ingestion also gets one key for all files of its
namespace, if its service account has `write` there.

Keys live for one hour, those of a [run](ingestions-and-transformations.md#runs) for its time limit but at least 15
minutes, and nothing ends them sooner: after a grant is taken away, an account is disabled or a table is dropped, the
keys handed out before still work until they expire.
