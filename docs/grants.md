---
title: Grants
sidebar_position: 7
---

# Grants

[Owners](projects.md#owners-and-members) read and change everything in their project. A member or a
[service account](service-accounts.md) reaches only what grants give them. Owners give and take grants, in the console
under **Access → Grants**.

A grant gives one member or service account a level on one object:

| | |
|---|---|
| Level | `read`, or `write`, which reads too |
| Object | A catalog (`lake`), a namespace (`lake.raw`) or a table (`lake.raw.orders`), and all it holds, also what is made later |

- **By name.** The object need not exist yet: the grant waits, and works once something has the name. The list marks
  such grants.
- A member or an account has one grant on an object. Given again, it changes its level.
- Of several grants that cover an object, the widest counts. None takes access away.
- A change counts at the next request. [Storage keys](catalogs.md#storage-keys) that a client already has work until
  they expire.

## Namespaces and tables

| To | Takes |
|---|---|
| Create a namespace | `write` on the catalog, or on the new namespace's own name |
| Change its properties, drop it | `write` on the namespace |
| Create, register or rename a table | `write` on the namespace |
| Load a table and read its files | `read` on the table |
| Write to it, change its columns or properties, drop it | `write` on the table |

## What a member sees

- What they may not read looks like what does not exist: it is in no list, and its name is not found.
- A catalog or namespace shows as soon as they may read something in it, and shows only that.
- What they may read but not change is refused as forbidden.
- Of the grants, they see those on what they may read, also on the page of a catalog, namespace or table, so they know
  who else reaches it.

## When a grant goes

- Removing a member from the project takes their grants, and deleting a service account takes its own.
- Deleting a catalog takes the grants on it and on all it held, so a new catalog of that name starts without any.
- Dropping a table in the console takes the grants on it.
- A namespace or table that a client drops keeps its grants. They wait for the next one of that name: some clients drop
  a table to write it anew.
- Renaming a table moves no grant: those on the old name wait there.
