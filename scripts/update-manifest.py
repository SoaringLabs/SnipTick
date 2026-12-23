#!/usr/bin/env python3
"""Generate and verify the update.json attachment for SnipTick releases."""

import argparse
import hashlib
import json
from pathlib import Path
import plistlib
import re
import struct
from urllib.request import urlopen
from zipfile import BadZipFile, ZipFile


RELEASES_URL = "https://github.com/SoaringLabs/SnipTick/releases/"
MANIFEST_NAME = "update.json"
MAX_MANIFEST_SIZE = 1 << 20
MAX_ZIP_SIZE = 128 << 20


def zip_names(tag):
    if not re.fullmatch(r"v(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", tag):
        raise ValueError(f"Expected a stable tag such as v1.2.3, got {tag!r}")
    targets = ("arm64", "amd64") if tuple(map(int, tag[1:].split("."))) >= (0, 6, 1) else ("universal",)
    return {f"SnipTick-{tag}-macos-{arch}.zip" for arch in targets}


def check_names(tag, names):
    expected = zip_names(tag)
    if sorted(names) != sorted(expected):
        raise ValueError(f"Expected exactly these updater ZIPs: {sorted(expected)}")


def check_bundle(archive, tag):
    with ZipFile(archive) as bundle:
        info = plistlib.loads(bundle.read("SnipTick.app/Contents/Info.plist"))
        if info["CFBundleShortVersionString"] != tag[1:]:
            raise ValueError(f"Wrong bundle version in {archive}")
        if archive.name.endswith("-universal.zip"):
            return
        # 64-bit little-endian Mach-O magic and CPU type. Reject fat or swapped packages.
        cpu = 0x0100000C if archive.name.endswith("-arm64.zip") else 0x01000007
        with bundle.open("SnipTick.app/Contents/MacOS/SnipTick") as binary:
            if binary.read(8) != struct.pack("<II", 0xFEEDFACF, cpu):
                raise ValueError(f"Wrong executable architecture in {archive}")


def fingerprint(stream, limit):
    size = 0
    digest = hashlib.sha256()
    while chunk := stream.read(min(1 << 20, limit - size + 1)):
        size += len(chunk)
        if size > limit:
            raise ValueError(f"ZIP exceeds the expected maximum of {limit} bytes")
        digest.update(chunk)
    return size, f"sha256:{digest.hexdigest()}"


def generate(args):
    check_names(args.tag, [archive.name for archive in args.zips])
    body = args.notes.read_bytes().decode("utf-8")
    for language in ("en", "zh-Hans"):
        opening = f"<!-- sniptick-release-notes:{language} -->"
        _, found, rest = body.partition(opening)
        notes, closing, _ = rest.partition("<!-- sniptick-release-notes:end -->")
        if not found or not closing or not notes.strip():
            raise ValueError(f"Missing {language} release notes from the release body template")
    if re.search(r"\{\{[A-Z0-9_]+\}\}", body):
        raise ValueError("Fill all release body placeholders before generating the manifest")

    assets = []
    for archive in sorted(args.zips, key=lambda path: path.name):
        check_bundle(archive, args.tag)
        with archive.open("rb") as stream:
            size, digest = fingerprint(stream, MAX_ZIP_SIZE)
        assets.append({"name": archive.name, "size": size, "digest": digest})

    manifest = {"tag_name": args.tag, "body": body, "assets": assets}
    payload = (json.dumps(manifest, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    if len(payload) > MAX_MANIFEST_SIZE:
        raise ValueError(f"{MANIFEST_NAME} exceeds {MAX_MANIFEST_SIZE} bytes")
    output = args.output_dir / MANIFEST_NAME
    output.write_bytes(payload)
    print(output)


def verify(args):
    with args.manifest.open("rb") as stream:
        expected = stream.read(MAX_MANIFEST_SIZE + 1)
    if len(expected) > MAX_MANIFEST_SIZE:
        raise ValueError(f"{MANIFEST_NAME} exceeds {MAX_MANIFEST_SIZE} bytes")
    manifest = json.loads(expected)
    tag = manifest["tag_name"]
    assets = manifest["assets"]
    check_names(tag, [asset["name"] for asset in assets])

    with urlopen(f"{RELEASES_URL}latest/download/{MANIFEST_NAME}", timeout=30) as response:
        if response.read(len(expected) + 1) != expected:
            raise ValueError(f"The public {MANIFEST_NAME} does not match the local manifest for {tag}")

    for asset in assets:
        name, limit = asset["name"], asset["size"]
        if not 0 < limit <= MAX_ZIP_SIZE:
            raise ValueError(f"Invalid updater ZIP in the manifest: {name}")
        with urlopen(f"{RELEASES_URL}download/{tag}/{name}", timeout=30) as response:
            size, digest = fingerprint(response, limit)
        if size != limit or digest != asset["digest"]:
            raise ValueError(f"The public {name} does not match its size and SHA-256 in {MANIFEST_NAME}")
    print(f"Verified public {MANIFEST_NAME} and {len(assets)} updater ZIP(s) for {tag}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(required=True)
    generator = commands.add_parser("generate", help="Generate update.json before publishing")
    generator.add_argument("tag")
    generator.add_argument("notes", type=Path, help="Final Markdown body for the GitHub Release")
    generator.add_argument("zips", nargs="+", type=Path, help="Final notarized updater ZIPs")
    generator.add_argument("--output-dir", required=True, type=Path)
    generator.set_defaults(run=generate)
    verifier = commands.add_parser("verify", help="Verify the public update.json and ZIPs after publishing")
    verifier.add_argument("manifest", type=Path, help="The locally generated update.json")
    verifier.set_defaults(run=verify)
    args = parser.parse_args()
    try:
        args.run(args)
    except (BadZipFile, OSError, ValueError, KeyError, TypeError) as exc:
        parser.exit(1, f"update-manifest: {exc}\n")


if __name__ == "__main__":
    main()
