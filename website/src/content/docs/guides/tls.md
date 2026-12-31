---
title: First boot and TLS
description: How Portlyn is reachable before it has a real certificate, and how to reach it by IP.
sidebar:
  order: 2
---

The hub answers on HTTPS the moment it starts, before any real certificate exists. It generates a short-lived self-signed cert on demand for whatever hostname (or IP) a client asks for.

So the onboarding path is:

1. Install and start.
2. Open `https://your-domain`, accept the certificate warning, log in with the admin account from `init`.
3. The hub requests the certificate by itself. The setup shows how far it is. If port 80 can't be reached from the internet, connect a [DNS provider](/guides/dns-providers/).
4. Once it's issued the hub serves it and the warning goes away.

## Which certificates the hub requests

Every new service gets a certificate for its name, and a domain with a DNS provider gets one for `example.com` and `*.example.com`. Names that don't exist on the internet, such as `nas.lan` or `localhost`, are left out.

Without a DNS provider, Let's Encrypt has to reach the name on port 80. The hub looks first: does the name lead here, does a request arrive? Only then does it ask Let's Encrypt, so a missing record doesn't use up its limits. **Domains** shows where each domain points and the records that are missing.

If something is wrong, the certificate says which step failed and offers the fix. The hub looks again every few minutes and goes on when the cause is gone.

## Your own certificate

Click **Import** under **Domains**, tab **Certificates**, and choose the certificate and its key. The names and the expiry are read from the file. The hub never renews an imported certificate, so replace the file before it expires.

## Reaching it by IP, before you have DNS

Sometimes you want the Proxmox/Portainer flow: hit `https://<server-ip>`, log in, sort out the domain from there. Easiest way is to set the IP as the domain during `init`:

```bash
sudo portlyn init --non-interactive --domain 192.168.1.50 --admin-email you@example.com
```

Now the IP is the admin host, the self-signed cert matches it, and it's reachable from your LAN. Later, add the real domain (the [setup wizard](/guides/dns-providers/#from-the-dashboard) does it in the UI), point `FRONTEND_BASE_URL` at it, and restart.

If you'd rather keep `FRONTEND_BASE_URL` on the domain but still reach the box by IP while DNS isn't ready yet, set `BOOTSTRAP_ADMIN_ENABLED=true` (the default from `init`) together with `BOOTSTRAP_ADMIN_ALLOW_REMOTE=true`. That drops the "local requests only" guard on the bootstrap dashboard.

Turn `BOOTSTRAP_ADMIN_ALLOW_REMOTE` back off once the real domain and certificate work. Left at its default it only serves the bootstrap dashboard to the local host, so you'd reach it through an SSH tunnel. `doctor` warns while it's on.

## The empty-SNI case

The bootstrap cert is also served when a client connects without SNI. Testing with a spoofed `Host` header trips this, so pass SNI explicitly and the right cert gets picked:

```bash
curl --resolve portlyn.example.com:443:<hub-ip> https://portlyn.example.com/
```
