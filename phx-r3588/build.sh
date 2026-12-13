#!/usr/bin/env bash
# Run in a clean checkout. Feed and application versions are recorded for each release.
set -euo pipefail
cd "$(dirname "$0")/.."
port=$PWD/phx-r3588
jobs=${JOBS:-$(nproc)}
mkdir -p dl build_dir staging_dir/image/phx-rkdev files/lib/firmware/brcm
if [[ ${REFRESH_PLUGINS:-false} == true ]]; then
    cp feeds.conf.default feeds.conf
    ./scripts/feeds update -a
    python3 "$port/refresh-plugins.py"
    cp build_dir/phx-refresh/results.tsv "$port/plugins.lock"
    while read -r feed rev branch; do
        [[ $feed != feeds/* ]] || git -C "$feed" checkout --detach "$rev"
    done < "$port/plugins.lock"
    ./scripts/feeds update -i -a
else
    awk 'NR==FNR {rev[$1]=$2;next} $1=="src-git" {sub(/;.*/,"",$3);print $1,$2,$3"^"rev["feeds/"$2]}' "$port/plugins.lock" feeds.conf.default > feeds.conf
    ./scripts/feeds update -a
fi
while read -r feed rev branch; do
    [[ $feed != feeds/* ]] || test "$(git -C "$feed" rev-parse HEAD)" = "$rev"
done < "$port/plugins.lock"
./scripts/feeds install -a
rm -f package/feeds/luci/luci-app-weechat
zip=phx-r3588-v1-emmc-11.27-r2.zip
curl -fLsS --retry 4 --retry-all-errors -o "build_dir/$zip" "https://github.com/dqsq2e2/RKdev-boards/releases/download/phx-r3588-emmc-2026-v11.27-r2/$zip"
echo "0fd2cdba616c50bfb8b7d3f4b0702d3b3f2972b4aafb5a74297255abe8c8517f  build_dir/$zip" | sha256sum -c -
img=build_dir/phx-rkdev.img
unzip -p "build_dir/$zip" '*.img' > "$img"
echo "ac525b925c8fd3898f822df2359f04f5180317b80a9d01506cea391fba197526  $img" | sha256sum -c -
extract_extent() {
    dd if="$img" of="staging_dir/image/phx-rkdev/$3" bs=4M iflag=skip_bytes,count_bytes skip="$1" count="$2" status=none
}
extract_extent 32768 10011136 u-boot-rockchip.bin
extract_extent 16777216 131072 environment.bin
extract_extent 33554432 234863616 recovery.ext4
install -m644 "$port"/brcm/* files/lib/firmware/brcm/
bash "$port/install-istore-packages.sh"
bash "$port/install-upgrade.sh" files
touch package/kernel/linux/Makefile
cp "$port/build.config" .config
make defconfig
for pkg in luci-app-tingreader luci-i18n-tingreader-zh-cn luci-app-easytier luci-app-ztc1control luci-app-modem kmod-sprd-pcie; do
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
cp "$out"/*phx_phx-r3588*{emmc.img.gz,sysupgrade.bin,.manifest} "$out"/*.buildinfo "$out/profiles.json" "$port/plugins.lock" build_dir/phx-addon-sources.tsv release/
staging_dir/host/bin/fwtool -i release/metadata.json release/*sysupgrade.bin
grep -F phx,phx-r3588 release/metadata.json
grep -E '^luci-app-tingreader - ' release/*.manifest
gzip -t release/*.img.gz
PHX_IMAGE=$(realpath release/*sysupgrade.bin) go test -v "$port"/sysupgrade/*.go
(cd release && sha256sum * > SHA256SUMS && sha256sum -c SHA256SUMS)
