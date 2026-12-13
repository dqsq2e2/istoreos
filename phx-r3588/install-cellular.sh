#!/usr/bin/env bash
set -eu
port=$(cd -- "$(dirname -- "$0")" && pwd)
root=${1:?output root required}
install -d "$root/usr/sbin" "$root/lib/upgrade/keep.d"
printf '%s\n' /etc/phx-cellular/ >"$root/lib/upgrade/keep.d/phx-cellular"
root=$(realpath "$root")
(
 cd "$port/phx-gateway"
 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -mod=readonly -buildvcs=false -trimpath -ldflags='-s -w' -o "$root/usr/sbin/phx-cellular" .
)
install -Dm755 "$port/phx-gateway.init" "$root/etc/init.d/phx-cellular"
install -Dm755 "$port/99-phx-cellular" "$root/etc/uci-defaults/99-phx-cellular"
install -Dm644 "$port/phx-menu.css" "$root/usr/share/phx-cellular/menu.css"
install -Dm644 "$port/phx-cellular.lua" "$root/usr/lib/lua/luci/phx_cellular.lua"
install -Dm644 "$port/phx-cellular.js" "$root/www/luci-static/resources/view/modem/phx_cellular.js"
install -Dm755 "$port/phx-fm650-query" "$root/usr/libexec/phx-fm650-query"
