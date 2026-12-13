#!/usr/bin/env bash
set -euo pipefail
port=$(cd "$(dirname "$0")" && pwd)
root=$(realpath "$1")
assets=$root/usr/share/phx-cellular/j46
mkdir -p "$assets/host" "$assets/modem" "$root/usr/libexec"
install -m 644 "$port"/j46/host/* "$assets/host/"
install -m 644 "$port"/j46/modem/* "$assets/modem/"
install -m 755 "$port/j46/restore" "$root/usr/libexec/phx-j46-restore"
# Rebuild the PHX clock module after OpenWrt has prepared the selected kernel.
export STAGING_DIR=$PWD/staging_dir
export PATH=$STAGING_DIR/toolchain-aarch64_generic_gcc-14.3.0_musl/bin:$PATH
k=$PWD/build_dir/target-aarch64_generic_musl/linux-rockchip_armv8/linux-6.12.112
[ -f "$k/Module.symvers" ] || { echo 'Run make target/linux/compile before staging J46' >&2; exit 1; }
build=$PWD/build_dir/phx-j46
mkdir -p "$build"
cp "$port/j46/phx-pcm-bclk.c" "$build/"
echo 'obj-m := phx-pcm-bclk.o' >"$build/Makefile"
make -s -C "$k" CONFIG_DEBUG_INFO_BTF_MODULES= ARCH=arm64 CROSS_COMPILE=aarch64-openwrt-linux-musl- M="$build" modules
install -m644 "$build/phx-pcm-bclk.ko" "$assets/host/phx-agcp-clock.ko"
(cd "$assets" && sha256sum host/* modem/* > SHA256SUMS)
