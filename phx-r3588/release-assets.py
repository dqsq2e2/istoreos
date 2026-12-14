#!/usr/bin/env python3
"""Select the highest numbered ARM64 release, excluding nightly builds."""
import json
import os
import shutil
from pathlib import Path
import re
import subprocess
import sys


def latest(repo, pattern):
    endpoint = f'repos/{repo}/releases?per_page=12'
    if os.environ.get('PHX_RELEASE_METADATA'):
        raw = (Path(os.environ['PHX_RELEASE_METADATA']) / (repo.split('/')[1] + '.json')).read_bytes()
    elif shutil.which('gh') and subprocess.run(['gh', 'auth', 'status'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
        raw = subprocess.check_output(['gh', 'api', endpoint], timeout=120)
    else:
        raw = subprocess.check_output([
            'curl', '-fsSL', '--proto', '=https', '--proto-redir', '=https',
            '--retry', '3', '--retry-all-errors', '--connect-timeout', '15', '--max-time', '120',
            f'https://api.github.com/{endpoint}',
        ])
    releases = [r for r in json.loads(raw) if not r['draft'] and re.fullmatch(r'v[0-9]+(?:\.[0-9]+){2}', r['tag_name'])]
    release = max(releases, key=lambda r: tuple(map(int, r['tag_name'][1:].split('.'))))
    version = release['tag_name'][1:]
    filename = pattern.format(version=version)
    asset = next((a for a in release['assets'] if a['name'] == filename), None)
    if not asset or not re.fullmatch(r'sha256:[0-9a-f]{64}', asset.get('digest') or ''):
        raise ValueError(f'Missing release asset or SHA256 for {repo} {filename}')
    return version, asset['digest'].split(':')[1], filename


work, log = map(Path, sys.argv[1:])
port = Path(__file__).resolve().parent
for name, pattern in [
    ('EasyTier/EasyTier', 'easytier-linux-aarch64-v{version}.zip'),
    ('MetaCubeX/mihomo', 'mihomo-linux-arm64-v{version}.gz'),
]:
    version, digest, archive = latest(name, pattern)
    with log.open('a') as stream:
        print(name, version, digest, archive, sep='\t', file=stream)
    if name.startswith('EasyTier'):
        p = work / 'easytier/Makefile'
        s = p.read_text()
        s = s[:s.index('define Build/Prepare')] + '''define Build/Prepare
\tmkdir -p $(PKG_BUILD_DIR)
\tunzip -o -j $(DL_DIR)/$(PKG_SOURCE) '*/easytier-core' '*/easytier-cli' -d $(PKG_BUILD_DIR)
endef

'''+s[s.index('define Build/Compile'):]
        source = f'PKG_SOURCE:={archive}\nPKG_SOURCE_URL:=https://github.com/{name}/releases/download/v{version}\nPKG_HASH:={digest}\n'
        s = s.replace('include $(INCLUDE_DIR)/package.mk', source + 'include $(INCLUDE_DIR)/package.mk')
        p.write_text(re.sub(r'^PKG_VERSION:=.*', 'PKG_VERSION:=' + version, s, flags=re.M))
        p = work / 'luci-app-easytier/Makefile'
        s = p.read_text().replace('LUCI_DEPENDS:=', 'LUCI_DEPENDS:=+easytier ')
        p.write_text(s.replace('chmod +x /etc/init.d/easytier', '[ -z "$${IPKG_INSTROOT}" ] || exit 0\nchmod +x /etc/init.d/easytier'))
    else:
        template = (port / 'openclash-mihomo.mk').read_text()
        (work / 'openclash-mihomo.Makefile').write_text(template.replace('@VERSION@', version).replace('@SHA256@', digest))
