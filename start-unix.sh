#!/usr/bin/env sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
printf '\nGlobal Weather Forecasting Database\nDashboard: http://localhost:8080\nKeep this terminal open. Press Ctrl+C to stop.\n\n'
if [ "$(uname -s)" = "Linux" ] && [ "$(uname -m)" = "x86_64" ] && [ -x ./bin/weather-linux-amd64 ]; then
  exec ./bin/weather-linux-amd64 demo
fi
if ! command -v go >/dev/null 2>&1; then
  printf 'Install Go from https://go.dev/doc/install, then run this script again.\n' >&2
  exit 1
fi
exec go run . demo
