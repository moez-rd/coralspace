---
title: Run
sidebar_position: 2
---

# Run

Needs Docker Engine 28 or newer, with Compose.

```sh
cd deploy/compose
cp .env.example .env
docker compose up --build
```

On Linux, first set `CORALSPACE_DOCKER_GID` in `.env` to the group of Docker's socket, which
`stat -c %g /var/run/docker.sock` prints.

The console is at <http://127.0.0.1:8080>. Settings are in `deploy/compose/coralspace.yaml` and `.env`.

The secrets in `.env.example` are public. Before you start a platform that you keep or open to a network, change them in
`.env`; the file says how. Keep a copy of `CORALSPACE_SECRETS_KEY`: without it, the secrets in the database are lost.

The launcher starts the containers of runs, so it holds Docker's socket. Whoever holds that is root on the machine: the
launcher has no other secret than its token and opens no port. Each run gets a network of its own in
`CORALSPACE_RUN_SUBNETS`. `docker compose stop` and `down` stop the runs that are going on, which then fail.

`query` runs [SQL](sql.md), in the memory that `CORALSPACE_QUERY_MEMORY` gives it, 4 GiB at first. `query` in `coralspace.yaml`
divides it among the queries that run at once. If it crashes, the rest goes on. It reaches only `serve`, the built-in
storage and, through the proxy `egress`, [storage outside](integrations/storage/s3.md) that projects registered.
`egress` lets through the hosts of that storage and no others; its log names what it refused.

Compose does not build the images of the tools. Without them, no run starts:

```sh
docker build --tag coralspace-dlt:dev --file ../../runners/dlt/Dockerfile ../../runners
docker build --tag coralspace-dbt:dev --file ../../runners/dbt/Dockerfile ../../runners
```

With `--profile demo`, a [database to load](integrations/ingestion/dlt.md#try-it) and
[storage outside the platform](integrations/storage/s3.md#try-it) start too.

Sign in as `alice`, password `alice`. The account comes from an example identity provider; [Sign-in](sign-in.md) shows
how to use your own.
