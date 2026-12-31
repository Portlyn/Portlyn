---
title: DNS providers
description: Connect the provider of your domain for wildcard certificates and records.
sidebar:
  order: 3
---

A DNS provider lets Portlyn prove that a domain is yours without any inbound port, which is the whole point for anything behind NAT. Portlyn then gets one certificate for the domain and its wildcard, and can create the records that lead to your server.

## In the dashboard

Open **Domains**, tab **DNS providers**, and click **New DNS provider**. The hub signs in when you save, lists the domains the key may manage and says so if a permission is missing. Add domains from that list with a click.

| Provider | What it needs |
| --- | --- |
| Cloudflare | API token from the template "Edit zone DNS" |
| Hetzner | API token of the project in the Hetzner Console, with read and write access |
| netcup | Customer number, API key and API password |
| IONOS | API key, prefix and secret joined by a dot |
| OVHcloud | Application key, application secret and consumer key for `/domain/zone/*` |
| Porkbun | API key and secret API key. Turn on API access for the domain |
| INWX | User name and password, and the two-factor secret if the account has one |
| deSEC | Token |
| Gandi | Personal access token that may manage the technical configuration of domains |
| Duck DNS | Token. Only for certificates, the address is set at Duck DNS |
| AWS Route 53 | Access key, or the AWS credentials of the server |
| DigitalOcean | API token |

New records take up to 15 minutes to appear at netcup, so its certificates take that long.

Tokens for the old Hetzner DNS Console stopped working when Hetzner turned that API off. Create a new one in the [Hetzner Console](https://console.hetzner.com/projects).

With several providers the hub picks the one that lists the domain. You can choose another one in the settings of the domain.

## Records

**Domains** shows whether each domain points to your server. For what is missing it lists the exact records, and with a connected provider a button creates them. A name that already leads somewhere else is only changed after you confirm it.

The hub finds its public address on its network interfaces, by the address of the dashboard and by the endpoint of the tunnel. Behind NAT, enter it under **Settings**, **HTTPS**.

## From the environment

For a hands-off install, set the provider in the environment. It's only created if none exists yet. After that the database wins:

```env
ACME_DNS_PROVIDER=cloudflare
ACME_DNS_CLOUDFLARE_API_TOKEN=...
```

- Cloudflare: `ACME_DNS_CLOUDFLARE_API_TOKEN`
- Hetzner: `ACME_DNS_HETZNER_API_TOKEN`
- DigitalOcean: `ACME_DNS_DIGITALOCEAN_API_TOKEN`
- Route 53: `ACME_DNS_ROUTE53_ACCESS_KEY_ID` and `ACME_DNS_ROUTE53_SECRET_ACCESS_KEY`, plus optional `ACME_DNS_ROUTE53_SESSION_TOKEN`, `ACME_DNS_ROUTE53_REGION`, `ACME_DNS_ROUTE53_HOSTED_ZONE_ID`, `ACME_DNS_ROUTE53_PROFILE`

`init` writes these for you when you pass `--dns-provider` and `--dns-token`.

## In the first setup

The setup after the first sign-in asks for your domain. If the name already points to the server, that's all it needs. Otherwise it shows the record to create or takes the key of your DNS provider. `FRONTEND_BASE_URL` is a start-up value, so moving the dashboard to a new domain needs a restart.
