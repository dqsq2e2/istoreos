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
interface="$work/package/viking/luci-app-fullconenat-sonic"
sed -i 's/@LINUX_6_18 /@LINUX_6_12 /' "$service/Makefile" "$interface/Makefile"
grep -q '@LINUX_6_12 ' "$service/Makefile"
grep -q '@LINUX_6_12 ' "$interface/Makefile"
sed -i 's/CONFIG_NF_NAT_FULLCONE=y //' "$service/Makefile"
! grep -q 'CONFIG_NF_NAT_FULLCONE' "$service/Makefile"
# The stock iStoreOS zone editor uses one legacy global dropdown.
install -m 644 "$port/sonic-luci-zones.patch" "$interface/patches/001-integrate-firewall-zones.patch"
# Legacy iStoreOS sets firewall.@defaults[0].fullcone='2' (BCM High Performing Mode).
python3 - "$service/files/90-fullconenat-sonic" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
text = path.read_text()
anchor = '\tif [ -z "$enabled" ]; then\n'
if text.count(anchor) != 1:
    raise SystemExit(f'Unexpected SONiC defaults script: {path}')
migration = (
    '\tif [ "$type" = defaults ] && [ "$enabled" = 2 ]; then\n'
    '\t\tedit set "firewall.$sid.fullcone=1"\n'
    '\tfi\n'
)
path.write_text(text.replace(anchor, migration + anchor, 1))
PY
rm -rf -- package/phx-apps/fullconenat-sonic package/phx-apps/luci-app-fullconenat-sonic
cp -a "$service" "$interface" package/phx-apps/
