#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail

port=$(cd -- "$(dirname -- "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
install -d dl package/phx-display package/phx-management package/phx-apps
provenance="$work/phx-addon-sources.tsv"

# Fetch the current default branch once per repository for this build.
# Keep the resolved commit and digest only in the release provenance.
stage_package() {
	local owner=$1 repo=$2 strip=$3 path head revision archive hash attempt
	local -a archive_paths=()
	shift 3
	for attempt in 1 2 3; do
		if head=$(git ls-remote --exit-code "https://github.com/$owner/$repo.git" HEAD); then
			break
		fi
		sleep "$attempt"
	done
	revision=${head%%[[:space:]]*}
	[[ $revision =~ ^[0-9a-f]{40}$ ]] || { echo "Cannot resolve $owner/$repo" >&2; return 1; }
	archive="$work/$repo-$revision.tar.gz"
	curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --retry-all-errors \
		--connect-timeout 15 --max-time 900 -o "$archive" "https://codeload.github.com/$owner/$repo/tar.gz/$revision"
	hash=$(sha256sum "$archive" | cut -d ' ' -f 1)
	printf '%s\t%s\t%s\t%s\n' "$owner/$repo" "$revision" "$hash" "${*:-.}" | tee -a "$provenance"
	for path in "$@"; do
		archive_paths+=("$repo-$revision/$path")
	done
	if (( $# )); then
		tar -xf "$archive" -C "$work" --strip-components="$strip" "${archive_paths[@]}"
	else
		# The repository root is the package directory.
		mkdir "$work/$repo"
		tar -xf "$archive" -C "$work/$repo" --strip-components="$strip"
	fi
	rm -f -- "$archive"
}

# Use the same Lua controller and Engine API library as wrt_release.
stage_package lisaac luci-app-dockerman 2 applications/luci-app-dockerman
stage_package lisaac luci-lib-docker 2 collections/luci-lib-docker
python3 "$port/prepare-dockerman.py" "$work"
mv feeds/luci/applications/luci-app-dockerman "$work/original-dockerman"
mv "$work/luci-app-dockerman" feeds/luci/applications/
if [[ -d feeds/luci/libs/luci-lib-docker ]]; then
    mv feeds/luci/libs/luci-lib-docker "$work/original-docker-lib"
fi
mv "$work/luci-lib-docker" feeds/luci/libs/
ln -sfn ../../../feeds/luci/libs/luci-lib-docker package/feeds/luci/luci-lib-docker

stage_package linkease lcdsimple 1 lcdsimple
stage_package linkease nas-packages 3 network/services/quickstart
stage_package linkease nas-packages-luci 2 luci/luci-app-quickstart
# Match the driver settings page shipped with EasePi R2.
stage_package jjm2473 openwrt-apps 1 \
	luci-app-cpufreq luci-alias.mk LICENSE
stage_package Siriling 5G-Modem-Support 1 \
	luci-app-modem quectel_cm_5G
# Use the same rolling feeds as wrt_release and record the revision selected for this build.
stage_package gdy666 luci-app-lucky 1 lucky luci-app-lucky
stage_package kenzok8 small-package 1 luci-app-openclash luci-app-easytier
stage_package dqsq2e2 luci-app-zTC1Control 1 luci-app-ztc1control
stage_package huladabang luci-app-device-gateway 1
# Argon positions the empty-table placeholder over the preset buttons.
sed -i 's/rows.append(opener, entry);/rows.querySelectorAll("tr.placeholder").forEach(row => row.remove()); rows.append(opener, entry);/' \
	"$work/luci-app-device-gateway/htdocs/luci-static/resources/view/device-gateway/rules.js"
stage_package dqsq2e2 luci-app-tingreader 1 luci-app-tingreader version.mk
install -m 644 "$work/version.mk" package/phx-apps/version.mk
mv "$work/luci-app-easytier" "$work/et-src"
mv "$work/et-src/luci-app-easytier" "$work/"
mv "$work/et-src/easytier" "$work/"
sed -i -e 's/util.pcdata/xml.pcdata/g' "$work/luci-app-easytier/luasrc/model/cbi/easytier.lua"
python3 "$port/release-assets.py" "$work" "$provenance"
stage_package kenzok8 openwrt-honk 1 honk luci-app-honk
stage_package kenzok8 wall 1 v2ray-geodata
stage_package VIKINGYFY packages 1 axonhub luci-app-axonhub luci-app-upnp miniupnpd luci-app-wolultra
stage_package immortalwrt luci 2 applications/luci-app-eqos applications/luci-app-samba4
stage_package immortalwrt packages 2 net/samba4
# wrt_release's ImmortalWrt SONiC UI
# is paired here with the upstream patch set for the iStoreOS 6.12 kernel.
stage_package dqsq2e2 immortalwrt 1 \
	package/emortal/luci-app-fullconenat-sonic package/network/utils/fullconenat-sonic
stage_package mufeng05 openwrt-sonic-fullcone 1 \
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
release=$(python3 "$port/lucky-release.py")
read -r lucky_version lucky_url lucky_archive <<< "$release"
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --retry-all-errors \
    --connect-timeout 15 --max-time 900 -o "$work/$lucky_archive" "$lucky_url/$lucky_archive"
lucky_hash=$(sha256sum "$work/$lucky_archive" | cut -d ' ' -f 1)
mv "$work/$lucky_archive" "dl/$lucky_archive"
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
addons=(luci-app-device-gateway luci-app-tingreader easytier luci-app-easytier luci-app-ztc1control lucky luci-app-lucky luci-app-openclash honk luci-app-honk v2ray-geodata axonhub \
	luci-app-axonhub luci-app-upnp miniupnpd luci-app-wolultra luci-app-eqos samba4 luci-app-samba4)
for addon in "${addons[@]}"; do
	rm -rf -- "package/phx-apps/$addon"
	cp -a "$work/$addon" package/phx-apps/
done
install -D -m 644 "$work/openclash-mihomo.Makefile" package/phx-apps/openclash-mihomo/Makefile
bash "$port/install-sonic.sh" "$work"
install -D -m 644 "$provenance" build_dir/phx-addon-sources.tsv

# Keep legacy cellular URLs in the PHX controller.
python3 - <<'PY'
import json
from pathlib import Path

mm_menu = Path("feeds/luci/protocols/luci-proto-modemmanager/"
               "root/usr/share/luci/menu.d/luci-proto-modemmanager.json")
mm_routes = json.loads(mm_menu.read_text())
if mm_routes.pop("admin/status/modemmanager", None) is not None:
    mm_menu.write_text(json.dumps(mm_routes, indent="\t", ensure_ascii=False) + "\n")
PY
