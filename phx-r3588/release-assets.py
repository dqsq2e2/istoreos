#!/usr/bin/env python3
import re,sys
from pathlib import Path
work,log=map(Path,sys.argv[1:]);port=Path(__file__).resolve().parent
for name,version,digest,archive in [
 ('EasyTier/EasyTier','2.7.1','7f4d78aefe7437d7f213089ac7184988665e9c4d1ff163b8ad08637c1c88bb0a','easytier-linux-aarch64-v2.7.1.zip'),
 ('MetaCubeX/mihomo','1.19.35','c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94','mihomo-linux-arm64-v1.19.35.gz')]:
 with log.open('a') as f:print(name,version,digest,archive,sep='\t',file=f)
 if name.startswith('EasyTier'):
  p=work/'easytier/Makefile';s=p.read_text();s=s[:s.index('define Build/Prepare')]+'''define Build/Prepare
\tmkdir -p $(PKG_BUILD_DIR)
\tunzip -o -j $(DL_DIR)/$(PKG_SOURCE) '*/easytier-core' '*/easytier-cli' -d $(PKG_BUILD_DIR)
endef

'''+s[s.index('define Build/Compile'):];s=s.replace('include $(INCLUDE_DIR)/package.mk',f'PKG_SOURCE:={archive}\nPKG_SOURCE_URL:=https://github.com/{name}/releases/download/v{version}\nPKG_HASH:={digest}\ninclude $(INCLUDE_DIR)/package.mk');s=re.sub(r'^PKG_VERSION:=.*','PKG_VERSION:='+version,s,flags=re.M);p.write_text(s)
  p=work/'luci-app-easytier/Makefile';s=p.read_text().replace('LUCI_DEPENDS:=','LUCI_DEPENDS:=+easytier ');s=s.replace('chmod +x /etc/init.d/easytier','[ -z "$${IPKG_INSTROOT}" ] || exit 0\nchmod +x /etc/init.d/easytier');p.write_text(s)
 else:
  s=(port/'openclash-mihomo.mk').read_text();s=re.sub(r'^PKG_VERSION:=.*','PKG_VERSION:='+version,s,flags=re.M);s=re.sub(r'^PKG_HASH:=.*','PKG_HASH:='+digest,s,flags=re.M);(work/'openclash-mihomo.Makefile').write_text(s)
