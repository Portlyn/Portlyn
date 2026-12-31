---
title: Game servers and other ports
description: Forward raw TCP and UDP ports to a machine behind NAT.
sidebar:
  order: 4
---

Services in Portlyn speak HTTP. Everything else, like game servers, SSH or a database, goes through **Ports**. The hub listens on a public port and passes the traffic to a target, either through a node or directly.

## Set up a port

1. Open **Services**, switch to **Ports** and click **New port**.
2. Pick a game or enter the protocol and the public port. A range such as `2456-2457` covers up to 100 ports. A game that needs more ports gets all of them.
3. Choose the node that can reach the server. Without a node the hub connects itself.
4. Enter the target host as the node sees it. The target port defaults to the public one.
5. Open the port in the firewall of the hub.

The list shows the address players type, for example `play.example.com:25565`. The port is left out when the game finds the server without it. Portlyn takes `play.` in front of one of your domains when that name leads to the hub, and the name of the hub otherwise. If the DNS record is on Cloudflare, set it to **DNS only**. Cloudflare's proxy does not pass these ports.

Nodes pick up changes within seconds. Until then the status is **Waiting for node**. Update the node agent if the status asks for it.

## Let friends in by a link

1. Open the menu of the port and click **Invite friends**.
2. Choose until when the link is open: tonight (6 in the morning), one week or always.
3. Send the link.

A friend opens it on the machine they play on and enters a name. Their address is allowed on the port, and the page shows the address of the server and whether it answers. No account is needed. From then on the port refuses everybody who did not join, apart from the networks in its IP allowlist.

- An IPv6 address counts as its /64 network. When the hub has IPv4 and IPv6, the page allows both addresses of the friend.
- Opening the link again after the address changed is enough, the old address is dropped.
- Under **Join links** you see who joined and can remove them. Ending a link removes everybody who used it.
- The port stays closed after the link ended. To open it for everybody, edit the port and turn off **Only friends who joined**.
- Country, operator and block rules of the port still apply to friends.

A link lets in up to 100 people. Everybody behind the same router shares one IPv4 address and gets in together.

## Put it on the start page

Turn on **Show on the start page** at the port, for everyone with an account or for some people and groups. They find the server under **Game servers**, with the address to copy and how many people play.

If only friends who joined get in, they click **Join** there. That allows the address they are at, like a join link does. They are listed under **Join links** with their name, where you can remove them or set an end. Access also ends when the port leaves their start page.

## Several Minecraft servers on one port

For Minecraft Java, enter a **Host name** such as `survival.example.com` at the port. Ports with different host names can share 25565, and every name needs a DNS record that leads to the hub. Players type only the name. Unknown names get a message in the game.

## Players online

For Minecraft Java and Bedrock and for games that answer the Steam server query, the list and the join page show how many people play.

## Docker

The hub container only receives ports that Compose publishes. When one is missing, the port shows **Not published in Docker** and, when you open it, the lines to add. In a `docker-compose.override.yml` they look like this:

```yaml
services:
  portlyn:
    ports:
      - "25565:25565"
      - "2456-2457:2456-2457/udp"
```

Portlyn asks the Docker host for this. If a firewall drops the question, there is no hint.

## Who can connect

There is no login on a raw port. You can limit access by IP address, CIDR, [country and network operator](/guides/countries/), and CrowdSec decisions apply as well. Do not put databases or admin tools on a public port without an IP allowlist.

The hub refuses its own HTTP and API ports as a target.

## Client addresses

The server sees the node or the hub as the source of every connection, so bans by IP inside the game do not work. Block addresses in Portlyn instead.

Some TCP servers accept the real address through the PROXY protocol, for example Paper and Velocity for Minecraft. Choose the version under **PROXY protocol** and enable it on the server too. Paper and Velocity take version 2, some older servers only version 1. With only one side enabled, connections fail.
