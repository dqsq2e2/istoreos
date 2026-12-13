define Device/phx_phx-r3588
  $(Device/rk3588)
  DEVICE_VENDOR := PHX
  DEVICE_MODEL := PHX-R3588
  DEVICE_DTS_DIR := ../dts
  DEVICE_DTS := rk3588/rk3588-phx-r3588
  KERNEL := kernel-bin
  IMAGES := emmc.img.gz sysupgrade.bin
  IMAGE/sysupgrade.bin := phx-sysupgrade
  IMAGE/emmc.img.gz := phx-gpt | gzip
  SUPPORTED_DEVICES := phx,phx-r3588
  DEVICE_PACKAGES := kmod-r8169 kmod-nvme kmod-ata-ahci-platform \
	kmod-usb-storage-uas kmod-iio-rockchip-saradc kmod-phx-audio \
	kmod-rockchip-hdmirx kmod-drm-rockchip kmod-video-core \
	kmod-brcmfmac kmod-bluetooth kmod-bluetooth-phx-uart \
	kmod-usb-serial-option kmod-usb-net-cdc-ncm kmod-usb-net-cdc-ether \
	kmod-usb-net-cdc-mbim kmod-usb-net-rndis kmod-sprd-pcie kmod-can-phx \
	kmod-fs-ext4 kmod-fs-vfat kmod-hid-generic kmod-usb-hid kmod-hwmon-gpiofan \
	kmod-rga3 kmod-rk_vcodec kmod-rknpu kmod-rkgpu-bifrost-csf-coex \
	dkml luci-app-cpufreq lcdsimple luci-app-quickstart
endef
TARGET_DEVICES += phx_phx-r3588
