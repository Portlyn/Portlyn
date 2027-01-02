---
title: Getting back in
description: Getting back in when you have locked yourself out.
---

## With a link from the server

On the server, or in the container:

```bash
sudo portlyn rescue
docker exec portlyn portlyn rescue
```

It prints a link that works once and for 15 minutes. The link sets a new password for the admin, removes the second factor and all passkeys of that account, ends its sessions and turns password sign-in back on. It also helps an admin who only had single sign-on, the connected providers stay. With several admins, add `--email admin@example.com`.

The audit log shows `rescue_link_created`, `rescue_succeeded` and `rescue_failed`.

## Break-glass login

Break-glass is a one-time emergency login path for local admin accounts when normal auth paths are blocked (for example OIDC outage + admin MFA lockout).

### Enable

Set:

- `BREAK_GLASS_ENABLED=true`
- `BREAK_GLASS_TOKEN=<strong one-time token>`
- `BREAK_GLASS_TTL=15m` (or shorter)
- `BREAK_GLASS_ALLOW_CIDRS=127.0.0.1/32,::1/128` (or your secure jump-host CIDRs, or a named network such as `network:Office`)

### Use

Call:

- `POST /api/v1/auth/break-glass/login`

Body:

```json
{
  "email": "admin@example.com",
  "password": "your-local-admin-password",
  "token": "BREAK_GLASS_TOKEN"
}
```

Constraints:

- Allowed only from `BREAK_GLASS_ALLOW_CIDRS`. Behind a front proxy this is the address of the visitor. If the proxy does not send `X-Forwarded-For`, the login is refused.
- One-time token (consumed after successful login).
- Expired after `BREAK_GLASS_TTL`.
- Restricted to **active local admin accounts**.

### After recovery

1. Fix root cause (OIDC/MFA/DB/etc.).
2. Rotate `BREAK_GLASS_TOKEN`.
3. Disable break-glass (`BREAK_GLASS_ENABLED=false`) unless currently needed.
4. Review audit log entries:
   - `break_glass_login_failed`
   - `break_glass_login_succeeded`

