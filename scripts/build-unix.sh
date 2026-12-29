#!/usr/bin/env sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
mkdir -p bin
CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags='-s -w' -o bin/weather .
printf 'Built bin/weather. Run ./bin/weather demo from the project directory.\n'
