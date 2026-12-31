---
title: Update
description: Update the hub and its nodes, and go back if you have to.
---

Read the upgrade notes in the [changelog](https://github.com/portlyn/Portlyn/blob/main/CHANGELOG.md) first. The hub looks for a new version every 12 hours and shows it in the dashboard. `UPDATE_CHECK=false` turns that off.

## One container

```bash
docker pull ghcr.io/portlyn/portlyn:1
docker rm -f portlyn
docker run -d --name portlyn --restart unless-stopped \
  -p 80:80 -p 443:443 -p 51820:51820/udp \
  -v portlyn:/data ghcr.io/portlyn/portlyn:1
```

With a Compose file:

```bash
docker compose pull && docker compose up -d
```

## Binary

```bash
sudo portlyn update
```

It checks the signature, replaces the binary and restarts the service. If the new version does not start, the old one and its database come back.

## Compose with PostgreSQL

```bash
git pull
docker compose --env-file .env.docker exec -T postgres pg_dump -U portlyn portlyn > before-update.sql
docker compose --env-file .env.docker pull
docker compose --env-file .env.docker up -d
```

## Nodes

Update the hub first, then the nodes:

```bash
sudo portlyn-nodeagent update
```

A node agent in a container is updated by pulling its image. Older agents keep working, the dashboard shows which ones are out of date.

## Several hubs

Update all of them. A hub of an older version does not know the newer limits, so do not turn on new features before the last one is updated.

## Go back

An old version must not use the database of a newer one. [Backup and restore](/operations/backup-restore/#updates) says how to get the earlier database back.
