# /// script
# requires-python = ">=3.11"
# dependencies = ["dmgbuild==1.6.7"]
# ///

import argparse
from pathlib import Path
import plistlib
import re
import subprocess
from tempfile import TemporaryDirectory

from dmgbuild import build_dmg
from dmgbuild.core import DMGError


ROOT = Path(__file__).resolve().parents[1]
APP_NAME = "SnipTick.app"
BUNDLE_ID = plistlib.loads((ROOT / "Info.plist").read_bytes())["CFBundleIdentifier"]
SIGNATURE = (
    f'identifier "{BUNDLE_ID}" and anchor apple generic and '
    'certificate leaf[subject.CN] = "Developer ID Application: "*'
)


def verify_app(app: Path) -> None:
    subprocess.run(
        ["/usr/bin/codesign", "--verify", "--strict", f"-R={SIGNATURE}", app],
        check=True,
    )


def verify_image(image: Path, mount: Path) -> None:
    hdiutil = "/usr/bin/hdiutil"
    subprocess.run([hdiutil, "verify", "-quiet", image], check=True)
    subprocess.run(
        [hdiutil, "attach", "-readonly", "-nobrowse", "-noautoopen",
         "-mountpoint", mount, "-quiet", image],
        check=True,
    )
    try:
        verify_app(mount / APP_NAME)
        if (mount / "Applications").readlink() != Path("/Applications"):
            raise ValueError("Applications shortcut does not point to /Applications.")
        if not all((mount / name).is_file() for name in (".DS_Store", ".background.tiff")):
            raise ValueError("The Finder layout or background is missing.")
    finally:
        subprocess.run([hdiutil, "detach", "-quiet", mount], check=True)


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Package a Developer ID-signed SnipTick.app in a Finder installer.",
        epilog="Run ./scripts/build.sh prod arm64 or prod amd64 first.",
    )
    parser.add_argument(
        "app", type=Path,
        help="path to a signed production app bundle",
    )
    app = parser.parse_args().app.resolve()
    if not app.is_dir():
        parser.error(f"App bundle not found at {app}.")
    verify_app(app)

    info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
    version = info["CFBundleShortVersionString"]
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        parser.error(f"Unsupported app version: {version!r}")
    executable = app / "Contents/MacOS" / info["CFBundleExecutable"]
    architectures = subprocess.check_output(
        ["/usr/bin/lipo", "-archs", executable], text=True,
    ).split()
    if architectures not in (["arm64"], ["x86_64"]):
        parser.error(f"Expected a single release architecture, got {architectures}")
    architecture = "amd64" if architectures == ["x86_64"] else "arm64"

    output = ROOT / "dist" / f"SnipTick-v{version}-macos-{architecture}.dmg"
    output.parent.mkdir(exist_ok=True)
    width, height = 600, 324
    window_height = height + 60  # Space for the Finder title and status bars.
    app_x, applications_x, icon_y = 186, 414, 148
    with TemporaryDirectory(prefix=".build-dmg-", dir=output.parent) as temporary:
        work = Path(temporary)
        image = work / output.name
        background = work / "background.png"
        # dmgbuild bundles the base PNG and its @2x sibling into a HiDPI TIFF.
        for scale, name in ((1, "background.png"), (2, "background@2x.png")):
            subprocess.run(
                ["/usr/bin/swift", ROOT / "scripts/dmg-background.swift", work / name,
                 str(width), str(height), str(app_x), str(applications_x), str(icon_y), str(scale)],
                check=True,
            )
        build_dmg(str(image), "SnipTick", settings={
            "format": "UDZO",
            "files": [(str(app), APP_NAME)],
            "symlinks": {"Applications": "/Applications"},
            "background": str(background),
            # Finder measures Y from the bottom. Use an inset without forcing an edge clamp.
            "window_rect": ((480, 480), (width, window_height)),
            "icon_locations": {APP_NAME: (app_x, icon_y), "Applications": (applications_x, icon_y)},
            "icon_size": 86,
            "text_size": 13,
            "grid_spacing": 64,
        })
        mount = work / "mounted"
        mount.mkdir()
        verify_image(image, mount)
        image.replace(output)
    print(output)


if __name__ == "__main__":
    try:
        main()
    except (DMGError, OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error)) from error
