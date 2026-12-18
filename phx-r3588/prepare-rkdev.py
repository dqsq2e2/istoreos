#!/usr/bin/env python3
"""Resolve and verify the latest stable PHX-R3588 v1 eMMC recovery bundle."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import zipfile

REPO = 'dqsq2e2/RKdev-boards'
BUNDLE = re.compile(r'phx-r3588-v1-emmc-[\w.+-]+\.zip', re.I)
LOADER = 'u-boot-rockchip.bin'
CURL = ['curl', '-fsSL', '--proto', '=https', '--proto-redir', '=https',
        '--retry', '4', '--retry-all-errors', '--connect-timeout', '20', '--max-time', '900']


def check(ok, message):
    if not ok:
        raise ValueError(message)


def releases():
    metadata = os.environ.get('PHX_RELEASE_METADATA')
    if metadata and (Path(metadata) / 'RKdev-boards.json').is_file():
        yield from json.loads((Path(metadata) / 'RKdev-boards.json').read_bytes())
        return
    page = 1
    while True:
        url = f'https://api.github.com/repos/{REPO}/releases?per_page=100&page={page}'
        batch = json.loads(subprocess.check_output(CURL + [url]))
        yield from batch
        if len(batch) < 100:
            return
        page += 1


def latest(items):
    candidates = [r for r in items if not r['draft'] and not r['prerelease']
                  and r['published_at'] and r['tag_name'].lower().startswith('phx-r3588-emmc-')
                  and any(BUNDLE.fullmatch(a['name']) for a in r['assets'])]
    check(candidates, f'No stable PHX-R3588 v1 eMMC bundle in {REPO}')
    release = max(candidates, key=lambda r: (r['published_at'], r['id']))
    names = [a['name'] for a in release['assets'] if BUNDLE.fullmatch(a['name'])]
    check(len(names) == 1, f'Ambiguous RKdev bundles in {release["tag_name"]}: {names}')
    return release, names[0]


def sha256(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for chunk in iter(lambda: f.read(4 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def fetch(asset, path):
    def valid(p):
        return (p.is_file() and p.stat().st_size == asset['size']
                and 'sha256:' + sha256(p) == asset['digest'])
    if not valid(path):
        with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
            download = Path(tmp) / 'asset'
            subprocess.run(CURL + ['-o', str(download), asset['browser_download_url']], check=True)
            check(valid(download), f'Invalid size or digest for {asset["name"]}')
            download.replace(path)


def download():
    release, name = latest(releases())
    print(f'RKdev: {release["tag_name"]} / {name}', flush=True)
    assets = {a['name']: a for a in release['assets']}
    dl = Path('dl')
    dl.mkdir(exist_ok=True)
    sums = dl / 'phx-rkdev-SHA256SUMS'
    fetch(assets['SHA256SUMS'], sums)
    lines = sums.read_text().splitlines()
    for key in (name, LOADER):
        digest = assets[key]['digest']
        check(re.fullmatch('sha256:[a-f0-9]{64}', digest or '') and
              f'{digest[7:]}  {key}' in lines, f'RKdev SHA256SUMS mismatch for {key}')
    archive = dl / name
    fetch(assets[name], archive)
    return archive, assets[LOADER], {'tag': release['tag_name'], 'published_at': release['published_at'],
                                    'url': assets[name]['browser_download_url'], 'sha256': assets[name]['digest'][7:]}


def verify_gpt(src, start, end):
    src.seek(512)
    header = src.read(512)
    check(header[:8] == b'EFI PART', 'Missing RKdev GPT')
    table, count, size = struct.unpack_from('<QII', header, 72)
    check(count >= 2 and size == 128, 'Unsupported GPT entry format')
    src.seek(table * 512)
    recovery, system = src.read(size), src.read(size)
    check(recovery[56:].decode('utf-16le').rstrip('\0') == 'PHX_RECOVERY' and
          struct.unpack_from('<QQ', recovery, 32) == (start // 512, end // 512 - 1) and
          struct.unpack_from('<Q', system, 32)[0] == (256 << 20) // 512,
          'RKdev GPT disagrees with the recovery manifest')


def extract(image, manifest, loader, out):
    layout = manifest['layout']
    check(manifest['kind'] == 'recovery-image' and manifest['schema'] == 1 and
          (layout['board_id'], layout['revision'], layout['profile']) == ('phx-r3588', 'v1', 'emmc'),
          'Wrong RKdev board, revision, profile or manifest format')
    info = manifest['image']
    check(image.name == info['name'] and image.stat().st_size == info['bytes'] == layout['capacity']
          and sha256(image) == info['sha256'], 'RKdev image mismatch')
    boot, env, rec = layout['loader'], layout['environment'], layout['recovery']
    start, end = rec['offset'], rec['offset'] + rec['length']
    # Preserve the boot ROM offset and the system boundary used by the iStoreOS GPT.
    check(boot['offset'] == 32768 and boot['format'] == 'rockchip-sd' and
          len(env['offsets']) == 2 and rec['partition'] == 1 and rec['label'] == 'PHX_RECOVERY' and
          start >= 32 << 20 and start % 512 == end % 512 == 0 and
          start < end <= layout['system']['offset'] == 256 << 20, 'Incompatible PHX eMMC layout')
    parts = sorted(manifest['extents'], key=lambda e: e['offset'])
    check([p['kind'] for p in parts] == ['loader', 'environment', 'environment', 'recovery'] and
          [p['offset'] for p in parts] == [boot['offset'], *env['offsets'], start] and
          [p['length'] for p in parts[1:]] == [env['size'], env['size'], rec['length']] and
          parts[0]['length'] <= boot['length'], 'RKdev extents disagree with layout')
    if loader:
        check(parts[0]['length'] == loader['size'] and 'sha256:' + parts[0]['sha256'] == loader['digest'],
              'Embedded U-Boot differs from published binary')
    checksums = []
    names = [LOADER, 'environment.bin', 'environment-redundant.bin', 'recovery.ext4']
    with image.open('rb') as src:
        verify_gpt(src, start, end)
        for part, name, limit in zip(parts, names, [*env['offsets'], start, end]):
            length = part['length']
            check(0 < length <= limit - part['offset'], f'Invalid extent for {name}')
            src.seek(part['offset'])
            h = hashlib.sha256()
            with (out / name).open('wb') as dst:
                while length:
                    data = src.read(min(length, 4 << 20))
                    check(data, f'Truncated {name}')
                    dst.write(data)
                    h.update(data)
                    length -= len(data)
            check(h.hexdigest() == part['sha256'], f'RKdev checksum mismatch for {name}')
            checksums.append(f'{h.hexdigest()}  {name}\n')
            print(f'RKdev verified {name}: {part["length"]} bytes')
    offsets = out / 'offsets'
    offsets.write_text(' '.join(map(str, [*env['offsets'], start // 512, end // 512 - 1])) + '\n')
    checksums.append(f'{sha256(offsets)}  offsets\n')
    (out / 'SHA256SUMS').write_text(''.join(checksums))


def main(local=None):
    if local:
        archive, loader, source = local, None, {'file': local.name}
    else:
        archive, loader, source = download()
    out = Path('staging_dir/image/phx-rkdev')
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=out) as tmp:
        stage = Path(tmp)
        if archive.suffix == '.img':
            image = archive
            manifest = json.loads(image.with_suffix('.json').read_bytes())
        else:
            image = stage / archive.with_suffix('.img').name
            with zipfile.ZipFile(archive) as z:
                check(sorted(z.namelist()) == [image.name, image.with_suffix('.json').name],
                      'Expected one RKdev image and its JSON manifest')
                manifest = json.loads(z.read(image.with_suffix('.json').name))
                with z.open(image.name) as src, image.open('wb') as dst:
                    shutil.copyfileobj(src, dst, 4 << 20)
        extract(image, manifest, loader, stage)
        if local:
            source['sha256'] = manifest['image']['sha256'] if archive == image else sha256(archive)
        (stage / 'phx-rkdev.json').write_text(json.dumps({'source': source, 'manifest': manifest}, indent=2) + '\n')
        for path in stage.iterdir():
            if path != image:
                path.replace(out / path.name)


if __name__ == '__main__':
    try:
        main(*map(Path, sys.argv[1:]))
    except (OSError, KeyError, ValueError, zipfile.BadZipFile, subprocess.CalledProcessError) as e:
        sys.exit(f'RKdev: {e}')
