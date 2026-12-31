---
title: Share a service
description: Links for people without an account, and who is in a service right now.
sidebar:
  order: 2
---

Open a service and click **Share**. Choose a name, when the link ends and how many people it is for. You get the address, a QR code and, on phones, the share menu.

- **Tonight** ends at 04:00 in the time zone of your browser.
- **On a date** includes the whole last day.
- Each browser that opens the link counts as one person. Opening it again in the same browser does not count.
- Access ends when the link ends. Limits for networks and countries, rules and hours of the service still apply.
- Messengers that load a preview do not use the link up.

The address is shown only once, Portlyn keeps just a hash of it.

## Links

**Shared links** on the page of the service lists every link that has not ended, how often it was opened and when it was last used. **End now** ends the link and the access of everybody who came in with it. New requests are refused at once on every hub, running downloads and WebSockets are cut after a few seconds.

## Who is in

**Who is in** lists everybody with access to the service right now: account, device, certificate, key, PIN, email code or link, address, browser, country if a [country database](/guides/countries/) is on, first and last seen. Last seen is up to a minute old. Services that are open to anyone have no list.

Ending a visit with an account signs that browser out of Portlyn and all services. Visitors with a PIN or a code can enter it again, so change the PIN to keep them out. For somebody who came with a device, a certificate or a key, **End** blocks the device or revokes the certificate or the key.

## API

`GET` and `POST /api/v1/services/{id}/links`, `DELETE /api/v1/services/{id}/links/{linkId}`, `GET /api/v1/services/{id}/visits` and `DELETE /api/v1/services/{id}/visits/{visitId}`. Without `max_uses` a link is for one person, without `expires_at` it has no end.
