#!/bin/sh
# SPDX-License-Identifier: GPL-2.0-only

phx_fm650_uses_ncm() {
	[ "$(uci -q get network.wwan.proto)" = ncm ] &&
		[ "$(uci -q get network.wwan.device)" = /dev/phx-fm650-at ]
}

phx_fm650_usb_path() {
	case "$1" in
		/sys/devices/platform/fc880000.usb/usb*/*-1/*-1.4|\
		/sys/devices/platform/fc880000.usb/usb*/*-1/*-1.4:*|\
		/sys/devices/platform/fc880000.usb/usb*/*-1/*-1.4/*) return 0 ;;
		*) return 1 ;;
	esac
}
