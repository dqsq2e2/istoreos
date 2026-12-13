#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail

port=$(cd -- "$(dirname -- "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
install -d dl package/phx-display package/phx-management package/phx-apps
provenance="$work/phx-addon-sources.tsv"

download() {
	local url=$1 archive=$2 hash=${3:-}
	if [[ -z "$hash" && -f "dl/$archive.phx-sha256" ]]; then
		read -r hash < "dl/$archive.phx-sha256"
	fi
	if [[ -n "$hash" && -f "dl/$archive" ]] &&
		printf '%s  %s\n' "$hash" "dl/$archive" | sha256sum --check --status; then
		printf '%s\n' "$hash"
		return
	fi

	curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location \
		--retry 2 --connect-timeout 15 --max-time 900 --output "$work/$archive" "$url" || return
	if [[ -n "$hash" ]]; then
		printf '%s  %s\n' "$hash" "$work/$archive" | sha256sum --check --status || return
	else
		hash=$(sha256sum "$work/$archive" | cut -d ' ' -f 1) || return
	fi
	mv -- "$work/$archive" "dl/$archive" || return
	printf '%s\n' "$hash" > "dl/$archive.phx-sha256"
	printf '%s\n' "$hash"
}

stage_package() {
	local owner=$1 repo=$2 revision=$3 hash=$4 strip=$5
	local url="https://github.com/$owner/$repo"
	if [[ "$revision" == @lock ]]; then
        read -r revision hash < <(awk -v key="$owner/$repo" '$1==key {print $2,$3}' "$port/plugins.lock")
        [[ $revision =~ ^[0-9a-f]{40}$ && $hash =~ ^[0-9a-f]{64}$ ]]
    fi
	local archive="$repo-$revision.tar.gz"
	local path
	local -a archive_paths=()
	shift 5

	hash=$(download "https://codeload.github.com/$owner/$repo/tar.gz/$revision" "$archive" "$hash")
	printf '%s\t%s\t%s\t%s\n' "$owner/$repo" "$revision" "$hash" "$*" >> "$provenance"
	for path in "$@"; do
		archive_paths+=("$repo-$revision/$path")
	done
	tar -xf "dl/$archive" -C "$work" --strip-components="$strip" "${archive_paths[@]}"
}

stage_package linkease lcdsimple @lock "" 1 lcdsimple
stage_package linkease nas-packages @lock "" 3 network/services/quickstart
stage_package linkease nas-packages-luci @lock "" 2 luci/luci-app-quickstart
# Match the driver settings page shipped with EasePi R2.
stage_package jjm2473 openwrt-apps @lock "" 1 \
	luci-app-cpufreq luci-alias.mk LICENSE
stage_package Siriling 5G-Modem-Support @lock "" 1 \
	luci-app-modem quectel_cm_5G
# Use the same rolling feeds as wrt_release and record the revision selected for this build.
stage_package gdy666 luci-app-lucky @lock "" 1 lucky luci-app-lucky
stage_package kenzok8 small-package @lock "" 1 luci-app-openclash luci-app-easytier
stage_package dqsq2e2 luci-app-zTC1Control @lock "" 1 luci-app-ztc1control
stage_package dqsq2e2 luci-app-tingreader @lock "" 1 luci-app-tingreader version.mk
install -m 644 "$work/version.mk" package/phx-apps/version.mk
mv "$work/luci-app-easytier" "$work/et-src"
mv "$work/et-src/luci-app-easytier" "$work/"
mv "$work/et-src/easytier" "$work/"
sed -i -e 's/util.pcdata/xml.pcdata/g' "$work/luci-app-easytier/luasrc/model/cbi/easytier.lua"
python3 "$port/release-assets.py" "$work" "$provenance"
stage_package kenzok8 openwrt-honk @lock "" 1 honk luci-app-honk
stage_package kenzok8 wall @lock "" 1 v2ray-geodata
stage_package VIKINGYFY packages @lock "" 1 axonhub luci-app-axonhub luci-app-upnp miniupnpd luci-app-wolultra
stage_package immortalwrt luci @lock "" 2 applications/luci-app-eqos applications/luci-app-samba4
stage_package immortalwrt packages @lock "" 2 net/samba4
# wrt_release's ImmortalWrt SONiC UI
# is paired here with the upstream patch set for the iStoreOS 6.12 kernel.
stage_package dqsq2e2 immortalwrt @lock "" 1 \
	package/emortal/luci-app-fullconenat-sonic package/network/utils/fullconenat-sonic
stage_package mufeng05 openwrt-sonic-fullcone @lock "" 1 \
	kernel firewall/firewall4 patches/{libnftnl,nftables,iptables}

patch --directory="$work/lcdsimple" --strip=1 --fuzz=0 --input="$port/lcdsimple.patch"
git -C "$work" apply "$port/cellular-packages.patch"
if git -C feeds/packages apply --check "$port/modemmanager-phx-ncm.patch" 2>/dev/null; then
	git -C feeds/packages apply "$port/modemmanager-phx-ncm.patch"
else
	git -C feeds/packages apply --reverse --check "$port/modemmanager-phx-ncm.patch"
fi
python3 "$port/menu-phx.py" "$work/luci-app-modem/luasrc/controller/modem.lua"
bash "$port/install-cellular.sh" "$work/cell-root"
install -d files/usr
cp -a "$work/cell-root/etc" "$work/cell-root/lib" files/
cp -a "$work/cell-root/usr/sbin" "$work/cell-root/usr/share" files/usr/
install -m 644 "$port/phx-cellular.lua" "$work/luci-app-modem/luasrc/phx_cellular.lua"
install -D -m 644 "$port/phx-cellular.js" \
	"$work/luci-app-modem/htdocs/luci-static/resources/view/modem/phx_cellular.js"
install -D -m 755 "$port/phx-fm650-query" "$work/luci-app-modem/root/usr/libexec/phx-fm650-query"
cp -a "$work/lcdsimple" "$work/quickstart" "$work/luci-app-quickstart" package/phx-display/
cp -a "$work/luci-app-cpufreq" "$work/luci-alias.mk" "$work/LICENSE" package/phx-management/
rm -f -- package/phx-management/luci-app-modem/luasrc/view/modem/phx_cellular.htm
cp -a "$work/luci-app-modem" "$work/quectel_cm_5G" package/phx-management/
install -D -m 644 "$port/ndisc6.mk" package/phx-management/ndisc/Makefile

# Use matching UPnP frontend/backend and the geodata releases selected for Honk.
rm -f -- package/feeds/luci/{luci-app-upnp,luci-app-samba4} package/feeds/packages/{miniupnpd,v2ray-geodata,samba4}
lucky_version=3.10.0
lucky_url=https://release.66666.host/v3.10.0beta/3.10.0_wanji_docker
lucky_archive=lucky_3.10.0_Linux_arm64_wanji_docker.tar.gz
lucky_hash=$(download "$lucky_url/$lucky_archive" "$lucky_archive" 2b44be62fcb484c03976dc4eb62b9feabeedd01d631210b9d2ee1807262c5a63)
printf '%s\t%s\t%s\t%s\n' "$lucky_url" "$lucky_version" "$lucky_hash" "$lucky_archive" >> "$provenance"
sed -i -e "s|^PKG_VERSION:=.*|PKG_VERSION:=$lucky_version|" \
	-e 's|^PKG_SOURCE:=.*|PKG_SOURCE:=$(PKG_NAME)_$(PKG_VERSION)_Linux_$(LUCKY_ARCH)_wanji_docker.tar.gz|' \
	-e "s|^PKG_SOURCE_URL:=.*|PKG_SOURCE_URL:=$lucky_url|" \
	-e "s|^PKG_HASH:=.*|PKG_HASH:=$lucky_hash|" "$work/lucky/Makefile"
sed -i -e "s/option enabled '1'/option enabled '0'/" -e "s/option logger '1'/option logger '0'/" \
	"$work/lucky/files/luckyuci"
sed -i 's|include ../../luci.mk|include $(TOPDIR)/feeds/luci/luci.mk|' \
	"$work"/luci-app-{eqos,samba4}/Makefile
sed -i 's|^include ../../lang/|include $(TOPDIR)/feeds/packages/lang/|' \
	"$work/samba4/Makefile"
sed -i 's|admin/nas|admin/services|g' \
	"$work/luci-app-samba4/root/usr/share/luci/menu.d/luci-app-samba4.json"
sed -i 's/+miniupnpd /+miniupnpd-nftables /' "$work/luci-app-upnp/Makefile"
sed -i 's/^PKG_RELEASE:=beta$/PKG_RELEASE:=1/' "$work/luci-app-openclash/Makefile"
git -C "$work" apply "$port/axonhub-build.patch"
addons=(luci-app-tingreader easytier luci-app-easytier luci-app-ztc1control lucky luci-app-lucky luci-app-openclash honk luci-app-honk v2ray-geodata axonhub \
	luci-app-axonhub luci-app-upnp miniupnpd luci-app-wolultra luci-app-eqos samba4 luci-app-samba4)
for addon in "${addons[@]}"; do
	rm -rf -- "package/phx-apps/$addon"
	cp -a "$work/$addon" package/phx-apps/
done
install -D -m 644 "$work/openclash-mihomo.Makefile" package/phx-apps/openclash-mihomo/Makefile
bash "$port/install-sonic.sh" "$work"
install -D -m 644 "$provenance" build_dir/phx-addon-sources.tsv

# Match wrt_release's top-level Docker entry using the installed LuCI views.
python3 - <<'PY'
import json
from pathlib import Path

mm_menu = Path("feeds/luci/protocols/luci-proto-modemmanager/"
               "root/usr/share/luci/menu.d/luci-proto-modemmanager.json")
mm_routes = json.loads(mm_menu.read_text())
if mm_routes["admin/status/modemmanager"].pop("title", None) is not None:
    mm_menu.write_text(json.dumps(mm_routes, indent="\t", ensure_ascii=False) + "\n")

package = Path("feeds/luci/applications/luci-app-dockerman")
menu = package / "root/usr/share/luci/menu.d/luci-app-dockerman.json"
common = package / "htdocs/luci-static/resources/dockerman/common.js"
old, new = "admin/services/dockerman", "admin/docker"

routes = json.loads(menu.read_text())
if new not in routes:
    routes = {
        path.replace(old, new): route for path, route in routes.items()
    }
    for route in routes.values():
        action = route.get("action", {})
        if action.get("type") == "alias":
            action["path"] = action["path"].replace(old, new)
    routes[new].update(title="Docker", order=45)
    # QuickStart and existing bookmarks can still dispatch the old URLs.
    for path in (old, f"{old}/*"):
        routes[path] = {"action": {"type": "alias", "path": new}}
    menu.write_text(json.dumps(routes, indent="\t", ensure_ascii=False) + "\n")

source = common.read_text()
if old in source:
    common.write_text(source.replace(old, new))
PY
