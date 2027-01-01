---
title: Tools
sidebar_position: 12
---

# Tools

The tools for [ingestions and transformations](ingestions-and-transformations.md) are declared by the operator in
`tools` of `coralspace.yaml`, the same for every project. [dlt](integrations/ingestion/dlt.md) and
[dbt](integrations/transformation/dbt.md) are declared there and on. A change counts once `serve` has restarted.

| Key | Holds |
|---|---|
| `name` | 1 to 40 lowercase letters, digits, `_` and `-`, starting with a letter. Ingestions and transformations refer to it |
| `version`, `description` | What users see beside the name |
| `image` | The container image, pulled when it is not on the machine. It keeps the [run contract](run-contract.md), and its repository is in `launcher.images` |
| `kind` | `ingestion` or `transformation` |
| `connection_kinds` | The connections it reads: `postgres`, `git`. A transformation takes only `git` |
| `parameters` | What users fill in, as below |
| `memory`, `time_limit` | What a run gets unless its ingestion or transformation sets another |
| `enabled` | `false` turns the tool off. Left out, it is on |

`serve` checks every declaration when it starts, also of tools that are off. With a wrong one it does not start, and
says what is wrong.

## Images and limits

The launcher starts the container of each run. It holds Docker's socket, so it does not rely on `serve`: it starts only
images whose repository is in `launcher.images`, and keeps every run within these limits. A change counts once the
launcher has restarted, which stops its runs.

| Limit | Of | Unless set |
|---|---|---|
| `launcher.max_memory` | One run | 8 GiB |
| `launcher.max_cpus` | One run | 2 |
| `launcher.max_processes` | One run, its threads too | 512 |
| `launcher.total_memory` | All runs together, `launcher.max_memory` at least. Shared out as [memory quotas](projects.md#memory-quotas) | 8 GiB |
| `runs.max_time_limit` | One run | 12 hours, which is also the most |

## Parameters

A JSON Schema of type `object`. The console draws its form from it, in the order of the file.

```yaml
parameters:
  type: object
  required: [tables]
  properties:
    tables:
      type: array
      items: { type: string }
      description: The tables to load, such as public.orders.
    write_mode:
      type: string
      enum: [append, replace]
      default: append
```

- A property has the type `string`, `integer`, `boolean`, or `array` with items of type `string`.
- It can have a `description` and a `default`; a string also an `enum`. Any other keyword is refused.
- A name takes 1 to 64 lowercase letters, digits and `_`, and starts with a letter. The console shows `write_mode` as
  "Write mode".
- A parameter in `required` needs a value that is not empty.
