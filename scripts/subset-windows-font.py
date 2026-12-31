#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["fonttools==4.69.1"]
# ///
"""Build the private Windows fallback from matching Noto Sans SC and KR sources."""
import argparse
import hashlib
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

ROOT = Path(__file__).resolve().parents[1]
SC_SHA256 = "a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da"
KR_SHA256 = "194018e6b2b293a7964f037b25c0249ce1418bc9ab3c971060a03aa57861e252"
NAMES = {
    1: "SnipTick UI", 2: "Regular", 3: "SnipTick UI 1.0", 4: "SnipTick UI",
    6: "SnipTickUI-Regular", 16: "SnipTick UI", 17: "Regular", 25: "SnipTickUI",
}


def codepoints():
    points = set()
    for name in ("locales/zh-Hans.lproj/Localizable.strings", "localization_windows.go", "translation.go"):
        points.update(map(ord, (ROOT / name).read_text(encoding="utf-8")))
    # Western European labels, punctuation, Han (including traditional and
    # Japanese text), kana and full-width forms used by the comparison view.
    for begin, end in ((32, 0x530), (0x2000, 0x2300), (0x3000, 0x3100),
                       (0x4E00, 0xA000), (0xFF00, 0xFFEF)):
        points.update(range(begin, end))
    return points


def static_font(source, expected, chars):
    if hashlib.sha256(source.read_bytes()).hexdigest() != expected:
        raise ValueError(f"Verify source and license before updating the checksum for {source}")
    font = TTFont(source, recalcTimestamp=False)
    options = subset.Options()
    options.hinting = False
    options.layout_features = ["kern", "liga", "locl"]
    subsetter = subset.Subsetter(options=options)
    subsetter.populate(unicodes=chars)
    subsetter.subset(font)
    return instantiateVariableFont(font, {"wght": 450}, inplace=True)


def include_hangul(base, kr):
    # Use one family. A DirectWrite installation without language packs may
    # have no secondary fallback mapper for private fonts. These two sources
    # have the same metrics and the Korean syllables have simple outlines.
    if base["head"].unitsPerEm != kr["head"].unitsPerEm:
        raise ValueError("Incompatible design units")
    lookup = {}
    for code, glyph in sorted(kr.getBestCmap().items()):
        name = f"hangul{code:04X}"
        outline = kr["glyf"][glyph]
        if outline.isComposite():
            raise ValueError(f"Unresolved composite glyph {name}")
        base["glyf"][name] = outline
        base["hmtx"][name] = kr["hmtx"][glyph]
        if "vmtx" in base:
            base["vmtx"][name] = kr["vmtx"][glyph]
        lookup[code] = name
    for table in base["cmap"].tables:
        if table.isUnicode() and table.format in (4, 12):
            table.cmap.update(lookup)
    base["OS/2"].recalcUnicodeRanges(base)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sc", type=Path, help="NotoSansSC[wght].ttf")
    parser.add_argument("kr", type=Path, help="NotoSansKR[wght].ttf")
    parser.add_argument("--output", type=Path, default=ROOT / "assets/windows/SnipTickUI.ttf")
    args = parser.parse_args()
    font = static_font(args.sc, SC_SHA256, codepoints())
    hangul = set(range(0xAC00, 0xD7A4)) | set(range(0x3131, 0x318F)) | set(range(0x1100, 0x1200))
    korean = static_font(args.kr, KR_SHA256, hangul)
    include_hangul(font, korean)
    for entry in font["name"].names:
        if entry.nameID in NAMES:
            entry.string = NAMES[entry.nameID].encode(entry.getEncoding())
    font.save(args.output)
    print(f"{len(font.getBestCmap())} code points, {args.output.stat().st_size} bytes")


if __name__ == "__main__":
    main()
