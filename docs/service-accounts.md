---
title: Service accounts
sidebar_position: 9
---

# Service accounts

A service account is a member of a project that is no person. Clients outside the platform, such as
[dbt on your own computer](integrations/transformation/dbt.md#develop-models-on-your-own-computer), sign in with one. It
is never an owner, so it reaches only what [grants](grants.md) give it; a new one reaches nothing.

[Owners](projects.md#owners-and-members) manage them in the console under **Access → Service accounts**. A name takes
1 to 40 lowercase letters, digits and `_`, starts with a letter, is unique in the project and never changes.

[Ingestions and transformations](ingestions-and-transformations.md) run as one too. An account that one of them runs as
cannot be deleted. Their runs need no secret of it: each gets a token of its own, which is refused once the run has
ended.

## Secrets

An account signs in with its client id and a client secret. Creating the account makes the first secret.

- A secret is shown once. Coralspace keeps only its hash and its last four characters, to tell it from another.
- An account has at most two, so one can be replaced without a gap: create the second, move every client to it, revoke
  the first.
- The list shows when each was last used to get a token.

## Tokens

A client trades its credentials for a token, which lives for one hour:

```sh
curl http://127.0.0.1:8080/oauth/token \
  -d grant_type=client_credentials -d client_id=… -d client_secret=…
```

The credentials may also come as HTTP Basic authentication. The token opens the catalogs, never the platform API.

| Change | Effect |
|---|---|
| The account is disabled or deleted, or its project is deleted | Its tokens are refused at the next request |
| It is enabled again | Its tokens work again until they expire |
| A secret is revoked | It gets no new token. Those it got work until they expire, for an hour at most |

[Storage keys](catalogs.md#storage-keys) that a client already has outlive all of these until they expire.

## Signing keys

Tokens are JWTs signed with RS256. Their issuer is `public_url` of `coralspace.yaml`: once that changes, tokens given
before are refused.

- The public keys are at `/.well-known/jwks.json`.
- `serve` makes a new key every seven days, and publishes it an hour before it signs. The old one stays published until
  its last token has expired.
- The private keys are in the database, sealed with `CORALSPACE_SECRETS_KEY`.

## Connecting an Iceberg client

| Setting | Value |
|---|---|
| Catalog URI | `<public_url>/iceberg` |
| Token endpoint | `<public_url>/oauth/token` |
| Credential | `<client id>:<client secret>` |
| Warehouse | `<project>/<catalog>`, such as `sales/lake` |

A warehouse that the account may not read is not found, as one that does not exist.
