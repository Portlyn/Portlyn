<p align="center">
  <img src="assets/logo.svg" alt="Portlyn logo" width="120" />
</p>

<h1 align="center">Portlyn</h1>

<p align="center">
  An identity aware reverse proxy with a built in WireGuard tunnel.<br />
  A self hosted Go hub for TLS, per route authentication, and routing,
  plus an optional node agent for machines behind NAT or CGNAT.
</p>

<p align="center">
  <a href="https://github.com/portlyn/Portlyn/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/portlyn/Portlyn/ci.yml?branch=main&label=ci"></a>
  <a href="https://github.com/portlyn/Portlyn/releases"><img alt="Release" src="https://img.shields.io/github/v/release/portlyn/Portlyn?include_prereleases&sort=semver"></a>
  <img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/portlyn/Portlyn?label=go">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MIT-blue"></a>
</p>

<p align="center">
  <a href="#overview">Overview</a> |
  <a href="#features">Features</a> |
  <a href="#installation">Installation</a> |
  <a href="#use-cases">Use cases</a> |
  <a href="https://docs.portlyn.dev">Documentation</a> |
  <a href="SECURITY.md">Security</a>
</p>

<p align="center">
  <img src="assets/screenshots/dashboard.png" alt="Portlyn admin dashboard" width="420" />
  <img src="assets/screenshots/route-login.png" alt="Route login as seen by an end user" width="420" />
</p>

<p align="center">
  <img src="assets/gif/hero.gif" alt="Add a service in the Portlyn admin UI" width="820" />
</p>

## Overview

Portlyn is a self hosted reverse proxy that combines routing, TLS, identity, and a WireGuard tunnel in a single Go binary. It exposes private services on your own domain over HTTPS, gates them with the authentication method that fits each route, and can reach machines behind NAT or CGNAT through an embedded userspace tunnel.

It is built for homelabs and small teams that want one process instead of stitching together Traefik, Authelia or Authentik, and WireGuard separately. Configuration lives in an admin UI; routes, identity providers, certificates, nodes, and audit are all first class resources.

The hub runs as one container, as a standalone binary, or as a Docker Compose stack with PostgreSQL, Loki, Alloy, and Grafana. The node agent is a separate small binary that dials out to the hub over WireGuard, so the machines behind the firewall never listen for inbound traffic.

## Features

### Routing and access control

- Per service routes by domain and path
- Several targets per service with failover or spreading, and Wake on LAN for machines that sleep
- Maintenance pages, redirects, own headers, upload and time limits, compression, HTTP/2 and gRPC targets per service
- Raw TCP and UDP port forwards for game servers, SSH and the like, directly or through a node
- Game servers: ports of 36 games, friends join by a link or from their start page, many Minecraft servers on one port, players online
- Finds Docker and Podman containers on the hub and its nodes and publishes them with one click or by label
- SSH and VNC in the browser, behind the same sign-in as every other service
- Access modes: `public`, `authenticated`, `restricted`
- Access methods per route: session, OIDC SSO, PIN, email code, shared link, device certificate
- Keys per service for mobile apps and scripts, limited to paths and reading if needed, and ready rules for the mobile apps of Jellyfin, Immich, Nextcloud, Home Assistant and others
- User groups and service groups for reusable policy and rules, and single people per service
- Rules by address, country, network operator, path and method
- Named networks that can follow the public address of a node
- Lockdown that closes everything public at once
- People who are not let in can ask for access, an admin answers with one click
- Access windows with timezone aware weekday and time ranges
- IP allow and block lists, country allow and block lists and blocked network operators, per service and port. The country database loads and updates itself
- CrowdSec LAPI integration with periodic decisions pull and usage metrics for `cscli metrics`

### Identity

- Invitations by link, QR code or email. The person sets a password or a passkey
- Local password authentication with bcrypt
- Single sign-on with several providers: Google, Microsoft Entra ID, GitHub, Authentik, Authelia, Keycloak, Pocket ID, Zitadel, Kanidm or any other with OpenID Connect
- Test sign-in that shows the claims, groups and admin rights from claims, approval of new accounts
- TOTP MFA with recovery codes
- WebAuthn passkeys parallel to TOTP, registration and login
- Shared links per service with an end and a number of people, and a list of who is in
- Email code based one time passwords for routes that do not require accounts
- Pages and emails for visitors in English, German, French, Spanish, Italian, Dutch, Polish and Portuguese
- Optional mandatory MFA for admins with a bootstrap wizard that cannot be skipped before enrollment

### Certificates

- Requested by itself for every new service and domain, over HTTP-01 or DNS-01
- One certificate for a domain and its wildcard as soon as a DNS provider is connected
- DNS providers: Cloudflare, Hetzner, netcup, IONOS, OVHcloud, Porkbun, INWX, deSEC, Gandi, Duck DNS, AWS Route 53, DigitalOcean
- Shows whether each domain points to the server and creates missing records at the DNS provider
- Names the step that failed and tries again when the cause is gone
- Multi SAN issuance, Let's Encrypt production and staging, own ACME authorities
- Automatic renewal, import of own certificates
- DNS provider credentials encrypted at rest with AES-256-GCM and Argon2id derived keys

### Tunnel

- Userspace WireGuard server in the same process, backed by `wireguard-go` and gVisor netstack
- No kernel module and no `wg-quick` glue. The tunnel itself runs in userspace; binding privileged ports may still need root, Linux capabilities, or a fronting proxy depending on the deployment
- Per node WireGuard keypairs that never leave the node, enrollment via single use tokens
- Node agent for Linux, macOS, Windows, Docker and NAS systems, installed with one command from the dashboard
- Per service routing through a tunnel node by setting `node_id` on the service
- Nodes report their local networks, one click shares a LAN with your devices
- Roaming clients with a WireGuard config and QR code for the official WireGuard app
- Devices sign their person in, open services by name in the tunnel, and can be limited to nodes, networks and ports

### Audit and operations

- Hash chained audit log with previous hash verification and optional retention (`AUDIT_RETENTION_DAYS`)
- Request log with search, live view and CSV export, kept in daily files for as long as you choose
- Traffic per service, port and country, with alerts for a monthly limit
- Alerts by email and webhook when a service, a node, a certificate or a backup fails, and uptime per service
- Webhook fan out to Slack, Discord, ntfy, and generic JSON, signed with HMAC-SHA256
- One encrypted backup file, nightly copies, and a restore that also moves between SQLite and PostgreSQL
- Per service exposure scanner with DNS, TLS, header, redirect, and auth posture checks
- The whole setup as a YAML file: export, dry run, apply, follow a file from Git, import from Pangolin and Nginx Proxy Manager
- Access tester and per request decision trace for troubleshooting policy denials

### Supply chain

- Releases are built from GitHub Actions and signed with Cosign keyless via Sigstore
- Self update verifies the SHA-256 checksum and the full Sigstore certificate chain through sigstore-go against an embedded TUF trust root before atomic swap
- No telemetry and no analytics SDK. The hub checks GitHub for new releases every 12 hours and sends no instance data. Turn it off with `UPDATE_CHECK=false`. Once you turn on country lookup, it also downloads the country database from GitHub or DB-IP

## Installation

One container, no variables:

```bash
docker run -d --name portlyn --restart unless-stopped \
  -p 80:80 -p 443:443 -p 51820:51820/udp \
  -v portlyn:/data ghcr.io/portlyn/portlyn:1
docker logs portlyn
```

The log shows a link. Open it to create the first account or to restore a backup. The same as a Compose file: [docker-compose.single.yml](docker-compose.single.yml).

Without Docker, one line on Linux (downloads, verifies checksum + Cosign signature, creates a system user, installs the systemd unit). It ends with the same link:

```bash
curl -fsSL https://raw.githubusercontent.com/portlyn/Portlyn/main/scripts/install-hub.sh | sudo sh
```

Locked out? `portlyn rescue` on the server, or `docker exec portlyn portlyn rescue`, prints a one-time link that sets a new password.

Or install the single binary manually:

```bash
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/portlyn-linux-amd64 -o portlyn
chmod +x portlyn
sudo mv portlyn /usr/local/bin/portlyn
sudo portlyn
```

It keeps its data in the current folder and prints the same link. For scripted installs, `portlyn init --non-interactive` writes a `.env` file with secrets and the admin account, and `portlyn doctor` validates the whole environment in one pass.

To try the binary locally without a domain, TLS or root, run `PORTLYN_DOMAIN=localhost ./portlyn init --non-interactive && ./portlyn` and open `http://localhost:8000`.

For production installs, verify the SHA-256 checksum and the Sigstore signature of the binary before running it. The full verification procedure is in [docs/INSTALL.md](docs/INSTALL.md).

Docker Compose with PostgreSQL, Loki and Grafana:

```bash
git clone https://github.com/portlyn/Portlyn.git
cd Portlyn
cp .env.docker.example .env.docker
# edit secrets and admin credentials in .env.docker
docker compose --env-file .env.docker up -d
```

The Compose stack follows the current major version of `ghcr.io/portlyn/portlyn`. Pin it with `PORTLYN_IMAGE_TAG=v1.2.3`. The admin UI ships inside that image, so there is no separate frontend container. To build it locally, add the dev overlay (`-f docker-compose.yml -f docker-compose.dev.yml up -d --build`).

Detailed steps for release verification with Cosign, node agent enrollment, configuration, and the production checklist are in [docs/INSTALL.md](docs/INSTALL.md).

### Update

`docker pull ghcr.io/portlyn/portlyn:1` and a new container on the same volume, or `sudo portlyn update` for the binary. Read the upgrade notes in the [changelog](CHANGELOG.md) first. Details are in [Update](https://docs.portlyn.dev/operations/update/).

## Use cases

- **Expose a homelab service on your own domain** without opening inbound ports. A node agent on the home machine dials the hub on a VPS; the hub terminates TLS and forwards traffic through the tunnel.
- **Put authentication in front of any internal tool**, whether or not it has its own login. A PIN or one time email code is enough for low friction sharing; OIDC SSO and passkey based MFA cover the admin and team cases.
- **Simplify smaller self hosted setups** that would otherwise need Traefik, Authelia or Authentik, and WireGuard as separate components plus their glue.

## What Portlyn is not

- Not a CDN and not protection against volumetric L3/L4 DDoS
- Not a Web Application Firewall; it does not inspect request bodies
- Not multi tenant; all admins see all services
- Not a mature HA edge cluster. Several hubs can share a PostgreSQL and a Redis and that mode is documented in [docs/HA-DEPLOYMENT.md](docs/HA-DEPLOYMENT.md), but there is no automated failover testing behind it yet. Plan for a single hub unless you are willing to verify the cluster path yourself
- Not a replacement for fixing vulnerable upstream applications

## Screenshots

<p align="center">
  <img src="assets/gif/auth-pin.gif" alt="Per route PIN authentication" width="820" />
</p>

<p align="center">
  <img src="assets/screenshots/service-detail.png" alt="Service detail page" width="420" />
  <img src="assets/screenshots/node-detail.png" alt="Node detail page with tunnel status" width="420" />
</p>

<p align="center">
  <img src="assets/screenshots/audit-log.png" alt="Hash chained audit log" width="820" />
</p>

## Documentation

- [Installation and configuration](docs/INSTALL.md)
- [Production hardening](docs/PRODUCTION-HARDENING.md)
- [Security policy and threat model](SECURITY.md)
- [Release process](docs/RELEASE.md)
- [Backup and restore](docs/BACKUP-RESTORE.md)
- [HA deployment notes](docs/HA-DEPLOYMENT.md)
- [Secret rotation](docs/SECRET-ROTATION.md)
- [Getting back in](docs/RECOVERY-BREAKGLASS.md)
- [OpenAPI specification](openapi.yaml)
- [Changelog](CHANGELOG.md)

## Contributing

Issues, PRs, and discussions are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md). To report a vulnerability privately, see [SECURITY.md](SECURITY.md).

## License

Portlyn is released under the [MIT License](LICENSE). See [LICENSING.md](LICENSING.md) for details.
