---
title: Requests and traffic
description: Find a request, see how much traffic a service gets and block an address.
sidebar:
  order: 7
---

## Requests

**Logs**, **Requests** lists every request to your services, newest first. New ones appear at the top while **Live** is on. A request shows what let the visitor in: an account, a device, a key, a shared link, a certificate, a PIN, a code or a rule. Search for a host, a path, a user, a device, a key, an address or a status like `404` or `5xx`. **Filters** narrows the list down by service, method, user, device, address, country and time. **User** also finds what the devices of a person opened without a sign-in. **Export** saves what the filters show as CSV, up to 200,000 rows.

Each day is a file in the folder `requests` of the data directory, `/data/requests` in the container. Finished days are compressed. The oldest days go when they are older than the days you chose, or when all files together reach 1 GB. The part of an address after `?` and the secret of a shared link are not stored.

**Settings**, **Requests and traffic** has these options:

| Option | Default |
| --- | --- |
| Keep a log of requests | On |
| Keep for (days) | 7 |
| Addresses of visitors | Complete |

Shortened addresses keep the first three numbers of an IPv4 address and the first 48 bits of an IPv6 address. The choice applies to new requests, older ones stay as they are until their day is removed. Requests of a device that is connected through WireGuard keep the name of the device. The choice does not change the audit log, which names the addresses of refused visitors, or the hub's own output (`docker logs`).

## Traffic

**Logs**, **Traffic** shows requests, visitors, refused and failed requests and volume for 24 hours, 7 days or 30 days, with the busiest services, ports and countries. The overview and the page of each service show the same numbers. They keep counting while the request log is off.

Visitors are an estimate. The hub counts them with a hash that changes every day and stores no address for it.

**Block this address** puts an address on the blocked networks of all domains and ports. Your own address and the address of a proxy in front of the hub cannot be blocked there, and neither can addresses inside the tunnel. Delete the device or the node instead.

## Monthly limit

Set a limit in GB in **Settings**, **Requests and traffic** if your server has one. The hub adds up what visitors send and receive through services and ports since the first of the month (UTC) and sends an alert at 80 and at 100 percent. Nothing is cut off. Alerts need a receiver in **Settings**, **Alerts**.

Other traffic of the server, such as updates or the connection between the hub and its nodes, is not included. Leave some room.

## Several hubs

The numbers and the limit cover all hubs that share a database. The list of requests and the refused addresses only show what went through the hub that answers.
