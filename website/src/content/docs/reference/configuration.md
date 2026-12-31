---
title: Configuration
description: The environment variables that matter, and what init sets for you.
sidebar:
  order: 1
---

Everything is driven by environment variables, usually through the `.env` that `init` writes. Run `portlyn doctor` any time to check the whole set at once.

## The minimum for production

```env
FRONTEND_BASE_URL=https://portlyn.example.com
ADMIN_EMAIL=you@example.com
ADMIN_PASSWORD=a long random value
REQUIRE_MFA_FOR_ADMINS=true

JWT_SECRET=...
JWT_SIGNING_SECRET=...
SESSION_BRIDGE_SECRET=...
OIDC_STATE_SECRET=...
MFA_ENCRYPTION_SECRET=...
CSRF_SECRET=...
DATA_ENCRYPTION_SECRET=...
AUDIT_HMAC_SECRET=...
```

Each secret has to be unique and at least 32 characters. `init` generates them; don't reuse one across two variables.

## Database

Postgres, which the Docker stack uses:

```env
DATABASE_DRIVER=postgres
DATABASE_URL=postgres://user:pass@host:5432/portlyn?sslmode=require
```

SQLite, the default for the standalone binary:

```env
DATABASE_DRIVER=sqlite
DATABASE_PATH=/var/lib/portlyn/portlyn.db
```

`sslmode=disable` is rejected for a public database host. It's allowed (with a warning) for a private or container-local one, since that link isn't crossing an untrusted network.

## Reaching the dashboard early

- `BOOTSTRAP_ADMIN_ENABLED` serves the dashboard on the raw IP or loopback before a domain exists. `init` and the Docker Compose file both set it to `true`. With it on but remote access off, hitting the server by IP returns a short page telling you how to get in, instead of a bare 404.
- `BOOTSTRAP_ADMIN_ALLOW_REMOTE` drops the local-only guard so a remote browser can reach that bootstrap dashboard. Off by default. See [First boot and TLS](/guides/tls/).

## Signing in

- `REFRESH_TOKEN_TTL` is how long people stay signed in without using Portlyn, on the dashboard and on services. Default `720h` (30 days), every use starts it again.
- `TOKEN_TTL` is the life of the access token the dashboard renews in the background. Default `30m`.
- `ROUTE_AUTH_TTL` is how long a PIN or an email code opens a service. Default `12h`.
- `AUTH_RATE_LIMIT_ATTEMPTS` is the number of wrong passwords per address and account within `AUTH_RATE_LIMIT_WINDOW`. Default `10` in `10m`. One account over all addresses and one address over all accounts get ten times as many. PINs and email codes are limited to the same number per address and service. An IPv6 address counts as its /64.
- `OIDC_MANAGE_ROLES` lets the provider give and take admin rights at each sign-in. It only applies once an admin value is set for the role claim, and the last admin always stays one. Default `true`.

## Certificates

Certificates need no variables. These change what the hub does by itself:

- `ACME_ENABLED=false` turns automatic certificates off. `true` makes the hub refuse to start when it cannot listen on `PROXY_HTTPS_ADDR`, without a value it starts anyway and requests nothing. It is also off while `TLS_CERT_FILE` names an own certificate, unless it is set to `true`.
- `ACME_CA_URL` names an own ACME authority. The hub then requests names such as `nas.lan` too.
- `ACME_RENEW_WITHIN` is the time before expiry from which certificates are renewed, 30 days by default.
- `ACME_LEADER=false` keeps one instance of a [cluster](/operations/ha-deployment/) from renewing.
- `REDIRECT_HTTP_TO_HTTPS` and `ACME_EMAIL` fix the settings of the same name in the dashboard under **Settings**, **HTTPS**.

## Behind a proxy

- `TRUSTED_PROXY_CIDRS` lists the CIDRs of a fronting proxy you trust for `X-Forwarded-*`. Required if you set `NODE_TRUST_FORWARDED_PROTO=true`. The proxy has to send `X-Forwarded-For` and `X-Forwarded-Proto`, for services as well as for the dashboard and its nodes.

## Reaching internal services

Portlyn blocks its own outbound requests from reaching private addresses, which stops an SSRF from hitting your LAN or a cloud metadata endpoint. If your OIDC provider or audit webhook receiver genuinely lives on an internal address, two opt-ins relax that, one client at a time:

- `OIDC_ALLOW_PRIVATE_ISSUER` lets every sign-in provider be at an RFC1918 address. Off by default, the dashboard has a switch for each provider.
- `AUDIT_WEBHOOK_ALLOW_PRIVATE_TARGETS` lets audit webhooks post to an RFC1918 address. Off by default.

Both keep loopback and the cloud metadata address (`169.254.169.254`) blocked, and both cover the save-time validation and the actual connection, so a DNS rebind can't slip past. `doctor` warns while either is on.

## Finding containers

- `PORTLYN_DOCKER_HOST` is where the hub or a node agent reads the [containers](/guides/docker/) of its machine, for example `tcp://127.0.0.1:2375` for a socket proxy. Without it, the local Docker or Podman socket is used if it is readable. `off` turns it off.

## When a lookup is not possible

- `GEOIP_FAIL_OPEN` lets visitors pass services with [country or operator rules](/guides/countries/) while the country database is missing. Off by default, so they are refused.
- `CROWDSEC_FAIL_OPEN` lets visitors pass while CrowdSec does not answer. On by default.

## Setup file

`PORTLYN_SETUP_FILE` is a YAML file or folder that the hub follows. See [Setup as a file](/guides/setup-as-a-file/).

## Before you go live

- `ALLOW_INSECURE_DEV_MODE=false`
- `OTP_RESPONSE_INCLUDES_CODE=false`
- The redirect to HTTPS under **Settings**, **HTTPS** once certificates work
- `REQUIRE_MFA_FOR_ADMINS=true`, and actually enroll every admin
- `FRONTEND_BASE_URL` and `CORS_ALLOWED_ORIGINS` on the real hostname

The [production hardening](/operations/production-hardening/) page goes deeper.
