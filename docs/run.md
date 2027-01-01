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

The console is at <http://127.0.0.1:8080>. Settings are in `deploy/compose/coralspace.yaml` and `.env`.

The secrets in `.env.example` are public. Before you start a platform that you keep or open to a network, change them in
`.env`; the file says how. Keep a copy of `CORALSPACE_SECRETS_KEY`: without it, the secrets in the database are lost.

To try [storage outside the platform](integrations/storage/s3.md#try-it), start it with `--profile demo`.

Sign in as `alice`, password `alice`. The account comes from an example identity provider; [Sign-in](sign-in.md) shows
how to use your own.
