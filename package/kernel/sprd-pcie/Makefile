# SPDX-License-Identifier: GPL-2.0-only
include $(TOPDIR)/rules.mk
include $(INCLUDE_DIR)/kernel.mk

PKG_NAME:=sprd-pcie
PKG_VERSION:=1.1.9
PKG_RELEASE:=1
PKG_SOURCE_VERSION:=baf67713fa782a3adff2afe7b75493114b8760cc
PKG_SOURCE:=sprd-pcie-$(PKG_VERSION)-$(PKG_SOURCE_VERSION).tar.gz
PKG_SOURCE_URL:=https://codeload.github.com/zekica/openwrt-sprd-pcie/tar.gz/$(PKG_SOURCE_VERSION)?
PKG_HASH:=2af30654cc1279a22c6030ac9a484f38530f6ded94e5f389af2416f0f8f17b64
PKG_BUILD_DIR:=$(KERNEL_BUILD_DIR)/openwrt-sprd-pcie-$(PKG_SOURCE_VERSION)
PKG_LICENSE:=GPL-2.0-only

include $(INCLUDE_DIR)/package.mk

SPRD_SOURCE:=$(PKG_BUILD_DIR)/kernel/sprd-pcie/src

define KernelPackage/sprd-pcie
  SUBMENU:=Network Devices
  TITLE:=Spreadtrum PCIe modem host driver
  DEPENDS:=@PCI_SUPPORT
  FILES:=$(SPRD_SOURCE)/sprd_pcie.ko
  AUTOLOAD:=$(call AutoProbe,sprd_pcie)
endef

define Build/Compile
	+$(KERNEL_MAKE) M="$(SPRD_SOURCE)" modules
endef

$(eval $(call KernelPackage,sprd-pcie))
