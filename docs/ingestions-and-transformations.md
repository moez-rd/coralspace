---
title: Ingestions and transformations
sidebar_position: 10
---

# Ingestions and transformations

An ingestion loads data from a connection into a namespace. A transformation builds tables in a namespace with code
from a Git repository. Each is run by one of the platform's [tools](tools.md).

Owners create, change and delete them, in the console under **Ingestions** and **Transformations**, or from the page
of a namespace. Members see them and run them.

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
- The memory must fit in the project's [memory quota](projects.md#memory-quotas), also that of the tool. Otherwise saving
  and starting are refused.
- The service account needs `write` on the namespace or its catalog. Without it, saving still works and the console
  warns, since an owner can give the [grant](grants.md) later.
- Deleting one takes its runs with it, and leaves the tables that they wrote. It is refused while one of them is queued
  or running.

## Runs

**Run now** starts a run of an ingestion or a transformation. **Run again**, on a run, starts one with the settings of
now, not with those that the run had. Any member can do both, and read every run with its events and log.

Each project numbers its runs from 1, and uses no number twice.

| State | |
|---|---|
| Queued | Waits for its turn, as below |
| Running | Its page shows events and log as they come |
| Succeeded | The tool said so |
| Failed | For one of the reasons below |
| Cancelled | By a member: at once if it was queued, else as soon as it has stopped |

A queued run waits for one of two things, and the console says which:

- **Another run** of the same ingestion or transformation. Only one runs at a time, since two could load the same data
  twice or write over each other. Runs of others go ahead meanwhile.
- **Memory**, until it fits in the project's [memory quota](projects.md#memory-quotas) beside the running runs. The oldest
  run goes first. While it does not fit, those behind it wait too, or a large run would never start.

| It failed for | What to do |
|---|---|
| Tool error | Read the error of the tool on the run's page, then its log |
| Out of memory, past its time limit | Let an owner raise the limit |
| Over the memory quota | The quota was lowered while the run was queued. Lower its memory, or ask a platform admin |
| No result | Read the log: the tool stopped without saying what it did |
| Could not start | Run it again. If that fails too, the operator finds the cause in the log of `serve` or the [launcher](tools.md#images-and-limits) |
| Stopped by the platform | Run it again |

Tables keep what a run wrote before it failed or was cancelled. Of its log and its events, 5 MB each are kept.

## What is in use

- A connection or service account that an ingestion, a transformation or an unfinished run uses cannot be deleted. The
  refusal names what uses it.
- A catalog can be deleted once it is empty, also when something still names it.
- When the operator turns a tool off, what uses it stays. To change it, pick another tool.
