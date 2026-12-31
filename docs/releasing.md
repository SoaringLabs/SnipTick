# SnipTick desktop releases

Starting with v0.8.0, release macOS and Windows together from the same commit and version, even for changes limited to one platform. Both clients use the same GitHub Latest release. Always attach both update manifests. Windows code signing and signing the Windows update manifest are separate steps.

Confirm the version in Info.plist and app_windows.go, increment the Mac build number, and update both changelogs. Fill the [release body template](release-notes-template.md) in `docs/release-notes-v<version>.md`. Use the tagged download links and check the minimum OS versions and architecture names. Identify Windows builds without Authenticode explicitly. Keep the previous stable release as Latest until all eleven files have been verified.

Run the commands below in the same Bash session from the clean release checkout.

```bash
set -euo pipefail
tag=v$(plutil -extract CFBundleShortVersionString raw Info.plist)
notes="$PWD/docs/release-notes-$tag.md"
release_dir="$PWD/dist/$tag"
mkdir -p "$release_dir"
go test ./...
python3 -B -m unittest discover -s scripts
node --test website/seo.test.mjs
```

## Windows prerequisites

Follow the [Windows build and test guide](windows.md#build-and-test). The release machine needs OpenSSL 3 and the Ed25519 private key corresponding to `scripts/windows-update-public.txt`. Keep the original key outside the repository at `~/.config/SnipTick/windows-update-ed25519.pem` or set `SNIPTICK_WINDOWS_UPDATE_KEY` to its path. Restrict file access to the release user and keep a separate secure backup. Replacing the key would break in-app installation for earlier clients.

Use `./scripts/prepare-release.sh windows` for a Windows-only rehearsal. Test the installers, in-place upgrade and uninstall in an isolated Windows environment. A ZIP build should offer manual updates even under the install path. Check that active captures and saves prevent an upgrade. Changing any installer requires regenerating the Windows feed and checksums.

## Mac prerequisites

The macOS portion contains two DMGs, two updater ZIPs and one shared `update.json`. Apple silicon uses `arm64`. Intel uses `amd64` in filenames and `x86_64` in Mach-O. The v0.6.0 updater prefers Universal if present, so never include a Universal ZIP in the split manifest.

## Build and notarize

Use the release checkout and confirm the short version and build number in Info.plist. Set `tag` to the corresponding v-prefixed tag, `profile` to the team's notarytool Keychain profile and `identity` to the Developer ID Application signing identity. Run with Bash and stop on failure. Save submission IDs and check any pending submission before retrying. Resume from the accepted artifact to avoid changing its signature.

```bash
export SNIPTICK_RELEASE_SIGN_IDENTITY="$identity"
for arch in arm64 amd64; do
  app=$(./scripts/build.sh prod "$arch")
  base="$release_dir/SnipTick-$tag-macos-$arch"
  submission="$PWD/dist/Builds.noindex/$arch/submission.zip"
  ditto -c -k --norsrc --keepParent "$app" "$submission"
  xcrun notarytool submit "$submission" --keychain-profile "$profile" --wait --output-format json > "$submission.json"
  test "$(plutil -extract status raw "$submission.json")" = Accepted
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  spctl --assess --type execute --verbose=4 "$app"
  ditto -c -k --norsrc --keepParent "$app" "$base.zip"
  uv run --script scripts/build-dmg.py "$app"
  mv "$PWD/dist/SnipTick-$tag-macos-$arch.dmg" "$base.dmg"
  codesign --timestamp --sign "$identity" "$base.dmg"
  xcrun notarytool submit "$base.dmg" --keychain-profile "$profile" --wait --output-format json > "$base.dmg.json"
  test "$(plutil -extract status raw "$base.dmg.json")" = Accepted
  xcrun stapler staple "$base.dmg"
  xcrun stapler validate "$base.dmg"
  spctl --assess --type open --context context:primary-signature --verbose=4 "$base.dmg"
done
```

Mount each image read-only, verify its app with Gatekeeper and check its single architecture with `lipo -archs`. Check the Applications shortcut, installation instructions and macOS minimum against both images.

## Prepare and test both updates

With both notarized Mac DMGs and ZIPs in `dist/$tag`, run the combined preparation. It builds fresh Windows packages, signs their installer metadata, creates the Mac manifest, and checks the downloaded bytes using the client code. It does not create a tag or publish. Recheck the final Windows packages if they differ from rehearsal. Do not change any release files after verification.

```bash
./scripts/prepare-release.sh all
./scripts/prepare-release.sh verify
```

Running both targets on one Mac requires Apple silicon with Rosetta. The test checks the local manifest, download, digest, extraction, notarized identity, version and architecture. For the transition, also verify v0.6.0 Universal in isolated installations on Apple silicon and Intel through replacement and relaunch. Include Rosetta on Apple silicon. Its running process selects amd64, and users can install the arm64 DMG manually to switch back to native execution.

## Release asset labels

For every stable release, use GitHub display labels to identify the Mac and distinguish manual installers from automatic updates. The tag includes the leading `v` (for example, `v0.6.1`).

| Uploaded filename | GitHub display label |
| --- | --- |
| `SnipTick-<tag>-macos-arm64.dmg` | `SnipTick-<tag>-Apple-Silicon.dmg` |
| `SnipTick-<tag>-macos-amd64.dmg` | `SnipTick-<tag>-Intel.dmg` |
| `SnipTick-<tag>-macos-arm64.zip` | `SnipTick-<tag>-Update-Apple-Silicon.zip` |
| `SnipTick-<tag>-macos-amd64.zip` | `SnipTick-<tag>-Update-Intel.zip` |
| `update.json` | Leave empty |
| `SnipTick-<tag>-windows-x64-setup.exe` | Leave empty |
| `SnipTick-<tag>-windows-arm64-setup.exe` | Leave empty |
| `SnipTick-<tag>-windows-x64.zip` | Leave empty |
| `SnipTick-<tag>-windows-arm64.zip` | Leave empty |
| `update-windows.json` | Leave empty |
| `SHA256SUMS.txt` | Leave empty (Windows checksums) |

GitHub CLI accepts `path#label` when creating a release or uploading an asset. Keep the original filenames in the manifest, release links, website and Homebrew cask. Existing clients match ZIP names exactly. To correct a display label, edit only the asset's `label` field and preserve its `name`, URL and contents.

## Publish and verify

Before publication ensure the [tap sync](https://github.com/SoaringLabs/homebrew-tap/actions/workflows/sync-sniptick.yml) supports both architectures. Use the pushed tag and a release title describing the key changes.

```bash
base="$release_dir/SnipTick-$tag-macos"
win="$release_dir/SnipTick-$tag-windows"
./scripts/prepare-release.sh verify
gh release create "$tag" \
  "$base-arm64.dmg#SnipTick-$tag-Apple-Silicon.dmg" \
  "$base-amd64.dmg#SnipTick-$tag-Intel.dmg" \
  "$base-arm64.zip#SnipTick-$tag-Update-Apple-Silicon.zip" \
  "$base-amd64.zip#SnipTick-$tag-Update-Intel.zip" \
  "$release_dir/update.json" \
  "$win-x64-setup.exe" "$win-arm64-setup.exe" "$win-x64.zip" "$win-arm64.zip" \
  "$release_dir/update-windows.json" "$release_dir/SHA256SUMS.txt" \
  --verify-tag --draft --title "$release_title" --notes-file "$notes"
```

Run this check on the draft and again after publishing. Compare all eleven names and labels with the table above. Resolve any mismatch before proceeding.

```bash
gh release view "$tag" --json assets --jq '.assets[] | [.name, (.label // "")] | @tsv'
```

After publishing as latest stable, confirm the four labels in the public Assets list, read back the public body against the filled template and compare both downloaded DMG hashes to the local files. The verifier checks the same latest manifest the app uses, then both tagged ZIP sizes and SHA-256 values.

```bash
python3 scripts/update-manifest.py verify "$release_dir/update.json"
public=$(mktemp -d)
gh release download "$tag" -D "$public" -p '*-windows-*' -p SHA256SUMS.txt -p update-windows.json
cmp "$release_dir/SHA256SUMS.txt" "$public/SHA256SUMS.txt"
cmp "$release_dir/update-windows.json" "$public/update-windows.json"
curl -fsSL https://github.com/SoaringLabs/SnipTick/releases/latest/download/update-windows.json | cmp "$public/update-windows.json" -
(cd "$public" && shasum -a 256 -c SHA256SUMS.txt)
SNIPTICK_WINDOWS_CANDIDATE_DIR="$public" go test -count=1 -run '^TestWindowsReleaseCandidate$' .
gh workflow run sync-sniptick.yml --repo SoaringLabs/homebrew-tap --ref main
```

Check the sync run and [public cask](https://github.com/SoaringLabs/homebrew-tap/blob/main/Casks/sniptick.rb) for the version, both architecture URLs and their SHA-256 values. The tap also checks hourly. A downgrade or changed same-version digest requires manual review.

Only after both DMGs and both Windows installers are public, set the website build variable `SNIPTICK_RELEASE_VERSION` to the tag without v (for example `0.8.0`) and redeploy. Check all four direct links on the home and guide pages. Without this variable the site retains the v0.6.0 release-page fallback. An immutable release body edit cannot change the attached manifest's in-app notes.
