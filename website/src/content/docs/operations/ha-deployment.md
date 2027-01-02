---
title: High availability
description: Running more than one hub.
---

This guide defines the currently supported high-availability mode for Portlyn.

Read this first: the cluster path is implemented and documented, but it is not
covered by automated failover tests. Losing an instance and rolling an upgrade
across the cluster have been reasoned through, not proven in CI. A single hub is
the safer default until that changes.

## Supported cluster mode

- Multiple Portlyn instances behind a load balancer
- Shared PostgreSQL database
- Shared Redis instance (rate limits and passkey sign-ins count for all instances)

## Required settings

- `DATABASE_DRIVER=postgres`
- `DATABASE_URL=...` pointing at shared PostgreSQL
- `REDIS_URL=...` pointing at shared Redis
- The same `ACME_ENABLED` on all nodes

## Certificates

Every instance requests and renews certificates. Each one is locked in the
database while an instance works on it, so none is requested twice.
`ACME_LEADER=false` keeps an instance from starting renewals by itself. At least
one has to go without it.

## Deployment notes

- Keep auth and crypto secrets identical across all instances: `JWT_SIGNING_SECRET`, `SESSION_BRIDGE_SECRET`, `OIDC_STATE_SECRET`, `MFA_ENCRYPTION_SECRET`, `CSRF_SECRET`, `DATA_ENCRYPTION_SECRET`, and `AUDIT_HMAC_SECRET` (a differing `AUDIT_HMAC_SECRET` breaks audit hash-chain verification across instances).
- Use the same app version across the cluster during rollout.
- Each instance keeps its own country database next to its certificate directory. The switch in the settings and uploaded files apply to all instances within 30 seconds.
- Changes to services, groups, people, keys, named networks and a lockdown reach all instances within a few seconds, with or without Redis. Open connections of people who lose access end with them.
- Configure health checks against `/readyz` and `/healthz`.
- If Redis is unavailable, Portlyn falls back to local mode; this is not a supported HA steady state.

## Rollout pattern

1. Drain one instance from the load balancer.
2. Upgrade it and verify `/readyz`.
3. Re-add it and continue with next instance.

## Failure handling

- If an instance fails while it requests a certificate, another one takes over within two minutes.
- If Redis fails, expect degraded cluster behavior and restore Redis first.
- If PostgreSQL fails, all nodes become unready; restore DB before rotating app nodes.
