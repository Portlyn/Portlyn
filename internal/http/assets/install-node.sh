#!/bin/sh
# Portlyn node agent installer.
# Usage:
#   curl -fsSL https://<portlyn-host>/install.sh | sudo sh -s -- --token <ENROLLMENT_TOKEN>
#   curl -fsSL https://<portlyn-host>/install.sh | sudo sh -s -- --uninstall
set -eu

PATH="${PATH}:/usr/local/bin:/usr/bin:/bin"
export PATH

API_BASE="__API_BASE__"
DOWNLOAD_BASE="__DOWNLOAD_BASE__"
VERSION="__VERSION__"
TOKEN=""
NAME=""
UNINSTALL="0"
INSTALL_DIR="/usr/local/bin"
BIN_NAME="portlyn-nodeagent"
STATE_DIR="/var/lib/portlyn-nodeagent"
PRIVATE_STATE_DIR="/var/lib/private/portlyn-nodeagent"
CONFIG_DIR="/etc/portlyn-nodeagent"
UNIT_DIR="/etc/systemd/system"
PLIST_DIR="/Library/LaunchDaemons"
MAC_LOG="/var/log/portlyn-nodeagent.log"
SERVICE_NAME="portlyn-nodeagent"
LABEL="dev.portlyn.nodeagent"
REQUIRE_SIGNATURE="1"
ALLOW_UNSIGNED="${ALLOW_UNSIGNED:-0}"
DOCKER="0"
SAN_REGEXP='^https://github\.com/Portlyn/Portlyn/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'
SIGNER_REPO="Portlyn/Portlyn"
OIDC_ISSUER="https://token.actions.githubusercontent.com"

# The digests below are pinned here, so a bootstrapped cosign is checked against
# a value that does not come from the release channel it is about to verify.
COSIGN_VERSION="v2.6.5"
COSIGN_BASE="https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}"

while [ $# -gt 0 ]; do
  case "$1" in
    --token) TOKEN="$2"; shift 2 ;;
    --token=*) TOKEN="${1#*=}"; shift ;;
    --api) API_BASE="$2"; shift 2 ;;
    --api=*) API_BASE="${1#*=}"; shift ;;
    --name) NAME="$2"; shift 2 ;;
    --name=*) NAME="${1#*=}"; shift ;;
    --version) VERSION="$2"; shift 2 ;;
    --version=*) VERSION="${1#*=}"; shift ;;
    --download-base) DOWNLOAD_BASE="$2"; shift 2 ;;
    --download-base=*) DOWNLOAD_BASE="${1#*=}"; shift ;;
    --require-signature) REQUIRE_SIGNATURE="1"; shift ;;
    --allow-unsigned) ALLOW_UNSIGNED="1"; shift ;;
    --uninstall) UNINSTALL="1"; shift ;;
    --docker) DOCKER="1"; shift ;;
    *) echo "unknown argument: $1" >&2; exit 1 ;;
  esac
done

err() { echo "error: $*" >&2; exit 1; }

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
  linux|darwin) ;;
  *) err "unsupported OS: $os" ;;
esac

SUDO=""
if [ "$(id -u)" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then SUDO="sudo"; else err "run as root or install sudo."; fi
fi

if [ "$UNINSTALL" = "1" ]; then
  if [ "$os" = "darwin" ]; then
    $SUDO launchctl bootout "system/${LABEL}" 2>/dev/null || true
    $SUDO rm -f "${PLIST_DIR}/${LABEL}.plist" "$MAC_LOG"
  elif command -v systemctl >/dev/null 2>&1; then
    $SUDO systemctl disable --now "${SERVICE_NAME}.service" 2>/dev/null || true
    $SUDO rm -f "${UNIT_DIR}/${SERVICE_NAME}.service"
    $SUDO systemctl daemon-reload
  fi
  $SUDO rm -f "${INSTALL_DIR}/${BIN_NAME}"
  $SUDO rm -rf "$CONFIG_DIR" "$STATE_DIR" "$PRIVATE_STATE_DIR"
  echo "The Portlyn node agent is removed from this machine."
  exit 0
fi

[ -n "$TOKEN" ] || err "missing --token. Create an install command in Portlyn under Nodes."
[ -n "$API_BASE" ] || err "missing --api (Portlyn base URL)."
[ -n "$NAME" ] || NAME="$(hostname 2>/dev/null || echo portlyn-node)"

arch="$(uname -m)"
case "$arch" in
  x86_64|amd64) arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *) err "unsupported architecture: $arch" ;;
esac

ext=""
asset="${BIN_NAME}-${os}-${arch}${ext}"
if [ "$VERSION" = "latest" ]; then
  release_base="${DOWNLOAD_BASE}/latest/download"
else
  release_base="${DOWNLOAD_BASE}/download/${VERSION}"
fi
url="${release_base}/${asset}"
checksum_url="${release_base}/checksums.txt"

if command -v curl >/dev/null 2>&1; then
  DL="curl -fsSL -o"
elif command -v wget >/dev/null 2>&1; then
  DL="wget -qO"
else
  err "need curl or wget to download the agent."
fi

if command -v sha256sum >/dev/null 2>&1; then
  SHA="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  SHA="shasum -a 256"
else
  err "need sha256sum or shasum to verify the download."
fi

tmp="$(mktemp)"
sums="$(mktemp)"
sig="$(mktemp)"
cert="$(mktemp)"
cosign_bin="$(mktemp)"
trap 'rm -f "$tmp" "$sums" "$sig" "$cert" "$cosign_bin"' EXIT
echo "Downloading ${asset} ..."
$DL "$tmp" "$url" || err "download failed: $url"

echo "Verifying checksum ..."
$DL "$sums" "$checksum_url" || err "could not fetch checksums.txt for integrity verification: $checksum_url"
expected="$(grep " ${asset}\$" "$sums" | awk '{print $1}' | head -n1)"
[ -n "$expected" ] || err "no checksum entry for ${asset} in checksums.txt"
actual="$($SHA "$tmp" | awk '{print $1}')"
if [ "$expected" != "$actual" ]; then
  err "checksum mismatch for ${asset}: expected ${expected}, got ${actual}"
fi
echo "Checksum OK."

# --allow-unsigned (or ALLOW_UNSIGNED=1) downgrades to checksum-only verification.
# Note: checksums.txt is fetched over the same channel as the binary, so this
# only proves integrity, not authenticity. Signature verification is the default.
if [ "$ALLOW_UNSIGNED" = "1" ]; then
  REQUIRE_SIGNATURE="0"
fi

pinned_cosign_sha() {
  case "$1" in
    linux-amd64)  echo "c3b4f5410e608af03a5eb0aaac84a4313d8da131248e08ff1759ac70c79d1644" ;;
    linux-arm64)  echo "426193b4c5da4d4d643e822f48fe0cc8a476ca1782a272704831f5a0cef716d7" ;;
    darwin-amd64) echo "0f8a1a70c81de9740a2b62e91307ff396ce54e7dd80568d42411bb2d9d44269c" ;;
    darwin-arm64) echo "4d41cc18f0563907c0c785b51db76e1d1af10db4422b605ba876b1758e1771ab" ;;
    *) echo "" ;;
  esac
}

bootstrap_cosign() {
  expected_cosign="$(pinned_cosign_sha "${os}-${arch}")"
  [ -n "$expected_cosign" ] || return 1
  $DL "$cosign_bin" "${COSIGN_BASE}/cosign-${os}-${arch}" >/dev/null 2>&1 || return 1
  actual_cosign="$($SHA "$cosign_bin" | awk '{print $1}')"
  [ "$expected_cosign" = "$actual_cosign" ] || return 1
  chmod +x "$cosign_bin"
  COSIGN="$cosign_bin"
  return 0
}

COSIGN=""
if command -v cosign >/dev/null 2>&1; then
  COSIGN="cosign"
elif [ "$REQUIRE_SIGNATURE" = "1" ]; then
  echo "cosign not found; fetching pinned cosign ${COSIGN_VERSION} ..."
  if bootstrap_cosign; then
    echo "cosign ${COSIGN_VERSION} verified against pinned digest."
  else
    err "no trustworthy verifier available.
Install cosign (https://docs.sigstore.dev/cosign/installation) or your distribution's
package, then re-run this installer. Verification must not depend on the binary
being installed, so there is no fallback."
  fi
fi

if [ -n "$COSIGN" ]; then
  echo "Verifying signature (cosign) ..."
  $DL "$sig" "${release_base}/checksums.txt.sig" || err "could not fetch checksums.txt.sig for signature verification"
  $DL "$cert" "${release_base}/checksums.txt.pem" || err "could not fetch checksums.txt.pem for signature verification"
  signer_ref=""
  [ "$VERSION" = "latest" ] || signer_ref="refs/tags/${VERSION}"
  "$COSIGN" verify-blob \
    --certificate "$cert" \
    --signature "$sig" \
    --certificate-identity-regexp "$SAN_REGEXP" \
    --certificate-oidc-issuer "$OIDC_ISSUER" \
    --certificate-github-workflow-repository "$SIGNER_REPO" \
    --certificate-github-workflow-trigger push \
    --certificate-github-workflow-ref "$signer_ref" \
    "$sums" >/dev/null 2>&1 || err "cosign signature verification failed for checksums.txt"
  echo "Signature OK."
else
  echo "WARNING: --allow-unsigned set. Verified checksum only." >&2
  echo "WARNING: the download's authenticity is NOT verified. Install cosign for full Sigstore verification." >&2
fi

chmod +x "$tmp"

$SUDO mkdir -p "$INSTALL_DIR"
$SUDO mv "$tmp" "${INSTALL_DIR}/${BIN_NAME}"
echo "Installed ${INSTALL_DIR}/${BIN_NAME}"

# The token stays out of the service definition and out of the process list.
write_token() {
  umask 077
  printf '%s' "$TOKEN" | $SUDO tee "$1" >/dev/null
  $SUDO chmod 0600 "$1"
}

xml() { printf '%s' "$1" | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'; }

# Quotes a value for ExecStart, where % and $ have a meaning of their own.
unit() { printf '"%s"' "$(printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g; s/%/%%/g; s/\$/$$/g')"; }

if [ "$DOCKER" = "1" ] && [ "$os" = "darwin" ]; then
  echo "WARNING: containers are only found on Linux." >&2
fi

if [ "$os" = "darwin" ]; then
  $SUDO mkdir -p "$STATE_DIR"
  $SUDO chmod 0700 "$STATE_DIR"
  write_token "${STATE_DIR}/enrollment-token"
  $SUDO touch "$MAC_LOG"
  $SUDO chown -R daemon "$STATE_DIR" "$MAC_LOG"
  plist="${PLIST_DIR}/${LABEL}.plist"
  $SUDO tee "$plist" >/dev/null <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>${LABEL}</string>
  <key>ProgramArguments</key>
  <array>
    <string>${INSTALL_DIR}/${BIN_NAME}</string>
    <string>--api</string><string>$(xml "$API_BASE")</string>
    <string>--name</string><string>$(xml "$NAME")</string>
    <string>--state</string><string>${STATE_DIR}/state.json</string>
    <string>--token-file</string><string>${STATE_DIR}/enrollment-token</string>
  </array>
  <key>UserName</key><string>daemon</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>${MAC_LOG}</string>
</dict>
</plist>
EOF
  $SUDO chown root:wheel "$plist"
  $SUDO chmod 0644 "$plist"
  $SUDO launchctl bootout "system/${LABEL}" 2>/dev/null || true
  # launchd needs a moment to let go of the old service.
  tries=0
  until $SUDO launchctl bootstrap system "$plist" 2>/dev/null; do
    tries=$((tries + 1))
    [ "$tries" -lt 10 ] || err "launchd did not start the service ${LABEL}"
    sleep 1
  done
  echo "The node agent is running. Its log is in ${MAC_LOG}"
elif command -v systemctl >/dev/null 2>&1; then
  $SUDO mkdir -p "$CONFIG_DIR"
  $SUDO chmod 0700 "$CONFIG_DIR"
  write_token "${CONFIG_DIR}/enrollment-token"
  docker_group=""
  if [ "$DOCKER" = "1" ]; then
    if grep -q '^docker:' /etc/group; then
      docker_group="SupplementaryGroups=docker"
    else
      echo "WARNING: there is no group docker, containers will not be found." >&2
    fi
  fi
  $SUDO tee "${UNIT_DIR}/${SERVICE_NAME}.service" >/dev/null <<EOF
[Unit]
Description=Portlyn node agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=${INSTALL_DIR}/${BIN_NAME} --api $(unit "$API_BASE") --name $(unit "$NAME") --state "${STATE_DIR}/state.json"
LoadCredential=enrollment-token:${CONFIG_DIR}/enrollment-token
Restart=always
RestartSec=5
DynamicUser=yes
${docker_group}
StateDirectory=portlyn-nodeagent
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF
  $SUDO chmod 0644 "${UNIT_DIR}/${SERVICE_NAME}.service"
  $SUDO systemctl daemon-reload
  $SUDO systemctl enable "${SERVICE_NAME}.service"
  $SUDO systemctl restart "${SERVICE_NAME}.service"
  echo "The node agent is running. Its log: journalctl -u ${SERVICE_NAME}"
else
  $SUDO mkdir -p "$STATE_DIR"
  write_token "${STATE_DIR}/enrollment-token"
  echo "systemd not found. Start the agent with your init system:"
  echo "  ${INSTALL_DIR}/${BIN_NAME} --api \"${API_BASE}\" --name \"${NAME}\" --state \"${STATE_DIR}/state.json\" --token-file \"${STATE_DIR}/enrollment-token\""
fi
