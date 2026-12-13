#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only

import json
import re
import subprocess
import time


BASE = "https://release.66666.host"


def directory(path):
    index = f"{BASE}{path}/.lucky-browse.json?sort=namedirfirst&order=asc&_={time.time_ns()}"
    data = subprocess.check_output([
        "curl", "-fsSL", "--proto", "=https", "--proto-redir", "=https", "--retry", "2",
        "--connect-timeout", "10", "--max-time", "30",
        "-H", "Accept: application/json", "-H", "Cache-Control: no-cache", index,
    ])
    entries = json.loads(data)
    if not isinstance(entries, list):
        raise ValueError(f"Invalid Lucky directory index: {path}")
    return entries


def latest_directory(path, pattern):
    candidates = []
    for entry in directory(path):
        match = re.fullmatch(pattern, entry["name"])
        if entry["is_dir"] and match:
            version, suffix = match.groups()
            suffix = suffix or ""
            parts = tuple(int(part) for part in version.split("."))
            suffix_parts = tuple(
                (1, int(part)) if part.isdigit() else (0, part.lower())
                for part in re.findall(r"\d+|\D+", suffix)
            )
            candidates.append((parts, not suffix, suffix_parts, entry["name"], version))
    if not candidates:
        raise ValueError(f"No matching Lucky release directory: {path}")
    return max(candidates)[-2:]


def main():
    release, _ = latest_directory("", r"v(\d+(?:\.\d+)+)([A-Za-z][0-9A-Za-z._-]*)?")
    flavor, version = latest_directory(f"/{release}", r"(\d+(?:\.\d+)+)(_wanji_docker)")
    path = f"/{release}/{flavor}"
    filenames = {entry["name"] for entry in directory(path) if not entry["is_dir"]}
    asset = f"lucky_{version}_Linux_arm64_wanji_docker.tar.gz"
    if asset not in filenames:
        raise ValueError(f"Lucky release is missing {asset}")
    print(version, f"{BASE}{path}", asset)


if __name__ == "__main__":
    main()
