#!/usr/bin/env bash
set -euo pipefail
port=$(cd "$(dirname "$0")" && pwd)
root=$(realpath "$1")
assets=$root/usr/share/phx-cellular/j46
mkdir -p "$assets/host" "$assets/modem" "$root/usr/libexec"
install -m 644 "$port"/j46/host/* "$assets/host/"
install -m 644 "$port"/j46/modem/* "$assets/modem/"
# Rebuild the PHX clock module after OpenWrt has prepared the selected kernel.
export STAGING_DIR=$PWD/staging_dir
compilers=("$STAGING_DIR"/toolchain-aarch64_generic_gcc-*_musl/bin/aarch64-openwrt-linux-musl-gcc)
(( ${#compilers[@]} == 1 )) && [ -x "${compilers[0]}" ] || { echo 'Cannot locate unique aarch64 musl toolchain' >&2; exit 1; }
export PATH="${compilers[0]%/*}:$PATH"
symvers=("$PWD"/build_dir/target-aarch64_generic_musl/linux-rockchip_armv8/linux-*/Module.symvers)
(( ${#symvers[@]} == 1 )) && [ -f "${symvers[0]}" ] || { echo 'Run make target/linux/compile before staging J46' >&2; exit 1; }
k=${symvers[0]%/Module.symvers}
[ -f "$k/include/config/kernel.release" ] || { echo "Missing kernel.release in $k" >&2; exit 1; }
krel=$(cat "$k/include/config/kernel.release")
[[ $krel =~ ^6\.12(\.[0-9]+)?([-.][A-Za-z0-9._-]+)?$ ]] || { echo "Unexpected kernel release: $krel" >&2; exit 1; }
sed "s|@KERNEL_RELEASE@|$krel|g" "$port/j46/restore" >"$root/usr/libexec/phx-j46-restore"
chmod 755 "$root/usr/libexec/phx-j46-restore"
grep -Fq "[ \"\$(uname -r)\" = \"$krel\" ]" "$root/usr/libexec/phx-j46-restore"
build=$PWD/build_dir/phx-j46
rm -rf -- "$build"
mkdir -p "$build"
cp "$port/j46/phx-pcm-bclk.c" "$build/"
echo 'obj-m := phx-pcm-bclk.o' >"$build/Makefile"
make -s -C "$k" CONFIG_DEBUG_INFO_BTF_MODULES= ARCH=arm64 CROSS_COMPILE=aarch64-openwrt-linux-musl- M="$build" modules
install -m644 "$build/phx-pcm-bclk.ko" "$assets/host/phx-agcp-clock.ko"
(cd "$assets" && sha256sum host/* modem/* > SHA256SUMS)
