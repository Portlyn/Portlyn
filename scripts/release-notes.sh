#!/bin/sh
# Prints the section of a version from CHANGELOG.md.
set -eu

version="${1#v}"
notes="$(awk -v version="$version" '
  /^## \[/ { found = index($0, "## [" version "]") == 1; next }
  found
' "$(dirname "$0")/../CHANGELOG.md")"

if [ -z "$notes" ]; then
  echo "CHANGELOG.md has no section for ${version}" >&2
  exit 1
fi
printf '%s\n' "$notes"
