---
title: Install on a server
description: One-line install, manual binary, or Docker Compose, plus how to verify a release.
sidebar:
  order: 2
---

## One line

The install script pulls the binary, checks its signature, makes a `portlyn` system user, drops a systemd unit, and runs `init` if you hand it a domain and email:

```bash
curl -fsSL https://get.portlyn.dev \
  | sudo PORTLYN_DOMAIN=portlyn.example.com PORTLYN_ADMIN_EMAIL=you@example.com sh
```

Leave the env vars off to install the binary and unit only, then configure it yourself.

On a stripped-down box without `curl` or `sudo` (a minimal LXC, say), install the prerequisites first (`apt-get install -y curl ca-certificates`), or fetch the script with `wget` and run it as root:

```bash
wget -qO- https://get.portlyn.dev | sh
```

Signature checking uses `cosign` if it is on the box. If it isn't, the script fetches the pinned cosign build and checks it against a SHA-256 digest written into the script itself, then verifies the release with that. If neither path works the install stops. A binary you just downloaded is not allowed to vouch for itself. Set `ALLOW_UNSIGNED=1` to skip the signature and settle for the checksum.

## Manual binary

```bash
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/portlyn-linux-amd64 -o portlyn
chmod +x portlyn
sudo mv portlyn /usr/local/bin/portlyn
sudo portlyn init
sudo portlyn
```

The systemd unit lives at [`scripts/portlyn.service`](https://github.com/portlyn/Portlyn/blob/main/scripts/portlyn.service). It expects the binary at `/usr/local/bin/portlyn` and the `.env` at `/var/lib/portlyn/.env`.

## Verify a release

Every tag is signed with keyless Cosign through Sigstore. For a production box, check it before you run anything.

For a first install, use `cosign`. An already installed `portlyn` you trust can check a new download for you:

```bash
portlyn verify-release --checksums checksums.txt --bundle checksums.txt.bundle.json
```

but a binary you just downloaded must not verify itself, it would simply report success. By hand with `cosign`:

```bash
cosign verify-blob \
  --certificate checksums.txt.pem \
  --signature   checksums.txt.sig \
  --certificate-identity-regexp '^https://github\.com/Portlyn/Portlyn/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' \
  --certificate-oidc-issuer     https://token.actions.githubusercontent.com \
  --certificate-github-workflow-repository Portlyn/Portlyn \
  --certificate-github-workflow-trigger    push \
  checksums.txt
```

Only `release.yml` running on a pushed tag passes this. For a specific tag, add `--certificate-github-workflow-ref refs/tags/<tag>` to `cosign`, or `--tag <tag>` to `verify-release`.

## Non-interactive setup

`init --non-interactive` never prompts. Every value comes from a flag or an env var, and the admin password is generated (and written to the `.env`) if you don't supply one:

```bash
portlyn init --non-interactive \
  --domain portlyn.example.com \
  --admin-email you@example.com \
  --admin-password "$(openssl rand -base64 24)" \
  --dns-provider cloudflare --dns-token "$CF_TOKEN"
```

Env equivalents: `PORTLYN_DOMAIN`, `PORTLYN_ADMIN_EMAIL`, `PORTLYN_ADMIN_PASSWORD`, `PORTLYN_ACME_EMAIL`, `PORTLYN_DNS_PROVIDER`, `PORTLYN_DNS_TOKEN`, `PORTLYN_NONINTERACTIVE=true`.

## Docker Compose

```bash
git clone https://github.com/portlyn/Portlyn.git
cd Portlyn
cp .env.docker.example .env.docker
# fill in secrets and admin credentials
docker compose --env-file .env.docker up -d
```

The stack follows the current major version of `ghcr.io/portlyn/portlyn`. Pin it with `PORTLYN_IMAGE_TAG=v1.2.3`. The admin UI is served by that same container. If the pull is denied the packages are private for that build, so either `docker login ghcr.io` or build locally:

```bash
docker compose --env-file .env.docker -f docker-compose.yml -f docker-compose.dev.yml up -d --build
```

The bundled Postgres talks to the hub over the private compose network with `sslmode=disable`. Portlyn treats a plaintext link to a private or container-local database as fine (it warns, doesn't refuse). For an external database use `sslmode=require` or stronger.
