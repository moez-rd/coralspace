---
title: Connections
sidebar_position: 8
---

# Connections

A connection leads from a project to something outside the platform: a PostgreSQL database or a Git repository. It
holds the address, the account and its secret.

- Owners add, change and delete connections, in the console under **Connections**.
- Members see them without their secrets, and can press **Check**.
- A name takes 1 to 40 lowercase letters, digits and `_`, starts with a letter and is unique in the project. It can
  change.
- A connection is saved only if its check passes. A new name alone is not checked.
- One that an [ingestion, a transformation](ingestions-and-transformations.md) or an unfinished run uses cannot be
  deleted.

## Kinds

| | PostgreSQL | Git |
|---|---|---|
| Address | Host, port, database | A URL that starts with `https://`; no SSH |
| Account | User and password | Username and token; no token for a public repository |
| The check | Signs in and runs `SELECT 1` | Lists the branches and tags |

For Git, the username is `x-access-token` unless you set another. Most hosts take any username with a token.

## TLS to PostgreSQL

| sslmode | Encrypted | The server's certificate |
|---|---|---|
| `disable` | No | |
| `require`, the default | Yes | Any |
| `verify-ca` | Yes | Signed by the CA that you give |
| `verify-full` | Yes | The same, and made out to the host. Without a CA, a public one must have signed it |

## Secrets

- A password or token is encrypted with `CORALSPACE_SECRETS_KEY`. The console and the API never show it again.
- It goes only to the address that it was entered for. After a change of the host, port, database, user or Git URL,
  enter it again.

## Addresses that are refused

`serve` makes the check, and refuses to connect to these, also for [registered storage](integrations/storage/s3.md). So
does `egress`, the proxy by which [SQL](sql.md) reaches that storage:

- the platform's internal networks, which are the subnets in `serve.internal_subnets`. Compose sets them from
  `CORALSPACE_DATA_SUBNET`, `CORALSPACE_DB_SUBNET` and `CORALSPACE_LAUNCH_SUBNET` in `.env`;
- itself, such as `localhost`;
- link-local addresses, such as `169.254.169.254`, where clouds hand out keys.

A name that leads to one of these is refused too. Other private addresses are allowed, since databases are often there.
If the address of a database is in one of the platform's subnets, give the platform another subnet.
