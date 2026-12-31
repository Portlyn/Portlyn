---
title: Game servers and other ports
description: Forward raw TCP and UDP ports to a machine behind NAT.
sidebar:
  order: 4
---

Services in Portlyn speak HTTP. Everything else, like game servers, SSH or a database, goes through **Ports**. The hub listens on a public port and passes the traffic to a target, either through a node or directly.

## Set up a port

1. Open **Services**, switch to **Ports** and click **New port**.
2. Pick a template or enter the protocol and the public port. A range such as `2456-2457` covers up to 100 ports.
3. Choose the node that can reach the server. Without a node the hub connects itself.
4. Enter the target host as the node sees it. The target port defaults to the public one.
5. Open the port in the firewall of the hub.

Players connect to any hostname that points at the hub, for example `play.example.com:25565`. If the DNS record is on Cloudflare, set it to **DNS only**. Cloudflare's proxy does not pass these ports.

Nodes pick up changes within a minute. Until then the status is **Waiting for node**. Update the node agent if the status asks for it.

## Docker

The hub container only receives ports that Compose publishes. Add them in a `docker-compose.override.yml`:

```yaml
services:
  portlyn:
    ports:
      - "25565:25565"
      - "2456-2457:2456-2457/udp"
```

## Who can connect

There is no login on a raw port. You can limit access by IP address, CIDR, [country and network operator](/guides/countries/), and CrowdSec decisions apply as well. Do not put databases or admin tools on a public port without an IP allowlist.

The hub refuses its own HTTP and API ports as a target.

## Client addresses

The server sees the node or the hub as the source of every connection, so bans by IP inside the game do not work. Block addresses in Portlyn instead.

Some TCP servers accept the real address through the PROXY protocol, for example Paper and Velocity for Minecraft. Turn on **Send PROXY protocol v2** and enable it on the server too. With only one side enabled, connections fail.
