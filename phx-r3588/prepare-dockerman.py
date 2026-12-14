#!/usr/bin/env python3
"""Prepare the two lisaac packages before OpenWrt resolves package metadata."""
from pathlib import Path
import re
import shutil
import sys

work = Path(sys.argv[1])
app = work / 'luci-app-dockerman'
for package in (app, work / 'luci-lib-docker'):
    path = package / 'Makefile'
    text = re.sub(r'(?m)^(PKG_VERSION\s*:=\s*)v(?=\d)', r'\1', path.read_text())
    if not re.search(r'(?m)^PKG_VERSION\s*:=\s*\d', text):
        raise ValueError(f'Invalid APK version in {path}')
    path.write_text(text)

# The upstream defaults reset dockerd firewall entries and restart the daemon.
shutil.copyfile(Path(__file__).with_name('dockerman.defaults'),
                app / 'root/etc/uci-defaults/luci-app-dockerman')
init = app / 'root/etc/init.d/dockerman'
text = init.read_text()
for name in ('start_service', 'stop_service'):
    anchor = name + '(){\n'
    if text.count(anchor) != 1:
        raise ValueError(f'Unexpected dockerman init script at {name}')
    text = text.replace(anchor, anchor +
        '\t[ "$(uci -q get dockerd.globals.firewall_backend)" != nftables ] || return 0\n'
        '\tconfig_get_bool manage_iptables globals iptables 0\n'
        '\t[ "$manage_iptables" = 1 ] || return 0\n')
init.write_text(text)
init.chmod(0o755)

# Keep QuickStart links and bookmarks working without adding a second menu.
controller = app / 'luasrc/controller/dockerman.lua'
text = controller.read_text()
anchor = 'function index()\n'
if text.count(anchor) != 1:
    raise ValueError('Unexpected Dockerman controller')
controller.write_text(text.replace(anchor, anchor + """	entry({"admin", "docker", "configuration"}, alias("admin", "docker", "config"))
	entry({"admin", "services", "dockerman"}, alias("admin", "docker", "overview"))
	for _, page in ipairs({"overview", "containers", "images", "networks", "volumes", "events", "configuration"}) do
		entry({"admin", "services", "dockerman", page}, alias("admin", "docker", page == "configuration" and "config" or page))
	end
"""))

# Argon gives dynamic-list controls a fixed minimum width on narrow screens.
config = app / 'luasrc/model/cbi/dockerman/configuration.lua'
text = config.read_text()
anchor = 'translate("DockerMan is a simple docker manager client for LuCI"))'
if text.count(anchor) != 1:
    raise ValueError('Unexpected Dockerman configuration form')
config.write_text(text.replace(anchor, anchor + """
m.description = m.description .. [[<style>
@media (max-width: 420px) {
    [id^="cbi-dockerd-"] .cbi-dynlist,
    [id^="cbi-dockerd-"] .cbi-dynlist .add-item,
    [id^="cbi-dockerd-"] .cbi-dynlist .item {
        width: 100% !important;
        min-width: 0 !important;
        max-width: 100% !important;
        box-sizing: border-box;
    }
    [id^="cbi-dockerd-"] .cbi-dynlist .add-item > :first-child,
    [id^="cbi-dockerd-"] .cbi-dynlist .item > span {
        min-width: 0 !important;
        flex: 1 1 0;
        overflow-wrap: anywhere;
    }
}
</style>]]
"""))
