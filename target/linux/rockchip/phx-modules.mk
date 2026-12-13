define KernelPackage/phx-audio
  SUBMENU:=$(SOUND_MENU)
  TITLE:=PHX-R3588 onboard audio
  DEPENDS:=@TARGET_rockchip +kmod-sound-soc-core +kmod-regmap-i2c
  KCONFIG:= \
	CONFIG_SND_SOC_ROCKCHIP=y \
	CONFIG_SND_SOC_ROCKCHIP_I2S=m \
	CONFIG_SND_SOC_ROCKCHIP_PDM=n \
	CONFIG_SND_SOC_ROCKCHIP_SPDIF=n \
	CONFIG_SND_SOC_ROCKCHIP_MAX98090=n \
	CONFIG_SND_SOC_ROCKCHIP_RT5645=n \
	CONFIG_SND_SOC_RK3288_HDMI_ANALOG=n \
	CONFIG_SND_SOC_RK3399_GRU_SOUND=n \
	CONFIG_SND_SIMPLE_CARD=m \
	CONFIG_SND_SOC_ROCKCHIP_I2S_TDM=m \
	CONFIG_SND_SOC_PHX_MODEM_PCM=m \
	CONFIG_SND_SOC_RT5640=m \
	CONFIG_SND_SOC_HDMI_CODEC=m
  FILES:= \
	$(LINUX_DIR)/sound/soc/generic/snd-soc-simple-card-utils.ko \
	$(LINUX_DIR)/sound/soc/generic/snd-soc-simple-card.ko \
	$(LINUX_DIR)/sound/soc/rockchip/snd-soc-rockchip-i2s.ko \
	$(LINUX_DIR)/sound/soc/rockchip/snd-soc-rockchip-i2s-tdm.ko \
	$(LINUX_DIR)/sound/soc/codecs/snd-soc-phx-modem-pcm.ko \
	$(LINUX_DIR)/sound/soc/codecs/snd-soc-rl6231.ko \
	$(LINUX_DIR)/sound/soc/codecs/snd-soc-rt5640.ko \
	$(LINUX_DIR)/sound/soc/codecs/snd-soc-hdmi-codec.ko
  AUTOLOAD:=$(call AutoProbe,snd-soc-hdmi-codec snd-soc-phx-modem-pcm \
	snd-soc-rockchip-i2s snd-soc-rockchip-i2s-tdm snd-soc-rt5640 snd-soc-simple-card)
endef
$(eval $(call KernelPackage,phx-audio))

define KernelPackage/bluetooth-phx-uart
  SUBMENU:=$(BLUETOOTH_MENU)
  TITLE:=PHX-R3588 Broadcom UART Bluetooth
  DEPENDS:=@TARGET_rockchip +kmod-bluetooth
  KCONFIG:= \
	CONFIG_BT_HCIUART=m \
	CONFIG_BT_HCIUART_SERDEV=y \
	CONFIG_BT_HCIUART_H4=y \
	CONFIG_BT_HCIUART_BCM=y \
	CONFIG_BT_HCIUART_INTEL=n \
	CONFIG_BT_HCIUART_NOKIA=n \
	CONFIG_SERIAL_DEV_BUS=y \
	CONFIG_SERIAL_DEV_CTRL_TTYPORT=y
  FILES:= \
	$(LINUX_DIR)/drivers/bluetooth/btbcm.ko \
	$(LINUX_DIR)/drivers/bluetooth/hci_uart.ko
  AUTOLOAD:=$(call AutoProbe,hci_uart)
endef
$(eval $(call KernelPackage,bluetooth-phx-uart))

define KernelPackage/can-phx
  SUBMENU:=$(CAN_MENU)
  TITLE:=PHX-R3588 Rockchip CAN FD
  DEPENDS:=@TARGET_rockchip +kmod-can +kmod-can-raw
  KCONFIG:=CONFIG_CAN_ROCKCHIP_CANFD=m CONFIG_CAN_RX_OFFLOAD=y
  FILES:=$(LINUX_DIR)/drivers/net/can/rockchip/rockchip_canfd.ko
  AUTOLOAD:=$(call AutoProbe,rockchip_canfd)
endef
$(eval $(call KernelPackage,can-phx))
