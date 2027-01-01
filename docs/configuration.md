---
title: Configuration
sidebar_position: 3
---

# Configuration

Two files in `deploy/compose/` hold it. Comments in them explain each key.

| File | Holds |
|---|---|
| `coralspace.yaml` | The settings of Coralspace. No secrets: a key that it does not know stops the start |
| `.env` | Secrets, and what belongs to this machine: ports, subnets, memory. Git ignores it |

A change counts once the containers have started again. After one in `.env`, run `docker compose up --detach`. Compose
does not notice one in `coralspace.yaml`:

```sh
docker compose restart serve launcher query egress
```

A restart of `launcher` stops the runs that are going on. With a wrong setting a container does not start, and its log
names the key.

## coralspace.yaml

| Part | Sets | Read by |
|---|---|---|
| `serve` | The addresses of Coralspace, how long users stay signed in, the platform's own networks | `serve`, `query`, `egress` |
| `oidc` | The provider that [signs users in](sign-in.md#your-own-provider) | `serve` |
| `platform_admins` | Who is a [platform admin](projects.md#platform-admins) | `serve` |
| `storage` | The addresses of the [built-in storage](integrations/storage/rustfs.md) | `serve`, `query` |
| `query` | Memory, time and number of [SQL queries](sql.md#limits) | `serve`, `query` |
| `egress` | Where the proxy to [storage outside](integrations/storage/s3.md) reaches `serve` | `egress` |
| `runs` | The longest time limit of a run | `serve` |
| `launcher` | The images that may run, and the [limits of runs](tools.md#images-and-limits) | `launcher`, `serve` |
| `tools` | The [tools](tools.md) for ingestions and transformations | `serve` |

The addresses between containers fit `compose.yaml`. Change them only together with it.

## Variables

A variable overrides any key. Its name is `CORALSPACE_` and the path of the key, in capitals with `_`:

```sh
CORALSPACE_SERVE_SESSION_LIFETIME=8h
CORALSPACE_PLATFORM_ADMINS=[ana@example.com, budi@example.com]
```

- The value is YAML. An item of a list cannot be set alone, only the whole list.
- An empty variable counts as one that is not set.
- `serve` gets every variable in `.env`. `launcher`, `query` and `egress` get only those that `compose.yaml` names for
  them, which keeps the secrets of `serve` from them. Set any other key that they read in `coralspace.yaml`.
- What a Compose file sets itself wins over `.env`: the subnets in `compose.yaml`, and `oidc` and `platform_admins` while
  the [example with Keycloak](sign-in.md#keycloak-to-try-it-out) is on.

## Secrets

Those in `.env.example` are public. Change them before the first start of a platform that you keep or open to a network.

| Variable | |
|---|---|
| `CORALSPACE_SECRETS_KEY` | Encrypts the secrets in the database. Keep a copy: without it, they are lost |
| `POSTGRES_PASSWORD` | `compose.yaml` makes `CORALSPACE_DATABASE_URL` from it. PostgreSQL keeps the one that it first started with |
| `CORALSPACE_RUSTFS_ADMIN_ACCESS_KEY`, `CORALSPACE_RUSTFS_ADMIN_SECRET_KEY` | The admin of the built-in storage |
| `CORALSPACE_LAUNCHER_TOKEN` | What the launcher shows to `serve` |
| `CORALSPACE_OIDC_CLIENT_SECRET` | Of your client at the [identity provider](sign-in.md#your-own-provider) |

### From a file

Each `CORALSPACE_*` secret can come from a file instead: set its name with `_FILE` to the path. Setting both is refused.

Under Compose this suits `CORALSPACE_SECRETS_KEY` and `CORALSPACE_OIDC_CLIENT_SECRET`, which only `serve` needs. Compose
itself reads the others from `.env`. Take the secret out of `.env`, and add a file such as `compose.secrets.yaml` to
`COMPOSE_FILE`:

```yaml
services:
  serve:
    environment:
      CORALSPACE_SECRETS_KEY_FILE: /run/secrets/secrets_key
    secrets: [secrets_key]

secrets:
  secrets_key:
    file: /etc/coralspace/secrets_key
```

Keep the file out of the repository. `serve` runs as the user 65532, which must be able to read it.

## Compose files

`COMPOSE_FILE` in `.env` lists the files that `docker compose` puts together, with a comma between them.

| File | Adds |
|---|---|
| `compose.yaml` | The platform |
| `examples/keycloak/` | An [identity provider](sign-in.md#keycloak-to-try-it-out), to try it out |
| `examples/source-postgres/`, `examples/external-s3/` | With the profile `demo`, a [database to load](integrations/ingestion/dlt.md#try-it) and [storage outside](integrations/storage/s3.md#try-it) |
| `compose.kiri.yaml` | What Docker on Kiri needs |

For a platform that you keep, take the examples out. Put changes of your own in a file beside these, as above, so that
`compose.yaml` stays as it comes.

## Ports

| Port | For | Opens on |
|---|---|---|
| 8080 | The console, the API, the catalog and its tokens | `CORALSPACE_BIND` |
| 9000 | The built-in storage, for clients outside | `CORALSPACE_BIND` |
| 8180, 9001 | The examples | `127.0.0.1`, always |

`CORALSPACE_BIND` is `127.0.0.1` at first, so only this machine reaches them. Coralspace speaks plain HTTP. To open it
to a network:

1. Change the [secrets](#secrets), and use an [identity provider of your own](sign-in.md#your-own-provider).
2. Put a reverse proxy with TLS in front of each port, on this machine, and leave `CORALSPACE_BIND` as it is. The proxy
   must pass on the `Host` header unchanged.
3. Set `serve.public_url` to the address of the proxy for 8080, and `storage.built_in.published_endpoint` to that for
   9000.
