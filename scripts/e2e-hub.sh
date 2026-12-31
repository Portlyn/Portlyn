#!/bin/sh
# Boots a throwaway Portlyn hub for the Playwright suite:
#   ./scripts/e2e-hub.sh ./portlyn ./.tmp/e2e
# Admin MFA is not enforced (the suite enrols TOTP itself) and the auth rate
# limit is raised so repeated logins do not lock the run out.
set -eu

BINARY="${1:-./portlyn}"
RUN_DIR="${2:-./.tmp/e2e}"
ADMIN_EMAIL="${PORTLYN_TEST_ADMIN_EMAIL:-admin@example.test}"
PORT="${PORTLYN_E2E_PORT:-8000}"
API_PORT="${PORTLYN_E2E_API_PORT:-8080}"
ADMIN_PASSWORD="${PORTLYN_TEST_ADMIN_PASSWORD:-ChangeMeStrongerPasswordPlease!}"

BINARY="$(cd "$(dirname "$BINARY")" && pwd)/$(basename "$BINARY")"

rm -rf "$RUN_DIR"
mkdir -p "$RUN_DIR"
cd "$RUN_DIR"

"$BINARY" init --non-interactive \
  --domain localhost \
  --admin-email "$ADMIN_EMAIL" \
  --admin-password "$ADMIN_PASSWORD" \
  --acme=false \
  --output .env \
  --data-dir ./data

printf 'REQUIRE_MFA_FOR_ADMINS=false\nAUTH_RATE_LIMIT_ATTEMPTS=1000\n' >> .env
sed "s|^HTTP_ADDR=.*|HTTP_ADDR=:$API_PORT|; s|^PROXY_HTTP_ADDR=.*|PROXY_HTTP_ADDR=:$PORT|; s|^FRONTEND_BASE_URL=.*|FRONTEND_BASE_URL=http://localhost:$PORT|" .env > .env.ports
mv .env.ports .env

# The sign-in provider of the suite needs HTTPS and an address that is not
# loopback. The hub trusts this certificate.
hostname -I | tr ' ' '\n' | grep -E '^(10|172\.(1[6-9]|2[0-9]|3[01])|192\.168)\.' | head -n 1 > provider.address
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=provider -addext "subjectAltName=IP:$(cat provider.address)" \
  -keyout provider.key -out provider.pem 2> /dev/null

SSL_CERT_FILE="$PWD/provider.pem" "$BINARY" > hub.log 2>&1 &
echo "$!" > hub.pid

i=0
while [ "$i" -lt 60 ]; do
  if curl -fsS -o /dev/null http://localhost:$PORT/login; then
    echo "hub is up on http://localhost:$PORT"
    exit 0
  fi
  i=$((i + 1))
  sleep 1
done

echo "hub did not become ready" >&2
exit 1
