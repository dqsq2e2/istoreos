# PHX-R3588 · iStoreOS 25.12

Run `bash phx-r3588/build.sh` in a clean Linux checkout with the OpenWrt prerequisites, gdisk, mtools, dosfstools, Node.js 22 and Go 1.25.14. See [online builds](https://github.com/dqsq2e2/istoreos-build). Each build updates feeds, fetches the default branch of each external plugin, and resolves the ARM64 releases for EasyTier, Mihomo and Lucky. The release includes the resulting revisions and digests in `phx-addon-sources.tsv` and `feeds.buildinfo`.

* `*-emmc.img.gz` is the destructive initial installation image. Each build selects the most recently published stable `phx-r3588-emmc-*` [RKdev release](https://github.com/dqsq2e2/RKdev-boards/releases) with a `phx-r3588-v1-emmc-*.zip` asset. It checks GitHub digests, `SHA256SUMS`, the image manifest, U-Boot, both environment copies and recovery. Incompatible layouts or checksum failures stop the build. `phx-rkdev.json` records the selected release and manifest.
* `*-sysupgrade.bin` is for the LuCI firmware upload page. Check SHA256SUMS before upload. It carries the boot FAT and SquashFS, with fwtool metadata and payload checksums. Checksums do not authenticate the publisher.
* Both RKdev and plain GPT installations need the three unique eMMC partitions `istoreos-boot` (at least 64 MiB), `istoreos-root` (large enough for the new system) and `istoreos-overlay`. Root must boot by PARTUUID. The upgrader preserves the partition table, existing root GUID, bootloader, environment, recovery and unrelated partitions. Do not use full-disk images for upgrades. Versions predating this handler need a compatibility update first.
* Keeping settings retains the overlay and removes matching legacy PHX hotfixes. Clearing settings resets the overlay. Back up settings first. There is no A/B rollback. Do not interrupt power.
* Includes FM650 management and voice, EasyTier, zTC1Control, per-device DHCPv4 gateway and DNS settings (Network → 指定网关), and TingReader with Chinese translations. TingReader is disabled initially. Its LuCI program manager installs the backend on demand.

## Network defaults

LAN uses eth1 and 192.168.1.1, WAN and WAN6 use eth0. The initial 5 GHz SSID is `istoreos` with WPA2 key `12345678`. Change this public default and set a private administrator password before deployment. Keeping settings retains the existing network configuration. SIM 1 corresponds to internal slot 2 and SIM 2 to slot 1. Per-card data remains attached to the same physical SIM position.
