PHX_RKDEV ?= $(TOPDIR)/staging_dir/image/phx-rkdev

define Build/phx-gpt
	./pack-phx-image.sh "$@" "$(IMAGE_KERNEL)" "$(KDIR)/image-rk3588-phx-r3588.dtb" \
		"$(IMAGE_ROOTFS)" "$(PHX_RKDEV)" "$(CONFIG_TARGET_ROOTFS_PARTSIZE)"
endef

define Build/phx-sysupgrade
	./pack-phx-image.sh "$@" "$(IMAGE_KERNEL)" "$(KDIR)/image-rk3588-phx-r3588.dtb" \
		"$(IMAGE_ROOTFS)" - "$(CONFIG_TARGET_ROOTFS_PARTSIZE)" sysupgrade
	echo $(call metadata_json) | fwtool -I - "$@"
endef
