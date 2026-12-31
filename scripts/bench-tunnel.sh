#!/bin/sh
# Measures the tunnel between hub and node over different internet lines:
#   ./scripts/bench-tunnel.sh [pattern] [runs]
set -eu
cd "$(dirname "$0")/.."
exec go test ./internal/tunnel -run '^$' -bench "BenchmarkTunnel/${1:-.*}" -benchtime 1x -count "${2:-1}"
