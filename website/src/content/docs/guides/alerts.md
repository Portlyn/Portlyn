---
title: Alerts and uptime
description: Hear about it when a service, a node, a certificate or a backup fails.
---

## Email

Enter the addresses under **Settings**, **Alerts**, **Send outages to**. This needs an email server in the settings.

## Webhooks

**New webhook** on the same page sends to Slack, Discord, ntfy or any other address as JSON. Choose what it is about:

- **Outages**
- **Outages, sign-ins and changes**
- **Everything**
- **Choose**: single events, for example a shared link or a lockdown

A delivery that fails is tried again. The list shows the last result, and the menu sends a test. JSON is signed: `X-Portlyn-Signature` is `sha256=` and the HMAC-SHA256 of the body with the secret of the webhook.

A receiver in your own network needs `AUDIT_WEBHOOK_ALLOW_PRIVATE_TARGETS=true`.

## What counts as an outage

| | When |
| --- | --- |
| Service | Two checks in a row fail. Checks run every 30 seconds |
| Node | No sign of life for two minutes, see `NODE_OFFLINE_AFTER` |
| Certificate | It failed or ends within 7 days |
| Backup | The nightly copy could not be written |
| Traffic | 80 and 100 percent of the [monthly limit](/guides/requests-and-traffic/#monthly-limit) |

A new version of Portlyn is reported as well. When a node is offline, its services are not reported on top. Paused services, services under maintenance and machines that sleep raise no alert.

## Uptime

The page of a service shows its uptime over the last 30 days. **Needs attention** on the overview lists everything that is wrong at the moment.
