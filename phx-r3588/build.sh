#!/usr/bin/env bash
# Run in a clean checkout. Feed and application versions are recorded for each release.
set -euo pipefail
cd "$(dirname "$0")/.."
port=$PWD/phx-r3588
jobs=${JOBS:-$(nproc)}
mkdir -p dl build_dir staging_dir/image/phx-rkdev files/lib/firmware/brcm
cp feeds.conf.default feeds.conf
./scripts/feeds update -a
./scripts/feeds install -a
rm -f package/feeds/luci/luci-app-weechat
# The original RKdev 11.27-r2 release was retired. Build #12 contains
# identical boot and recovery regions. Cache the verified carrier in dl/.
carrier=istoreos-rockchip-armv8-phx_phx-r3588-squashfs-emmc.img.gz
archive=dl/phx-r3588-12-$carrier
digest=6d099bb4ee2463b1a827804b756bf46dfafc752970562875585789d9df53c4a5
if ! echo "$digest  $archive" | sha256sum --check --status 2>/dev/null; then
    url="https://github.com/dqsq2e2/istoreos-build/releases/download/phx-r3588-12/$carrier"
    echo "Fetching RKdev 11.27-r2 from $url"
    curl -fLsS --retry 4 --retry-all-errors --connect-timeout 20 --max-time 900 -o "$archive.part" "$url"
    echo "$digest  $archive.part" | sha256sum --check
    mv "$archive.part" "$archive"
fi
img=build_dir/phx-rkdev.img
gzip -dc "$archive" > "$img"
extract_extent() {
    dd if="$img" of="staging_dir/image/phx-rkdev/$3" bs=4M iflag=skip_bytes,count_bytes skip="$1" count="$2" status=none
}
extract_extent 32768 10011136 u-boot-rockchip.bin
extract_extent 16777216 131072 environment.bin
extract_extent 33554432 234863616 recovery.ext4
rm -f "$img"
install -m644 "$port"/brcm/* files/lib/firmware/brcm/
bash "$port/install-istore-packages.sh"
bash "$port/install-upgrade.sh" files
touch package/kernel/linux/Makefile
cp "$port/build.config" .config
make defconfig
for pkg in luci-app-dockerman luci-i18n-dockerman-zh-cn luci-lib-docker luci-app-tingreader luci-i18n-tingreader-zh-cn luci-app-easytier luci-app-ztc1control luci-app-device-gateway flock luci-app-modem kmod-sprd-pcie; do
    grep -Fx "CONFIG_PACKAGE_$pkg=y" .config
done
make -j8 download || make -j1 download V=s
# The target/linux/compile shortcut skips tools and GCC on a clean runner.
make -j"$jobs" prepare || make -j1 prepare V=s
make -j"$jobs" target/linux/compile || make -j1 target/linux/compile V=s
bash "$port/install-j46.sh" files
make -j"$jobs" || make -j1 V=s
out=bin/targets/rockchip/armv8
mkdir -p release
cp "$out"/*phx_phx-r3588*{emmc.img.gz,sysupgrade.bin,.manifest} "$out"/*.buildinfo "$out/profiles.json" build_dir/phx-addon-sources.tsv release/
image=$(realpath release/*sysupgrade.bin)
staging_dir/host/bin/fwtool -i release/metadata.json "$image"
grep -F phx,phx-r3588 release/metadata.json
for pkg in luci-app-tingreader luci-app-device-gateway flock; do
    grep -F "${pkg} - " release/*.manifest
done
gzip -t release/*.img.gz
PHX_IMAGE=$image go test -v "$port"/sysupgrade/*.go
# PHX-SYSTEM-v1 stores SquashFS after the 88-byte header and 64 MiB boot image.
root_offset=$((88 + 64 * 1024 * 1024))
unsquashfs -offset "$root_offset" -cat "$image" usr/share/luci/menu.d/luci-proto-modemmanager.json |
    python3 -c 'import json, sys; sys.exit("Duplicate cellular menu: admin/status/modemmanager" if "admin/status/modemmanager" in json.load(sys.stdin) else 0)'
unsquashfs -offset "$root_offset" -cat "$image" usr/lib/lua/luci/controller/modem.lua |
    grep -F 'entry({"admin", "status", "modemmanager"}, alias("admin", "cellular", "overview"))'
unsquashfs -offset "$root_offset" -cat "$image" etc/board.d/02_network |
    grep -F 'ucidef_set_interface "lan" device "eth1" protocol "static" ipaddr "192.168.1.1"'
for file in usr/libexec/device-gateway-sync etc/init.d/device-gateway www/luci-static/resources/view/device-gateway/rules.js usr/bin/util-linux-flock; do
    unsquashfs -offset "$root_offset" -cat "$image" "$file" > "build_dir/${file##*/}"
    test -s "build_dir/${file##*/}"
done
for file in usr/lib/lua/luci/controller/dockerman.lua usr/lib/lua/luci/docker.lua usr/lib/lua/luci/i18n/dockerman.zh-cn.lmo; do
    unsquashfs -offset "$root_offset" -cat "$image" "$file" > "build_dir/${file##*/}"
    test -s "build_dir/${file##*/}"
done
if unsquashfs -offset "$root_offset" -cat "$image" usr/share/luci/menu.d/luci-app-dockerman.json 2>/dev/null | grep -F 'admin/docker/overview'; then
    echo 'Conflicting Docker menus in image' >&2
    exit 1
fi
(cd release && sha256sum * > SHA256SUMS && sha256sum -c SHA256SUMS)
