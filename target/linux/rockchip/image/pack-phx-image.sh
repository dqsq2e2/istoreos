#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail

if [[ $# -ne 6 && $# -ne 7 ]]; then
	echo "Usage: $0 output.img Image board.dtb root.squashfs rkdev-artifacts-dir root-size-MiB" >&2
	exit 2
fi

image=$1
kernel=$2
dtb=$3
root=$4
rkdev_dir=$5
root_mib=$6

[[ $root_mib =~ ^[1-9][0-9]*$ ]]
[[ "$(stat -c '%s' "$root")" -le "$((root_mib * 1024 * 1024))" ]]
[[ "$(head -c 4 "$root")" == hsqs ]]

work=$(mktemp -d)
trap 'rm -f "$work/boot.vfat" "$work/extlinux.conf"; rmdir "$work"' EXIT

# Keep the RKdev recovery partition at the exact LBA, length and name expected
# by the mainline U-Boot. sgdisk assigns a new partition GUID for each build.
boot_start=$((256 * 2048))
boot_mib=64
root_start=$((boot_start + boot_mib * 2048))
overlay_start=$((root_start + root_mib * 2048))
overlay_end=$((overlay_start + 512 * 2048 - 1))
disk_sectors=$((overlay_end + 1 + 2048))

if [[ ${7:-} == sysupgrade ]]; then
	root_uuid=00000000-0000-0000-0000-000000000000
else
(cd "$rkdev_dir" && sha256sum --strict --check SHA256SUMS)
read -r env_offset env_backup recovery_start recovery_end < "$rkdev_dir/offsets"
[[ $env_offset =~ ^[0-9]+$ && $env_backup =~ ^[0-9]+$ && $recovery_start =~ ^[0-9]+$ && $recovery_end =~ ^[0-9]+$ ]]
(( recovery_start >= 65536 && recovery_start <= recovery_end && recovery_end < boot_start ))
rm -f "$image"
truncate -s "$((disk_sectors * 512))" "$image"
sgdisk \
	--new="1:${recovery_start}:${recovery_end}" --change-name=1:PHX_RECOVERY \
	--new="2:${boot_start}:$((root_start - 1))" --typecode=2:0700 --change-name=2:istoreos-boot \
	--new="3:${root_start}:$((overlay_start - 1))" --change-name=3:istoreos-root \
	--new="4:${overlay_start}:${overlay_end}" --change-name=4:istoreos-overlay \
	"$image"

root_uuid=$(sgdisk --info=3 "$image" | awk '/Partition unique GUID/ {print tolower($4)}')
[[ $root_uuid =~ ^[0-9a-f-]{36}$ ]]
fi
cat > "$work/extlinux.conf" <<EOF
default istoreos
timeout 30

label istoreos
    menu label PHX-R3588 iStoreOS
    linux /Image
    fdt /rk3588-phx-r3588.dtb
    append root=PARTUUID=$root_uuid rootfstype=squashfs rootwait ro console=ttyS2,115200n8 consoleblank=0
EOF

truncate -s "$((boot_mib * 1024 * 1024))" "$work/boot.vfat"
mkfs.fat -F 32 -n ISTOREBOOT "$work/boot.vfat"
mmd -i "$work/boot.vfat" ::/extlinux
mcopy -i "$work/boot.vfat" "$work/extlinux.conf" ::/extlinux/extlinux.conf
mcopy -i "$work/boot.vfat" "$kernel" ::/Image
mcopy -i "$work/boot.vfat" "$dtb" ::/rk3588-phx-r3588.dtb

if [[ ${7:-} == sysupgrade ]]; then
    # PHX-SYSTEM-v1 only contains the FAT and SquashFS payloads. No disk header.
    python3 - "$image" "$work/boot.vfat" "$root" <<'PYTHON'
import hashlib, pathlib, struct, sys
out, boot, root = map(pathlib.Path, sys.argv[1:])
b, r = boot.read_bytes(), root.read_bytes()
assert len(b) == 64 << 20 and b.count(b'root=PARTUUID=00000000-0000-0000-0000-000000000000') == 1
assert struct.unpack_from('<Q',r,40)[0] <= len(r) <= 512 << 20
with out.open('wb') as f:
    f.write(struct.pack('<16sQ32s32s',b'PHX-SYSTEM-v1',len(r),hashlib.sha256(b).digest(),hashlib.sha256(r).digest()))
    f.write(b)
    f.write(r)
PYTHON
    exit 0
fi

write_region() {
    dd if="$rkdev_dir/$1" of="$image" bs=4M oflag=seek_bytes seek="$2" conv=notrunc,sparse status=none
}
write_region u-boot-rockchip.bin 32768
write_region environment.bin "$env_offset"
write_region environment-redundant.bin "$env_backup"
write_region recovery.ext4 "$((recovery_start * 512))"
dd if="$work/boot.vfat" of="$image" bs=1M seek="$((boot_start / 2048))" conv=notrunc,sparse status=none
dd if="$root" of="$image" bs=1M seek="$((root_start / 2048))" conv=notrunc,sparse status=none
sgdisk --verify "$image"
