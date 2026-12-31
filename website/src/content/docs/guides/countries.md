---
title: Countries and network operators
description: Limit services and ports by where a visitor comes from.
sidebar:
  order: 5
---

Portlyn can look up the country and the network operator of a visitor. It is off until you turn it on, either in **Settings**, **Network protection**, or right in the form where you want to choose a country.

## What happens when it is on

The hub downloads two files from [ip-location-db](https://github.com/sapics/ip-location-db), about 19 MB together, and checks once a day for newer ones. If GitHub does not answer and there is no usable file, or the current one is older than 45 days, it uses the files of [DB-IP](https://db-ip.com) and shows the link their licence asks for. Lookups happen on the hub. No visitor address is sent to anyone.

The files are in the folder `geo` next to the certificates, `/data/geo` in the container. They do not have to be backed up.

The request log then stores the country and the operator of each visitor. Mention that in your privacy notice if you have one.

## Rules

Services and ports have three lists: allowed countries, blocked countries and blocked network operators. An operator is found by its name or its number, for example `AS3320`.

- The hub checks blocked networks, allowed networks, CrowdSec, countries and operators in this order. Every one of them has to let the visitor pass.
- Addresses from the local network, the tunnel and shared provider addresses (`100.64.0.0/10`) have no country. Rules for countries and operators do not apply to them.
- A public address without a known country is refused when there are allowed countries, and let in when there are only blocked ones.
- Without a loaded file, services with such rules refuse everyone from the internet. `GEOIP_FAIL_OPEN=true` turns that around.

New rules can only be saved while the files are loaded.

## Why was somebody refused?

Open the request in **Logs**. It names the limit and offers the change that lets the visitor in, for example **Allow France**. Ports show the last refusal when you open them.

## Without internet access

Use **Upload file** in **Settings**, **Network protection**. It takes `.mmdb` files with countries or operators, also as `.mmdb.gz`, from any source with the layout of GeoLite2. An uploaded file is stored in the database, reaches every hub and stops the downloads.
