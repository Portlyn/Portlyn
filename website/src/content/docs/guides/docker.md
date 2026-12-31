---
title: Docker containers
description: Find running containers and publish them with one click or by label.
sidebar:
  order: 5
---

The hub and the node agent list the containers on their machine as soon as they may read the Docker or Podman socket. Under **Services**, **Found on your servers** shows those without a service. **Publish** opens the form with name, address and port filled in. The service follows when the container gets another address.

## Give a node access

Turn on **Find Docker containers** when you copy the install command of a new node. For an existing one, add its service to the `docker` group:

```bash
sudo systemctl edit portlyn-nodeagent
```

```ini
[Service]
SupplementaryGroups=docker
```

Then run `sudo systemctl restart portlyn-nodeagent`. Agents up to 1.7 need an update first.

Whoever can use the Docker socket controls the machine. A proxy that only allows reading the list avoids that, see below.

## Use a read-only socket proxy

The hub is open to the internet, so give it a proxy instead of the socket. Next to the Compose file of Portlyn, in `docker-compose.override.yml`:

```yaml
services:
  portlyn:
    environment:
      PORTLYN_DOCKER_HOST: tcp://portlyn-docker:2375
    networks: [default, docker-api, apps]

  portlyn-docker:
    image: tecnativa/docker-socket-proxy:v0.5.0
    restart: unless-stopped
    environment:
      CONTAINERS: "1"
      POST: "0"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    networks: [docker-api]

networks:
  docker-api:
    internal: true
  apps:
    name: apps
```

Without Docker, the hub from the install script cannot open Unix sockets. Publish the proxy with `ports: ["127.0.0.1:2375:2375"]` and set `PORTLYN_DOCKER_HOST=tcp://127.0.0.1:2375`.

## Which addresses are used

| Portlyn runs | Container | Address |
| --- | --- | --- |
| in a container | in a shared network | container name and its own port |
| in a container | published port only | the Docker host |
| on the machine | published port | `127.0.0.1` |
| on the machine | not published | address of the container |

Rootless Docker and Podman need a published port or a shared network.

## Publish by label

```yaml
services:
  wiki:
    image: ghcr.io/requarks/wiki:2
    networks: [apps]
    labels:
      portlyn.enable: "true"
      portlyn.host: wiki.example.com

networks:
  apps:
    external: true
```

Whoever can start containers could publish them this way. An admin therefore allows labels once per server under **Found on your servers**, **Labels**.

| Label | Meaning |
| --- | --- |
| `portlyn.enable` | `true` creates the service. |
| `portlyn.host` | Full host name under one of your domains. Required. |
| `portlyn.port` | Port inside the container. Required when it has several. |
| `portlyn.scheme` | `http` or `https`. Default `http`. |
| `portlyn.access` | `account` or `public`. Default `account`. |
| `portlyn.name` | Name in the dashboard. Default is the name of the container. |
| `portlyn.hide` | `true` leaves the container out of the list. |

- Address and first target of such a service are read-only. Name and access are too when a label sets them. Everything else, also a PIN, further targets or staying open during a [lockdown](/guides/networks-and-rules/#lockdown), is set in the dashboard.
- The service pauses when its container has been gone for ten minutes and comes back with it. It pauses at once when another container gets the address, when `portlyn.enable` is removed or when a label is wrong. The dashboard shows the reason. A service that you pause yourself stays paused.
- A host that a service already uses is refused.

## Turn it off

Set `PORTLYN_DOCKER_HOST=off`.
