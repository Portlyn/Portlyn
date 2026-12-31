---
title: SSH and VNC in the browser
description: Open a shell or a desktop on its own address, without a client and without an open port.
sidebar:
  order: 5
---

Create a service, choose **SSH** or **VNC** and enter host and port. If the machine is behind a node, choose the node and enter the address as the node sees it. Older node agents work without an update.

With several [targets](/guides/targets/), the first one that answers is used. Each SSH target has a key of its own.

Open the address of the service, sign in to Portlyn, then sign in to the machine.

## Who gets in

These services always need an account. They cannot be public, use a PIN or an email code, be shared by link or be opened with a [key](/guides/apps-and-keys/), and rules that skip the sign-in are refused. A [device certificate](/guides/device-certificates/) can be needed next to the sign-in, but does not replace it. The same goes for a [device in the tunnel](/guides/devices/). Groups, single sign-on, networks, countries, hours and the other rules work as usual. The service needs a host name without a path.

## Signing in to the machine

SSH takes a password, a private key (OpenSSH or PEM, with or without a passphrase) or the questions of the server, for example a code from an app. Portlyn uses them for one sign-in and does not store or log them. The page keeps them in memory to reconnect after a lost connection. The VNC password does not leave the browser, the page signs in by itself.

VNC itself is often not encrypted. The way from the browser to the hub is, and so is the way to a node.

## The key of an SSH machine

The first admin who connects compares the fingerprint and confirms it. Until then nobody else can connect. On the machine this command shows it:

```bash
for key in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf "$key"; done
```

Host certificates are not used, only the key itself counts.

If the machine later shows another key, all connections are refused, before a password is sent. After a reinstall, open the service in the dashboard and choose **Forget** next to the key, then connect again as an admin.

## Sessions

The page of the service lists the open sessions, and an admin can end them. A session also ends

- within a few seconds when the account, its group, the session, a needed certificate or device, or a rule no longer allows it
- when a [lockdown](/guides/networks-and-rules/#lockdown) starts, unless the service stays open. People with an account can connect again.
- after 30 minutes without input
- when the hub restarts

With several hubs that do not share Redis, a change to the service itself can take half a minute on the other hubs.

A user can have 10 sessions at a time, a hub 200. The audit log has the start and end of each session with user, target and account on the machine, and sign-ins that failed. It never has what was typed or shown.

## Behind another proxy

The page uses a WebSocket on `/_portlyn/terminal/connect`. The proxy in front has to pass WebSockets and the original `Host` header.

VNC services are not checked for uptime. Common VNC servers lock out an address after a few connections without a sign-in.
