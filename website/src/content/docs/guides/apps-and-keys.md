---
title: Mobile apps and scripts
description: Let apps, scripts and other programs reach a service that asks for a sign-in.
sidebar:
  order: 3
---

A mobile app or a script cannot use a sign-in page. There are two ways to let it in, and a service can use both.

## Keys

Open the service and choose **New key** under **Keys for apps**. The key is shown once, the hub only stores a hash of it. It opens this one service and nothing else, in particular not the API of the hub.

A program can send the key in four ways:

| Way | Example |
| --- | --- |
| Own header | `X-Portlyn-Key: plyk_...` |
| Bearer token | `Authorization: Bearer plyk_...` |
| Password | Basic auth with any user name and the key as password |
| Address | `https://app.example.com/feed?portlyn_key=plyk_...`, only for keys that allow it |

```bash
curl -H "X-Portlyn-Key: plyk_..." https://app.example.com/
```

Use the own header when the app needs `Authorization` for its own login. The key is removed before the request reaches the app, any other `Authorization` header is passed on unchanged.

A key can be limited to reading and to paths. A WebSocket can carry anything, so a key for reading does not open one.

In a browser, a key in the address is moved into a cookie and the address is loaded again without it. Programs get the answer right away.

Limits for networks and countries, CrowdSec, hours, pausing and rules that refuse apply to keys as well. During a [lockdown](/guides/networks-and-rules/) keys do not work, the hub answers them with `503`. A key replaces the sign-in, but not a [device certificate](/guides/device-certificates/) that the service needs. After `AUTH_RATE_LIMIT_ATTEMPTS` wrong attempts with the same key from one address, the hub refuses that key there for `AUTH_RATE_LIMIT_WINDOW`. After ten times as many, it refuses every key from that address.

The request log shows the name of the key. Revoking a key works from the next request on.

## Paths without a sign-in

Some apps cannot send a key. **Let the mobile app in** adds rules to the service: the paths the app calls open without a sign-in, and known admin paths and changes for admins below them still ask for one. The app then protects these paths with its own login, so keep its passwords strong and the app up to date.

The button is there for Audiobookshelf, Home Assistant, Immich, Jellyfin, Navidrome, Nextcloud, Paperless, Plex, Seerr and Vaultwarden, both for new services and on the page of a service whose name or address contains the name of the app. The rules can be changed under **Rules** afterwards.

In Home Assistant, the settings and add-ons still ask for a sign-in when they are loaded directly. Files in the `www` folder of Home Assistant are public at `/local` once the app is let in, Home Assistant has no login for them.
