---
weight: 125
title: "Users & login"
description: "Optional login with any OpenID Connect provider."
icon: "lock"
draft: false
toc: true
---

By default Soulsolid has **no login**: anyone who can reach the port can use it, and
create [API tokens](./mcp.md). Keep it on a trusted network, or turn login on.

## OpenID Connect

With `auth.enabled: true`, signing in goes through an OpenID Connect provider (Authentik,
Keycloak, Pocket ID, ...).

```yaml
auth:
  enabled: true
  publicURLs:
    - https://music.example.com
    - http://192.168.1.50:3535
  oidc:
    issuer: https://id.example.com
    clientID: soulsolid
    clientSecret: !env_var OIDC_CLIENT_SECRET
```

- `publicURLs` lists the base URLs you reach Soulsolid at. Requests are matched to one by
  `Host` header, falling back to the first. Register `<publicURL>/auth/callback` as a
  redirect URI at the provider for each.
- `oidc.issuer` must serve `<issuer>/.well-known/openid-configuration`. It has to be
  reachable when Soulsolid starts.
- `oidc.cimd: true` replaces `clientID` and `clientSecret` with a Client ID Metadata
  Document served at `<publicURL>/auth/client-metadata.json`: just allowlist that URL at
  the provider. Only some providers support it, such as Pocket ID.

Auth settings are read at startup and can only be changed in the config file. Saving
settings from the web interface rewrites that file with `!env_var` values filled in.

## Who gets access

The library is shared: **everyone your provider lets sign in to this client has full
access**, so restrict that at the provider. Only API tokens are per user.

With login on, the [HTTP API](../api.md) needs a signed-in session too; API tokens only
work for `/mcp`. `/health` and the static assets stay public. Players or scripts that
fetch Soulsolid URLs without a session stop working.

A session lasts 30 days. Sign out from the Settings page.
