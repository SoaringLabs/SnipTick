import plistlib
from pathlib import Path
import runpy
import struct
from tempfile import TemporaryDirectory
import unittest
from zipfile import ZipFile

manifest = runpy.run_path(str(Path(__file__).with_name("update-manifest.py")))


class SplitManifestTests(unittest.TestCase):
    def test_release_boundary(self):
        check = manifest["check_names"]
        check("v0.6.0", ["SnipTick-v0.6.0-macos-universal.zip"])
        arm, intel, fat = [f"SnipTick-v0.6.1-macos-{a}.zip" for a in ("arm64", "amd64", "universal")]
        check("v0.6.1", [intel, arm])
        for names in ([arm], [intel], [arm, arm], [arm, intel, fat], [fat]):
            with self.assertRaises(ValueError):
                check("v0.6.1", names)

    def test_bundle_must_match_filename_and_tag(self):
        with TemporaryDirectory() as directory:
            for arch, cpu in [("arm64", 0x0100000C), ("amd64", 0x01000007)]:
                path = Path(directory) / f"SnipTick-v0.6.1-macos-{arch}.zip"
                with ZipFile(path, "w") as archive:
                    archive.writestr("SnipTick.app/Contents/Info.plist",
                                     plistlib.dumps({"CFBundleShortVersionString": "0.6.1"}))
                    archive.writestr("SnipTick.app/Contents/MacOS/SnipTick", struct.pack("<II", 0xFEEDFACF, cpu))
                check = manifest["check_bundle"]
                check(path, "v0.6.1")
                with self.assertRaises(ValueError):
                    check(path, "v0.6.2")
                other = "amd64" if arch == "arm64" else "arm64"
                swapped = path.rename(path.with_name(path.name.replace(arch, other)))
                with self.assertRaises(ValueError):
                    check(swapped, "v0.6.1")
