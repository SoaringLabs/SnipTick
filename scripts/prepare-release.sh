#!/bin/bash
# Assemble the two platforms from one checkout. Never create a tag or publish.
set -euo pipefail
cd "$(dirname "$0")/.."
tag=v$(plutil -extract CFBundleShortVersionString raw Info.plist)
notes="$PWD/docs/release-notes-$tag.md"
out="$PWD/dist/$tag"
base="$out/SnipTick-$tag-macos"
key=${SNIPTICK_WINDOWS_UPDATE_KEY:-"$HOME/.config/SnipTick/windows-update-ed25519.pem"}
case ${1:-all} in
    all|windows|verify|verify-windows) mode=${1:-all} ;;
    *) echo 'Usage: scripts/prepare-release.sh [all|windows|verify|verify-windows]' >&2; exit 2 ;;
esac
test -s "$notes"
if grep -q '{{' "$notes"; then echo "Unfilled release notes" >&2; exit 1; fi
for file in macos-arm64.dmg macos-amd64.dmg windows-x64-setup.exe windows-arm64-setup.exe; do
    grep -Fq "https://github.com/SoaringLabs/SnipTick/releases/download/$tag/SnipTick-$tag-$file)" "$notes" ||
        { echo "Missing download link for $file" >&2; exit 1; }
done
if [[ $mode == all || $mode == verify ]]; then
    for arch in arm64 amd64; do
        test -s "$base-$arch.zip" && test -s "$base-$arch.dmg" ||
            { echo "Missing notarized Mac files for $arch. See docs/releasing.md." >&2; exit 1; }
        xcrun stapler validate "$base-$arch.dmg"
        spctl --assess --type open --context context:primary-signature --verbose=4 "$base-$arch.dmg"
    done
fi
if [[ $mode == all || $mode == windows ]]; then
    python3 scripts/build-windows.py --arch all --notes "$notes" --update-key "$key" --output "$out"
fi
# Validate this exact version even if another version was previously staged.
test "$(plutil -extract tag_name raw "$out/update-windows.json")" = "$tag"
(cd "$out" && shasum -a 256 -c SHA256SUMS.txt)
SNIPTICK_WINDOWS_CANDIDATE_DIR="$out" go test -count=1 -run '^TestWindowsReleaseCandidate$' .
if [[ $mode == windows || $mode == verify-windows ]]; then
    echo "Windows checks passed for $tag. Both platforms are required before publication."
    exit 0
fi
if [[ $mode == all ]]; then
    python3 scripts/update-manifest.py generate "$tag" "$notes" "$base-arm64.zip" "$base-amd64.zip" --output-dir "$out"
fi
python3 - "$out" "$notes" "$tag" <<'PY'
import json, sys
from pathlib import Path
root, notes, tag = sys.argv[1:]
for name in ('update.json', 'update-windows.json'):
    feed = json.loads((Path(root) / name).read_bytes())
    if feed['tag_name'] != tag or feed['body'] != Path(notes).read_text(encoding='utf-8'):
        sys.exit('Wrong tag or release notes in ' + name)
PY
for arch in arm64 amd64; do
    SNIPTICK_CANDIDATE_DIR="$out" GOARCH="$arch" CGO_ENABLED=1 go test -count=1 -run '^TestSplitReleaseCandidate$' .
done
echo "Verified both update feeds for $tag in $out"
