---
title: Phones and laptops
description: Open services without signing in while a device is connected through WireGuard.
sidebar:
  order: 6
---

A device connects with the official WireGuard app. Add it under Network, Devices, then scan the QR code or download the config. The config is shown once.

## Whose device it is

Choose a person under "Belongs to". While the device is connected, services that need an account or a group open as this person without a sign-in page.

A sign-in is still needed if

- "Signed in by device" is off in the access settings of the service,
- the service only accepts single sign-on, a PIN or a code by email,
- it is an [SSH or VNC](/guides/ssh-and-vnc/) service, or a [lockdown](/guides/networks-and-rules/#lockdown) is on,
- the person is an admin and admins need a second factor.

A deactivated person or a blocked or removed device loses access at once. A device that you take from a person needs a new config, because that person still has the old one. With several hubs that share a database, the other hubs refuse the person at once and close the tunnel within a few seconds.

## Let people add their own

Turn on "People can add their own devices" under Settings, Tunnel for nodes, and set how many. People find them under Account and security. Their devices reach the services and no network until an admin allows more.

## Names

The hub serves all services on its own address in the tunnel, by default `10.42.0.1`. Turn on "Open services through the tunnel by name" so that devices find them there. The hub then answers the names of the services and passes all other questions to its own resolver or to the DNS server you enter, for example a Pi-hole behind a node.

Every device needs a new config after this switch changes.

If another proxy in front of the hub handles HTTPS and the hub has no HTTPS port, only services with "Only from devices" get the address in the tunnel. Those then answer over HTTP.

## Services only for devices

"Only from devices" in the access settings refuses everybody outside the tunnel. A shared link or an access rule does not change that.

## Networks and ports

A device reaches the networks of the nodes you choose. You can narrow that down to some networks and to ports such as `443, 8000-8100`. The hub enforces both.
