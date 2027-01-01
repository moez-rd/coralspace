---
title: Ingestions and transformations
sidebar_position: 9
---

# Ingestions and transformations

An ingestion loads data from a connection into a namespace. A transformation builds tables in a namespace with code
from a Git repository. Each is run by one of the platform's [tools](tools.md).

Owners create, change and delete them, in the console under **Ingestions** and **Transformations**, or from the page
of a namespace. Members see them.

## Settings

| | |
|---|---|
| Name | 1 to 40 lowercase letters, digits and `_`, starting with a letter. Unique among both kinds in the project. It can change |
| Tool | One for this kind |
| Connection | Of a kind that the tool reads. For a transformation, a Git repository |
| Branch or tag, path | Of a transformation: one that the repository has, and the folder of the code in it |
| Catalog and namespace | Where the tables go. The namespace need not exist yet |
| Runs as | The [service account](service-accounts.md) that runs act as, whoever starts them |
| Parameters | What the tool takes, such as the tables to load |
| Memory, time limit | Left empty, they are the tool's. Examples: `512 MiB`, `2 GiB`; `45m`, `1h30m` |

- A change counts from the next run.
- The service account needs `write` on the namespace or its catalog. Without it, saving still works and the console
  warns, since an owner can give the [grant](grants.md) later.
- Deleting one leaves the tables that it wrote.

## What is in use

- A connection or service account that an ingestion or a transformation uses cannot be deleted. The refusal names what
  uses it.
- A catalog can be deleted once it is empty, also when something still names it.
- When the operator turns a tool off, what uses it stays. To change it, pick another tool.
