#!/usr/bin/env python3
"""Cross-build SnipTick for Windows. No changes to the checkout or the registry."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import struct
import subprocess
from tempfile import TemporaryDirectory
from urllib.request import urlopen
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


ROOT = Path(__file__).resolve().parents[1]
SCRIPTS = ROOT / "scripts"
PLATFORMS = {"x64": ("amd64", 0x8664), "arm64": ("arm64", 0xAA64)}
PACKAGES = {
    "onnx.zip": (
        "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/1.22.0/microsoft.ml.onnxruntime.1.22.0.nupkg",
        "d571e63a2329baacb713f441e65ad75284de354db6e1ac435fe4bebbb417986a",
    ),
    "ocr.zip": (
        "https://files.pythonhosted.org/packages/ba/12/1e5497183bdbe782dbb91bad1d0d2297dba4d2831b2652657f7517bfc6df/rapidocr_onnxruntime-1.4.4-py3-none-any.whl",
        "971d7d5f223a7a808662229df1ef69893809d8457d834e6373d3854bc1782cbf",
    ),
}
MODELS = ["ch_PP-OCRv4_det_infer.onnx", "ch_PP-OCRv4_rec_infer.onnx"]
RUNTIME = ["onnxruntime.dll", "onnxruntime_providers_shared.dll"]


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def dependencies(cache):
    cache.mkdir(parents=True, exist_ok=True)
    for filename, (url, expected) in PACKAGES.items():
        target = cache / filename
        if target.exists() and digest(target) == expected:
            continue
        print(f"Fetching {filename}", flush=True)
        with TemporaryDirectory(dir=cache) as temp:
            part = Path(temp) / filename
            with urlopen(url, timeout=120) as response, part.open("wb") as out:
                shutil.copyfileobj(response, out)
            if digest(part) != expected:
                raise ValueError(f"Unexpected SHA-256 for {url}")
            part.replace(target)


def check_pe(path, arch, application=False):
    data = path.read_bytes()
    offset = struct.unpack_from("<I", data, 60)[0]
    signature, machine, sections = struct.unpack_from("<4sHH", data, offset)
    if data[:2] != b"MZ" or signature != b"PE\0\0" or machine != PLATFORMS[arch][1]:
        raise ValueError(f"Wrong CPU in {path}")
    if not application:
        return
    optional = offset + 24
    subsystem = struct.unpack_from("<H", data, optional + 68)[0]
    if subsystem != 2 or struct.unpack_from("<H", data, optional)[0] != 0x20B:
        raise ValueError("Expected PE32+ with Windows GUI subsystem")
    first = optional + struct.unpack_from("<H", data, offset + 20)[0]
    found = False
    for section in range(first, first + sections * 40, 40):
        if data[section:section + 8].rstrip(b"\0") != b".rsrc":
            continue
        size, start = struct.unpack_from("<II", data, section + 16)
        directory = data[start:start + size]
        count = sum(struct.unpack_from("<HH", directory, 12))
        types = {struct.unpack_from("<I", directory, 16 + 8 * i)[0] for i in range(count)}
        found = {3, 14, 16, 24}.issubset(types) and b"permonitorv2" in directory.lower()
    if not found:
        raise ValueError("Missing icon, version, manifest or per-monitor DPI v2")


def bundle_ocr(payload, cache, arch):
    runtime, notices = payload / "OCR", payload / "licenses"
    runtime.mkdir()
    notices.mkdir()
    shutil.copyfile(ROOT / "assets/windows/OFL.txt", notices / "SnipTickUI-OFL.txt")
    with ZipFile(cache / "onnx.zip") as z:
        for name in RUNTIME:
            dest = runtime / name
            dest.write_bytes(z.read(f"runtimes/win-{arch}/native/{name}"))
            check_pe(dest, arch)
        (notices / "ONNXRuntime.txt").write_bytes(z.read("LICENSE"))
        (notices / "ONNXRuntime-ThirdPartyNotices.txt").write_bytes(z.read("ThirdPartyNotices.txt"))
    with ZipFile(cache / "ocr.zip") as z:
        for name in MODELS:
            (runtime / name).write_bytes(z.read(f"rapidocr_onnxruntime/models/{name}"))
    source = (ROOT / "THIRD_PARTY_LICENSES.md").read_text(encoding="utf-8")
    fence = chr(96) * 3
    apache = next(s for s in source.split(fence) if s.startswith("text\nApache License"))
    (notices / "Apache-2.0.txt").write_text(apache[5:], encoding="utf-8")


def portable(output, app, files):
    with ZipFile(output, "w") as z:
        for path in files:
            name = "SnipTick/" + path.relative_to(app).as_posix()
            file = ZipInfo(name)
            file.external_attr = 0o100644 << 16
            file.compress_type = ZIP_DEFLATED
            z.writestr(file, path.read_bytes(), compresslevel=8)
    with ZipFile(output) as z:
        if z.testzip() or len(z.namelist()) != len(files):
            raise ValueError("ZIP failed CRC verification")


def setup(work, arch, version, files):
    # NSIS addresses Windows paths, even when makensis runs on macOS.
    paths = [str(f.relative_to(work / "payload")).replace("/", chr(92)) for f in files]
    paths.remove("SnipTick.exe")
    paths.append("Uninstall.exe")
    lines = [
        f'!define ARCH "{arch}"', f'!define VERSION "{version}"',
        f'!define INSTALLED_KB {sum(f.stat().st_size for f in files) // 1024}',
        "!macro PayloadFiles Action",
    ]
    lines.extend('  !insertmacro ${Action} "' + path + '"' for path in paths)
    lines.append("!macroend")
    (work / "files.nsh").write_text("\n".join(lines) + "\n", encoding="utf-8")
    shutil.copyfile(SCRIPTS / "windows-installer.nsi", work / "setup.nsi")
    subprocess.run(["makensis", "/V2" if os.name == "nt" else "-V2", "setup.nsi"], cwd=work, check=True)
    return work / "SnipTick-setup.exe"


def update_public_key(key):
    if not key:
        return ""
    der = subprocess.check_output(["openssl", "pkey", "-in", key, "-pubout", "-outform", "DER"])
    if not der.startswith(bytes.fromhex("302a300506032b6570032100")) or len(der) != 44:
        raise ValueError("Expected an Ed25519 PKCS#8 signing key")
    return base64.b64encode(der[-32:]).decode("ascii")


def describe_installer(path, tag, key, work):
    h = "sha256:" + digest(path)
    size = path.stat().st_size
    asset = {"name": path.name, "size": size, "digest": h}
    if key:
        message = f"SnipTick Windows update v1\n{tag}\n{path.name}\n{size}\n{h}\n"
        source = work / "signature-message.txt"
        source.write_bytes(message.encode())
        sig = subprocess.check_output(["openssl", "pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", source])
        if len(sig) != 64:
            raise ValueError("Bad Ed25519 signature length")
        asset["signature"] = base64.b64encode(sig).decode("ascii")
    return asset


def build_executable(exe, arch, version, work, public_key=""):
    env = dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH=PLATFORMS[arch][0])
    flags = f"-s -w -H=windowsgui -X main.windowsVersion={version}"
    if public_key:
        flags += f" -X main.windowsUpdateKey={public_key}"
    subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-trimpath", "-tags=sniptick_release",
                    "-ldflags", flags, "-o", exe, "."], env=env, cwd=ROOT, check=True)
    subprocess.run(["go-winres", "patch", "--in", "winres.json", "--no-backup", "--file-version", version,
                    "--product-version", version, exe], check=True, cwd=work)
    check_pe(exe, arch, application=True)


def build(args, arch, version, public_key, work):
    print(f"Building Windows {arch} {version}", flush=True)
    app = work / "payload"
    app.mkdir()
    exe = app / "SnipTick.exe"
    subprocess.run(["go", "run", "./scripts/windows-icon.go", "assets/logo.png", work / "SnipTick.ico"],
                   cwd=ROOT, check=True)
    shutil.copyfile(SCRIPTS / "windows-resources.json", work / "winres.json")
    # A portable executable must stay manual-only even if a user extracts
    # it over an existing installation, including its uninstaller and registry keys.
    build_executable(exe, arch, version, work)
    bundle_ocr(app, args.cache, arch)
    for filename in ("LICENSE", "THIRD_PARTY_LICENSES.md"):
        shutil.copyfile(ROOT / filename, app / filename)
    shutil.copyfile(ROOT / "docs/windows.md", app / "README.md")
    files = sorted(f for f in app.rglob("*") if f.is_file())
    base = f"SnipTick-v{version}-windows-{arch}"
    package = work / (base + ".zip")
    portable(package, app, files)
    outputs = [package]
    if not args.portable_only:
        if public_key:
            build_executable(exe, arch, version, work, public_key)
        outputs.append(setup(work, arch, version, files).rename(work / (base + "-setup.exe")))
    return outputs


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--arch", choices=(*PLATFORMS, "all"), default="all")
    p.add_argument("--cache", type=Path, default=ROOT / "dist/windows-cache")
    p.add_argument("--output", type=Path, default=ROOT / "dist/windows")
    p.add_argument("--portable-only", action="store_true")
    p.add_argument("--notes", type=Path, help="Finished release body, for the optional Windows update feed")
    p.add_argument("--update-key", type=Path, help="Private Ed25519 PEM key for release builds")
    args = p.parse_args()
    if args.portable_only and (args.update_key or args.notes):
        p.error("Updates require an installer")
    args.cache, args.output = args.cache.resolve(), args.output.resolve()
    for command in ["go", "go-winres"] + ([] if args.portable_only else ["makensis"]):
        if not shutil.which(command):
            p.error(f"Missing {command} on PATH. See docs/windows.md")
    with (ROOT / "Info.plist").open("rb") as f:
        version = plistlib.load(f)["CFBundleShortVersionString"]
    if not re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", version):
        p.error("Expected a stable version in Info.plist")
    args.output.mkdir(parents=True, exist_ok=True)
    public_key = update_public_key(args.update_key)
    if public_key and public_key != (SCRIPTS / "windows-update-public.txt").read_text().strip():
        p.error("Update key does not match the public key trusted by SnipTick releases")
    dependencies(args.cache)
    with TemporaryDirectory(prefix="sniptick-build-", dir=args.output) as staging:
        root = Path(staging)
        outputs = []
        for arch in (PLATFORMS if args.arch == "all" else [args.arch]):
            work = root / arch
            work.mkdir()
            outputs.extend(build(args, arch, version, public_key, work))
        if not args.portable_only:
            tag = "v" + version
            assets = [describe_installer(f, tag, args.update_key, root) for f in outputs if f.suffix == ".exe"]
            body = args.notes.read_text(encoding="utf-8") if args.notes else ""
            manifest = {"tag_name": tag, "body": body, "assets": assets}
            metadata = root / "update-windows.json"
            metadata.write_bytes((json.dumps(manifest, indent=2, ensure_ascii=False) + "\n").encode())
            if metadata.stat().st_size > 1 << 20:
                raise ValueError("Update feed exceeds client limit")
            outputs.append(metadata)
        checksums = root / "SHA256SUMS.txt"
        checksums.write_bytes("".join(f"{digest(f)}  {f.name}\n" for f in outputs).encode())
        for path in outputs + [checksums]:
            print(path.replace(args.output / path.name), flush=True)


if __name__ == "__main__":
    main()
