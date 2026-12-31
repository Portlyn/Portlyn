---
title: Networks, rules and lockdown
description: Name your networks, decide by where a visitor comes from, and close everything at once.
sidebar:
  order: 5
---

## Named networks

**Access**, **Networks** gives addresses a name, such as Home or Office. A name can be chosen wherever a service, a port, a service group, a rule or a maintenance page takes addresses. There are three kinds:

- **Addresses**: a list of IP addresses and ranges.
- **Public address of a node**: follows the node when its provider hands out a new address. The hub takes the address from the tunnel and from the heartbeat, for IPv6 it takes the whole `/64`. It forgets an address 15 minutes after the node was last seen with it.
- **All devices of the tunnel**: every enabled WireGuard device.

Some providers put many customers behind one IPv4 address. If a node on Linux notices that, the list shows **shared with strangers**, because the network then contains them too.

If a proxy stands in front of the dashboard and is not in `TRUSTED_PROXY_CIDRS`, only the address from the tunnel counts.

A network that is in use cannot be deleted. The API takes `network:Home` in every list of addresses, and so does `BREAK_GLASS_ALLOW_CIDRS`.

## Rules

Rules belong to a service or a service group. Each one lets visitors in, asks them to sign in, or refuses them, depending on:

- where they come from: addresses, named networks, countries and network operators, with exceptions
- the path
- whether the request reads or changes something, where a WebSocket counts as a change

The first rule that matches decides. Without a match the access of the service applies. The limits of the service for networks and countries are checked before the rules, the hours after them. All of this also holds for visitors with a key, a device certificate or a shared link.

Countries and operators need the [country database](/guides/countries/). While its files are missing, a rule that lets visitors in by country is skipped, and one that refuses or asks to sign in refuses the request. `GEOIP_FAIL_OPEN=true` turns the second part around.

## Rules for several services

A service group holds who gets in and the rules. Services that take their access from the group follow every change to it. Their own rules come first, so a service can make exceptions.

## Lockdown

**Lockdown** on the overview lets in only people with an account:

- Public services ask to sign in.
- Shared links, [keys](/guides/apps-and-keys/), PINs, codes by email and rules that let visitors in without an account stop working. New links cannot be made, but links, keys and visits can still be ended.
- A [device certificate](/guides/device-certificates/) no longer replaces the sign-in, and neither does a [device in the tunnel](/guides/devices/). Where it is needed, it is needed next to the sign-in.
- Open [SSH and VNC](/guides/ssh-and-vnc/) sessions end. People with an account can connect again.
- Raw ports close and open connections end. A join link of a [game server](/guides/game-servers/) only works when one of its ports stays open.

Services and ports with **Stays open during a lockdown** are left alone. Every hub follows within a few seconds. The dashboard shows a banner until the lockdown ends, and the audit log has both changes.

On the server:

```
portlyn lockdown on
portlyn lockdown off
portlyn lockdown status
```

## Try it

**Access**, **Tester** shows what happens to a visitor with a certain address, path and kind of request, also with a key, a shared link or a device certificate, and which rule decides.
