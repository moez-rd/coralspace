---
title: Sign-in
sidebar_position: 4
---

# Sign-in

Users sign in through an OpenID Connect provider of your choice. Coralspace keeps no passwords. Whoever the provider
lets in becomes a user of the platform, if the provider has verified their email, and reaches nothing until someone
adds them to a [project](projects.md).

## Keycloak, to try it out

`.env.example` turns on the example in `examples/keycloak/`: Keycloak at <http://127.0.0.1:8180>, with these users.

| User | Password | |
|---|---|---|
| `alice` | `alice` | Platform admin |
| `bob` | `bob` | |

Its passwords and secret are public. Do not use it for real data.

## Your own provider

1. Create a confidential client (a "web application") at the provider:

   | Setting | Value |
   |---|---|
   | Flow | Authorization Code, with PKCE (`S256`) |
   | Redirect URI | `<public_url>/auth/callback`, such as `http://127.0.0.1:8080/auth/callback` |
   | Post-logout redirect URI | `<public_url>/sign-in`, if the provider has such a setting |

2. In `deploy/compose/.env`, take `../../examples/keycloak/compose.yaml` out of `COMPOSE_FILE`, and set
   `CORALSPACE_OIDC_CLIENT_SECRET` to the client's secret.
3. In `deploy/compose/coralspace.yaml`, set `oidc` and `platform_admins`.
4. Run `docker compose up --build --detach --remove-orphans`, which also removes the example's Keycloak.

The ID token must hold `email` and `email_verified`. An account whose email is not verified is refused.

### Google

Create an OAuth client of type *Web application* in the Google Cloud console, with the redirect URI above.

```yaml
oidc:
  issuer: https://accounts.google.com
  client_id: 1234-abcd.apps.googleusercontent.com
platform_admins: [you@example.com]
```

- Every Google account that the consent screen allows can sign in. With Google Workspace, set its user type to
  *Internal* to let in only your organization.
- Google cannot end its session on request. Signing out of Coralspace leaves the browser signed in at Google.
