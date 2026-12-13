#!/usr/bin/env bash
set -euo pipefail
port=$(cd "$(dirname "$0")" && pwd)
root=${1:?target root required}
install -d "$root/usr/libexec" "$root/lib/upgrade"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags='-s -w' -o "$root/usr/libexec/phx-upgrade" "$port/sysupgrade/main.go"
install -m644 "$port/sysupgrade/hotfixes.sha256" "$root/lib/upgrade/phx-bridge.sha256"
