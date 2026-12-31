---
title: Coming from Pangolin
description: How Pangolin's concepts map onto Portlyn, and the steps to move a setup across.
sidebar:
  order: 6
---

Pangolin and Portlyn solve the same problem in a similar way: a hub on a VPS, an agent on a box behind NAT, a login in front of your services. If you're already running Pangolin, the mental model carries over almost directly. Services, sites and rules can be imported from a blueprint.

## How the concepts line up

| Pangolin | Portlyn |
| --- | --- |
| Organization | The whole instance. Portlyn isn't multi-tenant; every admin sees everything. |
| Site (Newt connector) | [Node](/guides/expose-a-service/#steps) running `portlyn-nodeagent` |
| Resource | Service (a host, a target URL, an access policy) |
| Resource domain / subdomain | Service **Subdomain** and **Domain** |
| Resource target | [Target](/guides/targets/) of the service: **Host** and **Port**, with **Runs on** set to the node |
| Maintenance page, custom headers, redirects | [Per service](/guides/service-settings/), without a licence |
| Docker labels (`pangolin.*`) | [`portlyn.*` labels](/guides/docker/) |
| Password / PIN on a resource | **Who gets in**: people who know a PIN |
| Client certificates on a resource | [Device certificates](/guides/device-certificates/), made in the dashboard |
| Email whitelist | **Who gets in**: people with a code by email, limited to addresses or a domain |
| Shareable link | [**Share**](/guides/share-a-service/) on the page of the service |
| Resource sessions | **Who is in** on the page of the service |
| Access token, header auth | [Keys for apps](/guides/apps-and-keys/) on the service |
| SSO / IdP | [Single sign-on](/guides/single-sign-on/) plus Portlyn users |
| Gerbil + Traefik internals | Built in. Nothing to move. |

## What doesn't transfer

Two things stay behind:

- **The tunnels.** Pangolin's Newt agents have their own keys. You re-enroll each machine as a Portlyn node, which takes one command. The old Newt tunnel keeps running until you're done, so nothing breaks mid-move.
- **Secrets.** Resource passwords are hashed and SSO client secrets are encrypted on Pangolin's side. You set PINs again and re-add the OIDC client. There's no way around that, and no importer could do it either.

## Import a blueprint

```bash
portlyn import pangolin blueprint.yaml --output setup.yaml
portlyn apply --dry-run setup.yaml
```

The import lists what it left out. More in [Setup as a file](/guides/setup-as-a-file/).

## Moving a setup across

You can do this one resource at a time, with both systems live, and only cut DNS over when you're happy.

1. Stand up the Portlyn hub. Follow [Install](/start/install/), or the full [expose-a-service walkthrough](/guides/expose-a-service/) if you want the whole path in one page.
2. For each Pangolin **site**, enroll the same machine as a Portlyn **node**: open **Network**, click **Add node** and run the one-liner on the box. New keys, outbound only, same as Newt.
3. For each Pangolin **resource**, create a Portlyn **service** with the same domain, the same internal **Host** and **Port**, and **Runs on** set to the node from step 2.
4. Set the access policy to match what the resource used: a PIN, a code by email, a group, or single sign-on.
5. When a service checks out, repoint that subdomain's DNS from the Pangolin VPS to the Portlyn hub. Per-subdomain records let you migrate gradually instead of all at once.
6. Use the access tester to confirm the rules do what you expect, then retire the Pangolin resource.

Once every resource is across and DNS is cut over, the Pangolin VPS and its Newt agents can go.
