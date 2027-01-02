---
title: Backup and restore
description: One encrypted file for everything, nightly copies and the way back after an update.
---

A backup is one encrypted file with everything the hub knows: services, users, nodes, certificates, settings and the keys that stored passwords are encrypted with. It is the same for SQLite and PostgreSQL, so a backup from one can be restored into the other.

## Nightly copies

The hub writes a copy every night at 3:00 and keeps the last seven, in `backups` next to its database. Copy that folder to another machine from time to time.

| Variable | Default | |
| --- | --- | --- |
| `BACKUP_KEEP` | `7` | How many copies stay. `0` turns them off |
| `BACKUP_DIR` | `backups` next to the data | Where they are written |
| `BACKUP_PASSPHRASE` | `DATA_ENCRYPTION_SECRET` | What they are encrypted with |

## Download a backup

System, then Backup, then Download. Or on the server:

```bash
sudo portlyn backup hub.backup
```

With one container:

```bash
docker exec -it portlyn portlyn backup /data/hub.backup
docker cp portlyn:/data/hub.backup .
```

With the Compose stack:

```bash
docker compose --env-file .env.docker exec portlyn portlyn backup /data/hub.backup
docker compose --env-file .env.docker cp portlyn:/data/hub.backup .
```

The request log is not in the backup. Copy the folder `requests` of the data directory if you want to keep it.

## Restore

A new hub without an account can restore on its [setup page](/start/install/#first-start) and needs none of this. Sign-in providers come with the backup, but they lead to the address of the dashboard. If that address does not reach the new hub yet and passwords are turned off, sign in with [`portlyn rescue`](/operations/break-glass/).

Stop the hub, restore, start it again. The data that was there before is kept as `before-restore-<time>.backup`.

```bash
sudo systemctl stop portlyn
sudo portlyn restore hub.backup
sudo systemctl start portlyn
```

With one container. The hub in the container has to be able to read the file:

```bash
chmod a+r hub.backup
docker stop portlyn
docker run --rm -it -v portlyn:/data -v "$PWD/hub.backup:/hub.backup:ro" \
  ghcr.io/portlyn/portlyn:1 restore /hub.backup
docker start portlyn
```

With the Compose stack:

```bash
chmod a+r hub.backup
docker compose --env-file .env.docker stop portlyn
docker compose --env-file .env.docker run --rm -v "$PWD/hub.backup:/hub.backup:ro" portlyn restore /hub.backup
docker compose --env-file .env.docker up -d
```

When the machine has other keys than the backup, the command writes them to the `.env` file or, with Docker, prints the lines to set in `.env.docker`.

The passphrase is asked for, or taken from `PORTLYN_BACKUP_PASSPHRASE`.

## Updates

Before an update changes a SQLite database, the hub keeps a copy as `portlyn.db.before-<time>`. When `portlyn update` installs a version that does not start, the old version and that copy come back by themselves.

To go back by hand, stop the hub, delete `portlyn.db-wal` and `portlyn.db-shm`, move the copy to `portlyn.db` and start the previous version. With Docker that is the previous image tag. Never start an old version with the database of a newer one. It does not know the newer limits and can let in people whom they keep out.

PostgreSQL has no such copy. Make a [backup](#download-a-backup) or a dump before an update.
