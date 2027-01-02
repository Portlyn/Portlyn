# Installation and configuration

Portlyn ships as two binaries: a hub (`portlyn`) and an optional node agent (`portlyn-nodeagent`). The hub can run from a single binary on a Linux host or via Docker Compose. The node agent runs on machines behind NAT or CGNAT and dials out to the hub over WireGuard.

## One container

```bash
docker run -d --name portlyn --restart unless-stopped \
  -p 80:80 -p 443:443 -p 51820:51820/udp \
  -v portlyn:/data ghcr.io/portlyn/portlyn:1
docker logs portlyn
```

Or with Compose, saved as `docker-compose.yml` in an empty folder and started with `docker compose up -d`:

```yaml
services:
  portlyn:
    image: ghcr.io/portlyn/portlyn:1
    container_name: portlyn
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
      - "51820:51820/udp"
    volumes:
      - portlyn:/data

volumes:
  portlyn:
    name: portlyn
```

Everything is in the volume `portlyn`: the SQLite database, the certificates, the nightly backups and the keys, which the hub makes itself.

## First start

A hub without an account prints a link to its log:

```
http://203.0.113.9/setup?code=...
```

In a container the hub does not know the address of the server, so the link says `localhost`. Until there is an account, every address of the hub shows only the setup page, and the page does nothing without the code. A restart makes a new code.

- **Start new** asks for the address of the dashboard, an email and a password. A domain gets HTTPS. The address you opened keeps working until an admin signs in at the domain.
- **Restore a backup** takes a backup file and its passphrase. The hub takes over the data and the keys of the backup.

The address is stored in the database. You can change it under **Settings**, **General**, without a restart. `FRONTEND_BASE_URL` fixes it instead.

The setup page does not appear when `ADMIN_EMAIL` and `ADMIN_PASSWORD` or `OIDC_ENABLED` are set.

## Try it locally (no domain, no TLS, no root)

To kick the tyres before any real deployment:

```bash
PORTLYN_DOMAIN=localhost ./portlyn init --non-interactive
./portlyn
```

The `localhost` domain makes `init` write a local profile: plain HTTP, ACME disabled, the dashboard on `http://localhost:8000` (an unprivileged port, so no `sudo`). The admin account is `admin@localhost`; read its generated password with `grep '^ADMIN_PASSWORD=' .env`.

Portlyn's config validation is strict on purpose (no non-localhost URL without TLS, unique 32+ char secrets, and so on). If a start-up ever fails, run `./portlyn doctor` to see **every** problem at once with a fix hint instead of one at a time.

## Verify a release

Every tagged release is signed with Cosign keyless via Sigstore. Verify before running anything in production.

```bash
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/portlyn-linux-amd64 -o portlyn
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/checksums.txt     -o checksums.txt
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/checksums.txt.sig -o checksums.txt.sig
curl -L https://github.com/portlyn/Portlyn/releases/latest/download/checksums.txt.pem -o checksums.txt.pem

sha256sum -c checksums.txt --ignore-missing

cosign verify-blob \
  --certificate checksums.txt.pem \
  --signature   checksums.txt.sig \
  --certificate-identity-regexp '^https://github\.com/Portlyn/Portlyn/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' \
  --certificate-oidc-issuer     https://token.actions.githubusercontent.com \
  --certificate-github-workflow-repository Portlyn/Portlyn \
  --certificate-github-workflow-trigger    push \
  checksums.txt
```

This only accepts `release.yml` running on a pushed tag. If you downloaded a specific tag instead of `latest`, add `--certificate-github-workflow-ref refs/tags/<tag>` too.

## One line install

The install script downloads the binary, verifies its SHA-256 checksum and Cosign signature, creates a `portlyn` system user and installs the systemd unit. It ends with the link from [First start](#first-start):

```bash
curl -fsSL https://raw.githubusercontent.com/portlyn/Portlyn/main/scripts/install-hub.sh | sudo sh
```

With a domain and an email it runs `portlyn init` instead and writes the settings to `/var/lib/portlyn/.env`:

```bash
curl -fsSL https://raw.githubusercontent.com/portlyn/Portlyn/main/scripts/install-hub.sh \
  | sudo PORTLYN_DOMAIN=portlyn.example.com PORTLYN_ADMIN_EMAIL=admin@example.com sh
```

Signature verification always runs against a verifier the installer did not just download from the Portlyn release channel. If `cosign` is on the machine it is used. If not, the script pulls the pinned cosign build from the Sigstore releases and checks it against a SHA-256 digest hard-coded in the script before using it. If neither works the install aborts. The downloaded Portlyn binary never verifies itself. Pass `ALLOW_UNSIGNED=1` to drop to checksum-only verification.

## Single binary (manual)

```bash
chmod +x portlyn
sudo mv portlyn /usr/local/bin/portlyn
sudo portlyn init
sudo portlyn
```

Without `init` the hub keeps its data in the current folder and prints the link from [First start](#first-start). `portlyn init` generates secrets, writes a `.env` file, prepares the data directory, and creates the admin account. Existing `.env` files are preserved unless you pass `--force`.

The systemd unit is shipped at [`scripts/portlyn.service`](../scripts/portlyn.service). It expects the binary at `/usr/local/bin/portlyn` and reads `/var/lib/portlyn/.env` if there is one.

### Non-interactive setup (CI / config management)

`portlyn init --non-interactive` never prompts. Every value comes from a flag or environment variable, and the admin password is auto-generated (and printed once) if not supplied:

```bash
portlyn init --non-interactive \
  --domain portlyn.example.com \
  --admin-email admin@example.com \
  --admin-password "$(openssl rand -base64 24)" \
  --dns-provider cloudflare --dns-token "$CF_TOKEN"
```

Equivalent environment variables: `PORTLYN_DOMAIN`, `PORTLYN_ADMIN_EMAIL`, `PORTLYN_ADMIN_PASSWORD`, `PORTLYN_ACME_EMAIL`, `PORTLYN_DNS_PROVIDER`, `PORTLYN_DNS_TOKEN`, and `PORTLYN_NONINTERACTIVE=true`.

### Validate the configuration

`portlyn doctor` (alias `portlyn config check`) validates the full environment and lists **every** problem at once with a fix hint, instead of failing on the first one. It exits non-zero if any blocking error remains, so it works as a pre-start gate in CI:

```bash
portlyn doctor
```

## Docker Compose with PostgreSQL and Grafana

```bash
git clone https://github.com/portlyn/Portlyn.git
cd Portlyn
cp .env.docker.example .env.docker
# edit secrets and admin credentials in .env.docker
docker compose --env-file .env.docker up -d
```

The default `docker-compose.yml` follows the current major version of `ghcr.io/portlyn/portlyn`. Pin it with `PORTLYN_IMAGE_TAG=v1.2.3`.

If the pull fails with `denied` / `unauthorized`, the GHCR packages are private for that build. Either authenticate (`docker login ghcr.io`) or build the images locally with the dev overlay instead of pulling them:

```bash
docker compose --env-file .env.docker -f docker-compose.yml -f docker-compose.dev.yml up -d --build
```

The bundled PostgreSQL connects over the private Compose network with `sslmode=disable`. Portlyn treats a plaintext link to a private or container-local database host as acceptable (it emits a warning, not an error). For an external database, use `sslmode=require` or stronger. The config validator rejects `sslmode=disable` to a public host.

## First boot and TLS onboarding

Portlyn is reachable immediately after start, before any real certificate exists:

1. **Install and start.** The hub generates a short-lived self-signed bootstrap certificate on demand for whichever hostname (or server IP) it is asked for.
2. **Open the dashboard** at `https://<your-domain>` and accept the temporary certificate warning. Log in with the admin account from `init`.
3. **Wait for the certificate.** The hub requests one for the domain of the dashboard and later for every service. The setup shows how far it is and what is missing. When port 80 cannot be reached from the internet, connect a DNS provider.
4. The warning disappears as soon as the certificate is there.

### Reaching the dashboard by IP (no DNS yet)

For a Proxmox/Portainer-style flow where you first reach the UI at `https://<server-ip>` and configure the domain from there, set `BOOTSTRAP_ADMIN_ENABLED=true` (the default from `portlyn init`) **and** `BOOTSTRAP_ADMIN_ALLOW_REMOTE=true`. The hub then serves the admin UI on the raw server IP with a matching self-signed certificate, so you can log in, add your domain, and let Portlyn fetch the real certificate.

This exposes the admin login on the server IP to any client that can reach it, so turn it back off (`BOOTSTRAP_ADMIN_ALLOW_REMOTE=false`) once the domain and real certificate are active. Left at its default (`false`), the bootstrap admin UI is only reachable from the local host (loopback/SSH tunnel).

The bootstrap certificate is also served when a client connects without SNI. When testing with a spoofed `Host` header, pass SNI explicitly so the right certificate is selected:

```bash
curl --resolve portlyn.example.com:443:<hub-ip> https://portlyn.example.com/
```

### Seed a DNS provider from the environment

For a fully automated install without an open port, seed the DNS provider via the environment. The provider is created only if none exists yet (the database wins afterwards):

```env
ACME_DNS_PROVIDER=cloudflare
ACME_DNS_CLOUDFLARE_API_TOKEN=...
```

The dashboard knows more providers. These can come from the environment:

- Cloudflare: `ACME_DNS_CLOUDFLARE_API_TOKEN`
- Hetzner: `ACME_DNS_HETZNER_API_TOKEN`, a token of the Hetzner Console
- DigitalOcean: `ACME_DNS_DIGITALOCEAN_API_TOKEN`
- Route53: `ACME_DNS_ROUTE53_ACCESS_KEY_ID` and `ACME_DNS_ROUTE53_SECRET_ACCESS_KEY`, plus optional `ACME_DNS_ROUTE53_SESSION_TOKEN`, `ACME_DNS_ROUTE53_REGION`, `ACME_DNS_ROUTE53_HOSTED_ZONE_ID`, `ACME_DNS_ROUTE53_PROFILE`

`portlyn init` writes these lines for you when you pass `--dns-provider` and `--dns-token`.

## Node agent

The node agent runs on the machine behind NAT or CGNAT. In the dashboard, open **Network**, click **Add node** and copy the command for the machine:

| System | What you get |
| --- | --- |
| Linux, macOS | A script that verifies the agent and sets it up with systemd or launchd |
| Docker | A container with host networking. On Linux, `127.0.0.1` in a service means the machine itself |
| NAS | A Compose file for Synology, Unraid and TrueNAS |
| Windows | A PowerShell line, run as administrator, that sets up a Windows service |

The first node or device turns the tunnel on. It uses the host name of the dashboard and UDP port 51820, which has to be open in the firewall of the hub. The name must not run through the Cloudflare proxy, enter the IP address of the server or another name in that case. Everything can be changed under **Settings**, **Tunnel** without a restart. Nodes follow a new address, port or key by themselves. Devices whose config no longer fits are marked and need a new code.

In Docker the tunnel always listens on port 51820 inside the container. `PORTLYN_TUNNEL_PORT` in the environment of Compose changes the published port. If you publish the port in another way, set `TUNNEL_PUBLIC_PORT` to it.

To move a node to another machine or to repair it, choose **Install again** in its menu. The machine that runs the new command takes over the node with all its services.

To remove the agent from a machine:

```bash
curl -fsSL https://<your-hub-host>/install.sh | sudo sh -s -- --uninstall
```

`scripts/bench-tunnel.sh` measures the throughput of the tunnel over simulated lines.

## Update

```bash
sudo portlyn update              # download latest, verify SHA-256 and cosign, atomic swap, restart
sudo portlyn update --check      # only check whether a newer release exists
sudo portlyn update --version v1.2.3
sudo portlyn update --no-restart # swap the binary but leave the service alone
```

The same command exists for the node agent: `sudo portlyn-nodeagent update`. If the new version does not start, the old one comes back.

The hub looks up the latest release on GitHub every 12 hours and shows admins a notice in the dashboard when a newer one exists. It sends a plain request to the public release API and nothing else: no version, no instance id, no usage data. Nothing is installed without you running the update. Turn the check off under Settings, General, or for the whole instance with `UPDATE_CHECK=false`.

## Deployment topologies

Which ACME challenge and which proxy settings you need depends on how traffic reaches the hub.

### A) Direct on a public IP

The hub has a public IP and inbound `:80`/`:443` are reachable. Point an `A`/`AAAA` record at it.

```env
FRONTEND_BASE_URL=https://portlyn.example.com
```

HTTP-01 works out of the box (Let's Encrypt reaches `:80`). No `TRUSTED_PROXY_CIDRS` needed, since the hub sees real client IPs directly. DNS-01 is optional (useful for wildcards).

### B) Behind the Cloudflare proxy (orange cloud)

Cloudflare terminates TLS and forwards to the hub, so the client IP arrives in a forwarded header and HTTP-01 is intercepted by Cloudflare.

```env
FRONTEND_BASE_URL=https://portlyn.example.com
ACME_DNS_PROVIDER=cloudflare
ACME_DNS_CLOUDFLARE_API_TOKEN=...
TRUSTED_PROXY_CIDRS=173.245.48.0/20,103.21.244.0/22,...   # Cloudflare ranges
NODE_TRUST_FORWARDED_PROTO=true
```

Use **DNS-01** (Cloudflare provider) so issuance does not depend on inbound `:80`. Set `TRUSTED_PROXY_CIDRS` to Cloudflare's published ranges so the hub trusts `X-Forwarded-For`/`-Proto` from Cloudflare only. Set the Cloudflare SSL mode to *Full (strict)*.

### Behind your own reverse proxy

If another proxy (nginx, HAProxy, Traefik) forwards to the hub, list its address in `TRUSTED_PROXY_CIDRS` and make it send `X-Forwarded-For` and `X-Forwarded-Proto`. The hub walks that header from right to left and uses the first address that is not trusted, so a chain like Cloudflare, your proxy, Portlyn needs both your proxy and the Cloudflare ranges listed. Loopback is always trusted, since the dashboard reaches the API over `127.0.0.1`.

```env
TRUSTED_PROXY_CIDRS=10.10.11.14/32
```

Changes to `.env` apply after `docker compose up -d`.

### C) Behind NAT/CGNAT or another load balancer (no inbound)

No inbound port reaches the hub (home lab, CGNAT), so HTTP-01 is impossible. This is the node-agent scenario: the machine dials out over WireGuard.

```env
FRONTEND_BASE_URL=https://portlyn.example.com
ACME_DNS_PROVIDER=cloudflare
ACME_DNS_CLOUDFLARE_API_TOKEN=...
```

**DNS-01 only.** With a DNS provider configured, the hub gets one certificate for the domain and its wildcard, so nothing has to reach it from outside.

### When certificates are requested

- `ACME_ENABLED` is on unless it is set to `false`. With `true` the hub refuses to start when it cannot listen on `PROXY_HTTPS_ADDR`. Without a value it starts anyway and requests nothing. It is also off while `TLS_CERT_FILE` names an own certificate, unless it is set to `true`.
- Names that do not exist on the internet are left out: `localhost`, `.local`, `.lan`, `.internal`, `.home.arpa`, `.test`, `.example`, names without a dot and IP addresses. With an own authority in `ACME_CA_URL` they are requested too.
- Over HTTP-01 the hub asks Let's Encrypt only for names that lead to it. It finds its public address on its network interfaces, by the address of the dashboard and by the endpoint of the tunnel. Behind NAT you can enter it under **Settings**, **HTTPS**.

With `ACME_ENABLED=false` the hub still listens on `PROXY_HTTPS_ADDR` and serves imported certificates, or a self-signed one when nothing matches the requested host.

## Configuration

All runtime settings are environment driven. `portlyn init` writes a complete `.env` with strong random secrets.

Minimum production set:

```env
FRONTEND_BASE_URL=https://portlyn.example.com
ADMIN_EMAIL=admin@example.com
ADMIN_PASSWORD=use a long random value
NODE_REQUIRE_HTTPS=true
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

### Database backends

PostgreSQL (default for Docker Compose):

```env
DATABASE_DRIVER=postgres
DATABASE_URL=postgres://user:password@db-host:5432/portlyn?sslmode=require
```

SQLite (default for the standalone binary):

```env
DATABASE_DRIVER=sqlite
DATABASE_PATH=/data/portlyn.db
DATABASE_URL=
```

### Production checklist

- `ALLOW_INSECURE_DEV_MODE=false`
- `OTP_RESPONSE_INCLUDES_CODE=false`
- `REDIRECT_HTTP_TO_HTTPS=true` once TLS is active
- `REQUIRE_MFA_FOR_ADMINS=true` and enroll every admin
- Distinct random secrets for each secret variable
- `FRONTEND_BASE_URL` and `CORS_ALLOWED_ORIGINS` point at the real public hostname
- `TRUSTED_PROXY_CIDRS` configured if Portlyn sits behind another L7 proxy
- External PostgreSQL connection verified from inside the Portlyn container

See [PRODUCTION-HARDENING.md](PRODUCTION-HARDENING.md) for the full hardening guide.

## API tokens (CI and automation)

Human logins use a session cookie plus CSRF and MFA. For scripts and CI, create an **API token** under **Settings**, tab **API tokens** (admin only). A token is shown once, carries a role (`viewer` = read-only, `admin` = full access), and can be given an expiry. Send it as a bearer token; it is exempt from CSRF and MFA and can be revoked at any time:

```bash
curl -H "Authorization: Bearer plyn_..." https://portlyn.example.com/api/v1/services
```

Tokens are stored only as a SHA-256 hash. Revoking one takes effect immediately.

## Observability

- Structured logs cover API and proxy requests with request id, method, path, host, latency, status, user context, matched service, access mode and method, and outcome.
- The dashboard keeps every request of the last 7 days under **Logs**, in daily files in the folder `requests` of the data directory (`/data/requests` in the container). They take up to 1 GB. **Settings**, **Requests and traffic** changes the number of days, shortens or leaves out visitor addresses, or turns the log off. If the folder cannot be written, the last `ACCESS_LOG_BUFFER` requests (default 2000) are kept in memory instead.
- Set `ACCESS_LOG_PATH` to also write the requests to one file for other tools such as CrowdSec, for example `/data/logs/access.log` inside the default `portlyn_data` volume. The file rotates at `ACCESS_LOG_MAX_SIZE_MB` and keeps `ACCESS_LOG_MAX_FILES` old files. Mount a host folder at `/data/logs` if you want to read it outside the container.
- Metrics at `GET /metrics` (admin authenticated unless `METRICS_PUBLIC=true`).
- Health endpoints: `GET /livez`, `GET /readyz`, `GET /healthz`.
- Bundled Grafana dashboards in [`deploy/grafana/dashboards/`](../deploy/grafana/dashboards/).
