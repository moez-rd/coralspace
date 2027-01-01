---
title: Run contract
sidebar_position: 11
---

# Run contract

What a [tool](tools.md) must do to run on Coralspace. A tool is a container image; each run starts one container of it.
The standard streams are all that it needs, so it can be written in any language, without an HTTP client for Coralspace.

| Stream | Carries |
|---|---|
| Standard input | The run spec: one JSON document, then the end of the stream |
| Standard output | Events, one JSON object on each line. The last is the result. Any other line goes to the log, after `stdout: ` |
| Standard error | The log, as free text |
| Exit code | 0 for success |

## The container

| | |
|---|---|
| User | 65532, in the group 65532, whatever the image says. It is not root and cannot become it. Write to `/tmp`, or to folders that the image gives to this user |
| Network | The catalog, the built-in storage and the internet. No other run |
| Limits | Memory without swap, CPUs, processes and time |
| Stop | `SIGTERM`, and `SIGKILL` 10 seconds later. The first process of a container ignores `SIGTERM` unless it handles it |

Nothing in the container outlives the run.

## The run spec

```json
{
  "contract": 1,
  "run": { "number": 12 },
  "project": { "id": "0b0c8c5e-4f0e-4a53-9d2b-2f8f3d1c7a10", "name": "sales" },
  "target": { "kind": "ingestion", "name": "orders" },
  "tool": { "name": "dlt", "version": "1.34.0" },
  "parameters": { "tables": ["public.orders"], "write_mode": "append" },
  "catalog": {
    "name": "lake",
    "uri": "http://serve:8080/iceberg",
    "warehouse": "sales/lake",
    "token": "eyJhbGciOi…"
  },
  "namespace": "raw",
  "namespace_key": {
    "endpoint": "http://rustfs:9000",
    "region": "us-east-1",
    "path_style": true,
    "bucket": "cs-0c4e9a52-7d1f-4f43-8f3c-5a7a4f1f0b6e",
    "prefix": "raw/",
    "access_key_id": "…",
    "secret_access_key": "…",
    "session_token": "…",
    "expires_at": "2027-01-01T09:00:00Z"
  },
  "connection": {
    "kind": "postgres",
    "fields": { "host": "db.example.com", "port": 5432, "database": "shop", "user": "reader", "sslmode": "require" },
    "secret": "…"
  },
  "limits": { "memory_mib": 2048, "time_limit_seconds": 3600 }
}
```

| Field | Holds |
|---|---|
| `contract` | The version of this contract. Stop with an error at one that you do not know |
| `run` | Its number in the project, as users see it. With the project's `id`, it names the run on the whole platform |
| `target` | What the run is of: `kind` is `ingestion` or `transformation` |
| `parameters` | What the user filled in, checked against the tool's [declaration](tools.md#parameters), with its defaults |
| `catalog` | An Iceberg REST catalog, for any Iceberg client. Send `token` as a bearer token |
| `namespace` | Where the tables go. It may not exist yet |
| `namespace_key` | Of an ingestion, for files that its tool keeps beside the tables: an S3 key for the files under `prefix`, and nothing else in the bucket. Left out if the service account has no `write` on the namespace |
| `connection` | What to read. Each kind has its own fields, below |
| `limits` | The container is stopped when it goes over one |

| Kind | `fields` | `secret` |
|---|---|---|
| `postgres` | `host`, `port`, `database`, `user`, `sslmode`; `ca` in PEM if there is one | The password |
| `git` | `url`, `username` | The token. Left out for a public repository |

With `git`, `connection` also has `ref`, a branch or tag, and `path`, the folder in the repository; empty for its root.

- The token acts as the [service account](service-accounts.md) of the run, with its [grants](grants.md). It cannot be
  renewed, lasts ten minutes longer than the run may, and is refused once the run has ended.
- The catalog hands out the [keys to the files](catalogs.md#storage-keys) of each table. They and the namespace key last as
  long as the run may, and 15 minutes at least.
- To a key that may not list the whole bucket, S3 answers 403, not 404, for a file that is not there.
- The run spec holds secrets. Do not write it to the log or to an event. The platform replaces the secrets by `***`
  in both, also where they are escaped for a URL or JSON, but not where they are encoded in another way.

## Events

An event is a JSON object on one line, with a string `event` that names it. The other fields are the tool's own. The
console shows them in their order.

```json
{"event": "loaded", "table": "raw.orders", "rows": 1200}
```

The last event is the result:

```json
{"event": "result", "status": "ok", "result": {"tables": {"raw.orders": {"rows": 1200}}}}
{"event": "result", "status": "error", "error": "relation \"public.orders\" does not exist"}
```

| Field | Holds |
|---|---|
| `status` | `ok` or `error` |
| `error` | One line that tells the user why it failed |
| `result` | Any JSON, which the run shows as given, also when it failed |

## How a run ends

The first line that fits counts:

| | The run |
|---|---|
| Exit code 0 and a result with the status `ok` | Succeeded |
| It was stopped: by a member, over its memory or time limit, or with the platform | Cancelled, or failed with that reason |
| Exit code 0 without a result | Failed: no result |
| It never started | Failed: could not start |
| Anything else | Failed: tool error. It shows the `error` of the result, or else the last line of the log |

## What is kept

| | At most | Beyond it |
|---|---|---|
| Log | 5 MB | Cut |
| Events | 5 MB | Left out, but for the result |
| `result` | 64 KB | Left out. The status still counts |
| One line of standard output | 1 MB | Left out, also if it is the result |
