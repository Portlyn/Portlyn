---
title: Setup as a file
description: Export the setup, keep it in Git and apply it to a hub.
---

The whole setup fits into a YAML file: settings, nodes, networks, users, groups, sign-in providers, client authorities, DNS providers, domains, service groups, services, ports and webhooks.

What only works with a secret of its own stays out: phones and laptops, device certificates, API tokens, keys of services, invitations, join links and shared links. So do certificates, the hub gets new ones, and services that belong to [Docker labels](/guides/docker/).

```yaml
# yaml-language-server: $schema=https://docs.portlyn.dev/setup.schema.json
dns_providers:
  - name: cloudflare
    type: cloudflare
    config:
      api_token: { env: CLOUDFLARE_TOKEN }
domains:
  - name: example.com
nodes:
  - name: nas
services:
  - name: Films
    domain: example.com
    subdomain: films
    target_url: http://localhost:8096
    node: nas
```

The fields are those of the [API](/guides/api/), with names instead of numbers. A field that is missing has its default, so a service without `access_policy` asks for an account. Settings that are missing stay as they are. The first line gives editors completion and checks.

## Targets, networks and pages

```yaml
networks:
  - name: Home
    addresses: [203.0.113.0/24]
  - name: Parents
    kind: node            # the address of a node, or devices for all devices
    node: parents
services:
  - name: Photos
    domain: example.com
    subdomain: photos
    targets:              # instead of target_url and node
      - { url: "http://10.0.0.5:2342", node: nas, mac: "00:11:22:33:44:55" }
      - { url: "http://10.0.0.6:2342" }
    spread_targets: true  # otherwise the next one is used when the first is down
    health_path: /health
    ip_allowlist: ["network:Home", "network:Parents"]
    delivery:
      upload_mb: 500
      request_headers:
        - { name: X-Api-Key, value: { env: PHOTOS_KEY } }
      maintenance: { on: true, text: Back soon, networks: ["network:Home"] }
  - name: Old address
    domain: example.com
    subdomain: old
    target_url: https://photos.example.com
    delivery:
      redirect: { on: true, keep_path: true }
```

## Containers

A service that was made from a container has `container: { name: jellyfin, port: 8096 }`. Its address follows the container, everything else comes from the file. That stays so when the file has no `container`. To use the address of the file again, write `container: {}`.

`docker_labels: true` allows [labels](/guides/docker/) on a node, and under `settings` on the hub itself.

## People and sign-in providers

People are named by their email, everything else by its name:

```yaml
sign_in_providers:
  - name: Home
    kind: authentik
    issuer_url: https://id.example.com/application/o/portlyn/
    client_id: portlyn
    client_secret: { env: HOME_CLIENT_SECRET }
    groups_claim: groups
    group_mappings:
      - { group: family, values: [relatives] }
services:
  - name: Photos
    domain: example.com
    subdomain: photos
    target_url: http://localhost:2283
    access_policy:
      access_mode: restricted
      allowed_users: [lena@example.com]
    access_method: oidc_only
    access_method_config: { providers: [Home] }
```

Whoever has no account yet is left out and named, until the file is applied again after they joined. An account that waits for approval is approved when `users` lists it. Accounts that a provider created are not exported, and `--prune` keeps them. The same goes for members that a provider puts into a group.

A provider does not have to answer when the file is applied. If it does not, this is noted.

The first admin always comes from the link of the [first start](/start/install/#first-start). Until there is one, the users of a file are left out.

## Export

**System**, **Setup as a file**, **Download** writes everything that differs from the defaults. A single service has **Download as file** in its menu. On the command line it is `portlyn export`.

## Secrets

Secrets are never exported. The file has a reference in their place, to a variable or to a file next to it:

```yaml
api_token: { env: CLOUDFLARE_TOKEN }
api_token: { file: secrets/cloudflare }
```

The addresses of webhooks and headers that hold a key count as secrets. A secret that is missing is named and nothing is changed, unless the hub already has it. The password of a user only counts when the user is created. Client authorities only have their certificate in the file, not their key. The one that Portlyn made stays on its hub.

## Apply

```bash
portlyn apply --dry-run setup.yaml   # say what would change
portlyn apply setup.yaml             # a folder works as well
portlyn apply --prune setup.yaml     # also delete what is not in the file
```

Either everything is applied or nothing. `--prune` only looks at the sections that are in the file.

On the machine of the hub nothing else is needed, whether it runs or not. For another hub, add `--url https://portlyn.example.com` and `--token`, or set `PORTLYN_URL` and `PORTLYN_TOKEN`. The token needs the role admin. References are looked up where the command runs.

Without the binary, for example in a pipeline:

```bash
curl --fail-with-body -H "Authorization: Bearer $PORTLYN_TOKEN" -H "Content-Type: application/yaml" \
  --data-binary @setup.yaml "https://portlyn.example.com/api/v1/setup-file/apply?dry_run=true"
```

The hub does not look up references that arrive this way.

Services are recognised by their address, ports by their number and hostname and client authorities by their certificate, so they can be renamed. Everything else is recognised by its name. A node can be in the file before it exists. The agent that enrols with this name takes its place.

## Follow a file

Set `PORTLYN_SETUP_FILE` to a file or folder. The hub applies it when it starts and when it changes. What comes from it is marked in the dashboard and can only be changed in the file. **Block this address** is refused while a domain or port comes from the file, add the address to `ip_blocklist` there. What leaves the file stays and can be edited again. Services and groups from the file cannot be part of an invitation, and a request for such a service is allowed by adding the person to `allowed_users`.

Whoever can change the file is an admin of the hub. It can add admins, and it reads variables and files of the machine that the hub can read.

If the file turns passwords off and nobody gets in, take `local_login_disabled` out of it before you use `portlyn rescue`.

If the file has a mistake, the hub keeps its setup and shows the reason under **Needs attention**. Several hubs with one database need the same file.

## From other programs

```bash
portlyn import pangolin blueprint.yaml --output setup.yaml
portlyn import npm data/database.sqlite --output setup.yaml
```

This writes a setup file and lists what could not be taken over. Several targets, headers, health checks and maintenance pages come along from Pangolin, redirections and access lists from Nginx Proxy Manager. An access list becomes a network. Where a login cannot be taken over, the service asks for an account instead. A Pangolin resource with SSO but without roles is only open to administrators.
