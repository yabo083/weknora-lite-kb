#!/usr/bin/env python3
"""Merge per-platform release fragments into one release.json.

Each fragment is emitted by scripts/build-weknora-lite-kb.sh and looks like:

    {"version": "...", "minPluginVersion": "...",
     "platforms": {"linux-amd64": {"url": "...", "sha256": "...", "size": 1}}}

The merged manifest keeps the shared version/minPluginVersion and unions the
platforms. With --artifacts DIR every referenced tarball is verified against its
recorded sha256 and size before the manifest is written, so CI cannot publish a
manifest whose hashes drifted from the uploaded files.
"""

import argparse
import hashlib
import json
import os
import re
import sys
import tempfile
from urllib.parse import urlparse

SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


def fail(message):
    print(f"error: {message}", file=sys.stderr)
    sys.exit(1)


def load_fragment(path):
    try:
        with open(path, encoding="utf-8") as handle:
            data = json.load(handle)
    except OSError as exc:
        fail(f"cannot read {path}: {exc}")
    except json.JSONDecodeError as exc:
        fail(f"invalid JSON in {path}: {exc}")

    if not isinstance(data, dict):
        fail(f"{path}: manifest must be a JSON object")
    version = data.get("version")
    if not isinstance(version, str) or not version.strip():
        fail(f"{path}: version must be a non-empty string")
    min_plugin = data.get("minPluginVersion")
    if not isinstance(min_plugin, str) or not min_plugin.strip():
        fail(f"{path}: minPluginVersion must be a non-empty string")
    platforms = data.get("platforms")
    if not isinstance(platforms, dict) or not platforms:
        fail(f"{path}: platforms must be a non-empty object")

    for name, entry in platforms.items():
        if not isinstance(name, str) or not name:
            fail(f"{path}: platform key must be a non-empty string")
        if not isinstance(entry, dict):
            fail(f"{path}: platform {name} must be an object")
        url = entry.get("url")
        sha = entry.get("sha256")
        size = entry.get("size")
        if not isinstance(url, str) or not url:
            fail(f"{path}: platform {name} has no url")
        if not isinstance(sha, str) or not SHA256_RE.match(sha):
            fail(f"{path}: platform {name} sha256 must be 64 lowercase hex characters")
        if not isinstance(size, int) or isinstance(size, bool) or size <= 0:
            fail(f"{path}: platform {name} size must be a positive integer")
    return data


def verify_artifact(artifact_dir, platform, entry):
    name = os.path.basename(urlparse(entry["url"]).path)
    if not name:
        fail(f"platform {platform}: url has no file name")
    path = os.path.join(artifact_dir, name)
    if not os.path.isfile(path):
        fail(f"platform {platform}: missing artifact {path}")
    size = os.path.getsize(path)
    if size != entry["size"]:
        fail(f"platform {platform}: {name} size {size} != manifest {entry['size']}")
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    actual = digest.hexdigest()
    if actual != entry["sha256"]:
        fail(f"platform {platform}: {name} sha256 {actual} != manifest {entry['sha256']}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, help="merged release.json path")
    parser.add_argument(
        "--artifacts",
        help="directory holding the tarballs; verify sha256/size when given",
    )
    parser.add_argument("fragments", nargs="+", help="per-platform manifests")
    args = parser.parse_args()

    merged = {"version": None, "minPluginVersion": None, "platforms": {}}
    for path in args.fragments:
        data = load_fragment(path)
        if merged["version"] is None:
            merged["version"] = data["version"]
            merged["minPluginVersion"] = data["minPluginVersion"]
        else:
            if data["version"] != merged["version"]:
                fail(f"{path}: version {data['version']} != {merged['version']}")
            if data["minPluginVersion"] != merged["minPluginVersion"]:
                fail(f"{path}: minPluginVersion {data['minPluginVersion']} != {merged['minPluginVersion']}")
        for platform, entry in data["platforms"].items():
            if platform in merged["platforms"]:
                fail(f"{path}: duplicate platform {platform}")
            merged["platforms"][platform] = entry

    if args.artifacts:
        for platform, entry in merged["platforms"].items():
            verify_artifact(args.artifacts, platform, entry)

    merged["platforms"] = dict(sorted(merged["platforms"].items()))
    out_dir = os.path.dirname(os.path.abspath(args.out))
    os.makedirs(out_dir, exist_ok=True)
    fd, tmp = tempfile.mkstemp(prefix=".release-", dir=out_dir, text=True)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            json.dump(merged, handle, indent=2)
            handle.write("\n")
        os.replace(tmp, args.out)
    except BaseException:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


if __name__ == "__main__":
    main()
