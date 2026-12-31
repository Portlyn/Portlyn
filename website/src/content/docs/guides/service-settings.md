---
title: Maintenance, redirects and headers
description: What visitors get while a service is off, how to send them elsewhere, and the settings under More.
sidebar:
  order: 5
---

## Paused and under maintenance

A paused service answers with a page that says so. Programs get status 503 with `Retry-After`.

**Maintenance** in the menu of a service shows your own message and the expected end. It ends when you turn it off, not at the expected end. Addresses and [named networks](/guides/networks-and-rules/#named-networks) listed there still get in, and the normal access rules apply to them. Blocked visitors are refused before they see either page. The page can also appear by itself while the target does not answer. There are no alerts for a service under maintenance.

The pages use the name, the logo and the colors of the sign-in page.

## Redirects

Choose **Redirect** when you create a service. Visitors are sent to the new address with status 307, or 308 for a permanent redirect. Browsers remember a permanent one for an hour.

A domain can send `www.example.com` to `example.com` or the other way round. `www.example.com` needs a DNS record that points to the hub. A certificate for it is requested when certificates are set up and none covers it yet.

## Apps under a path

A service at `example.com/media` hands `/media/films` to the app as `/films` and sends `X-Forwarded-Prefix: /media`. Turn on **Keep /media in the address** for apps that are set up for this path.

With a path on the target, such as `http://192.168.1.20:8096/jellyfin`, the hub adds it in front. Redirects and cookie paths of the app are translated back, links inside of pages are not.

## Headers

Headers can be set or taken out, for the app and for the browser. Values can contain:

| Placeholder | Value |
| --- | --- |
| `{host}` | The host name the visitor opened |
| `{client_ip}` | The address of the visitor |
| `{user_email}` | The email address of the signed-in user |

If a value is not known, the header is left out, and one of the same name sent by the visitor does not get through either. Values of headers such as `Authorization` or `X-Api-Key` are not shown again and do not appear in the audit log. The database holds them unencrypted.

`X-Portlyn-*`, `Content-Length` and headers of the connection itself cannot be changed.

**Security headers** adds `Strict-Transport-Security` (over HTTPS), `X-Content-Type-Options`, `X-Frame-Options: SAMEORIGIN` and `Referrer-Policy`, unless the app sends its own.

## Limits and protocols

| Setting | Default |
| --- | --- |
| Wait for an answer | 300 seconds until the answer starts, then status 504 |
| Largest upload | No limit, above it status 413 |
| Compress text | Off. Uses zstd or gzip, not for event streams and answers that are compressed already |
| HTTP/2 | Off. For gRPC, also without TLS. WebSockets still use HTTP/1.1 |
| Host name in the TLS handshake | The host of the target |
