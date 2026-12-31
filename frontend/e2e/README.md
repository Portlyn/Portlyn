# End to end tests

Playwright suite for the Portlyn admin UI. CI runs it on every push and pull
request against a throwaway hub, so these tests are not optional extras.

## What it covers

| File | Journeys |
| --- | --- |
| `first-start` | setup link, every page of an empty hub, restoring a backup |
| `https` | setup, sign-in, PIN and shared link on a hub with HTTPS |
| `login`, `mfa`, `passkeys`, `sign-in-ways` | passwords, codes, passkeys, single sign-on, German |
| `people`, `access` | invitations, every kind of access, asking for access, codes by email |
| `service-login`, `sharing` | return addresses, PINs, shared links, keys, rules for mobile apps |
| `limits` | countries and named networks, the reason in the log and its button |
| `states` | lockdown, maintenance, pause, redirect, second target, waking |
| `start-page`, `ports` | pinned apps, game servers, join links with the port itself |
| `devices-and-terminal` | own devices, SSH in the browser |
| `logs-and-files` | request log, setup file, test message of the alerts |
| `domains` | domains and networks |
| `pages`, `phone` | errors and sideways scrolling on every page, the main journeys on a phone |

## Run it

```bash
go build -o portlyn ./cmd/server          # with the UI in cmd/server/frontend_dist
sh scripts/e2e-hub.sh ./portlyn ./.tmp/e2e
cd frontend
npm run e2e:install
PLAYWRIGHT_BASE_URL=http://localhost:8000 PORTLYN_E2E_LIVE=1 npm run e2e
```

`scripts/e2e-hub.sh` runs `portlyn init` with a localhost domain, ACME off, admin
MFA not enforced and a high auth rate limit, then starts the hub on port 8000.
Those last two settings only exist so the suite can enrol MFA itself and log in
many times in a row. It never runs in development mode, which hides mistakes.

The suite needs Go for `scripts/e2e-tools`, an SSH server and a country database
for the tests. It starts further hubs from `../portlyn` on the ports after the
one of the hub.

| Variable | Meaning | Default |
| --- | --- | --- |
| `PORTLYN_E2E_PORT`, `PORTLYN_E2E_API_PORT` | Ports for `e2e-hub.sh` | 8000, 8080 |
| `PORTLYN_E2E_BINARY` | Binary for further hubs | `../portlyn` |
| `PORTLYN_E2E_DIR` | Folder of the running hub | `../.tmp/e2e` |

Without `PORTLYN_E2E_LIVE` only the tests that work against a bare frontend run.

## State

The suite changes the admin password on first run: `portlyn init` writes an
initial password and the first setup asks for a new one. `e2e/global-setup.ts`
does that once and every test then logs in with `PORTLYN_TEST_ADMIN_PASSWORD_AFTER_SETUP`.
Start from a fresh data directory if a run leaves the instance half configured.

## Adding tests

Still uncovered: node enrolment against a real agent, traffic through the
tunnel, VNC and client certificates.

Guidelines:

* Do not mock the backend. These tests exist to catch wiring bugs that unit tests cannot see.
* Keep selectors stable. Prefer roles and accessible names over CSS classes. Add
  an `aria-label` to icon-only buttons rather than reaching for a CSS selector.
* Take `test` from `e2e/support/lab.ts`. `lab` prepares apps, services and accounts through the API and removes them again.
* The page always holds an empty `alert` of the router. Look for the text of a message instead.
* A TOTP code cannot be replayed. Use `unusedTotp` from `e2e/totp.ts`.
