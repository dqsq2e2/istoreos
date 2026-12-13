#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail

work=$1
port=$(cd -- "$(dirname -- "$0")" && pwd)
kernel=target/linux/generic/hack-6.12
fw4=package/network/config/firewall4
nftables=package/network/utils/nftables
iptables=package/network/utils/iptables
nftnl=package/libs/libnftnl

# iStoreOS ships a different kernel/userspace ABI for BCM masquerading.
rm -f -- "$kernel"/98{2,3}-add-bcm-fullconenat-*.patch \
	"$fw4/patches/999-03-fw4-masq-fullcone.patch" \
	"$nftables/patches/999-11-masq-fullcone-flag.patch" \
	"$iptables/patches/900-bcm-fullconenat.patch" \
	"$nftnl/patches/999-11-masq-fullcone-expr.patch" \
	package/istoreos-files/files/etc/uci-defaults/99_fullcone_nat_fw4

install -m 644 "$work/kernel/"*.patch "$kernel/"
install -m 644 "$work/firewall/firewall4/"*.patch "$fw4/patches/"
install -m 644 "$work/patches/nftables/"*.patch "$nftables/patches/"
install -m 644 "$work/patches/iptables/"*.patch "$iptables/patches/"
install -m 644 "$work/patches/libnftnl/"*.patch "$nftnl/patches/"
if ! grep -q '^PKG_FIXUP:=autoreconf$' "$nftnl/Makefile"; then
	sed -i '/^PKG_INSTALL:=1$/a PKG_FIXUP:=autoreconf' "$nftnl/Makefile"
fi

service="$work/package/network/utils/fullconenat-sonic"
interface="$work/package/emortal/luci-app-fullconenat-sonic"
sed -i 's/@LINUX_6_18 /@LINUX_6_12 /' "$service/Makefile" "$interface/Makefile"
sed -i 's/CONFIG_NF_NAT_FULLCONE=y //' "$service/Makefile"
# The stock iStoreOS zone editor uses one legacy global dropdown.
install -m 644 "$port/sonic-luci-zones.patch" "$interface/patches/001-integrate-firewall-zones.patch"
sed -i '/^init_defaults() {$/a\
	if [ "$(uci -q get "firewall.$1.fullcone")" = 2 ]; then\
		uci set "firewall.$1.fullcone=1" || exit 1\
	fi' "$interface/root/etc/uci-defaults/90-luci-app-fullconenat-sonic"
cp -a "$service" "$interface" package/phx-apps/
