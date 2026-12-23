# SnipTick macOS releases

Starting with v0.6.1, publish exactly two DMGs, two updater ZIPs and one shared `update.json`. Apple silicon uses `arm64`. Intel uses `amd64` in filenames and `x86_64` in Mach-O. The v0.6.0 updater prefers Universal if present, so never include a Universal ZIP in the split manifest.

## Build and notarize

Use the release checkout and confirm the short version and build number in Info.plist. Set `tag` to the corresponding v-prefixed tag, `profile` to the team's notarytool Keychain profile and `identity` to the Developer ID Application signing identity. Run with Bash and stop on failure. Save submission IDs and check any pending submission before retrying. Resume from the accepted artifact to avoid changing its signature.

```bash
set -euo pipefail
export SNIPTICK_RELEASE_SIGN_IDENTITY="$identity"
release_dir="$PWD/dist"
for arch in arm64 amd64; do
  app=$(./scripts/build.sh prod "$arch")
  base="$release_dir/SnipTick-$tag-macos-$arch"
  submission="$release_dir/Builds.noindex/$arch/submission.zip"
  ditto -c -k --norsrc --keepParent "$app" "$submission"
  xcrun notarytool submit "$submission" --keychain-profile "$profile" --wait --output-format json > "$submission.json"
  test "$(plutil -extract status raw "$submission.json")" = Accepted
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  spctl --assess --type execute --verbose=4 "$app"
  ditto -c -k --norsrc --keepParent "$app" "$base.zip"
  uv run --script scripts/build-dmg.py "$app"
  codesign --timestamp --sign "$identity" "$base.dmg"
  xcrun notarytool submit "$base.dmg" --keychain-profile "$profile" --wait --output-format json > "$base.dmg.json"
  test "$(plutil -extract status raw "$base.dmg.json")" = Accepted
  xcrun stapler staple "$base.dmg"
  xcrun stapler validate "$base.dmg"
  spctl --assess --type open --context context:primary-signature --verbose=4 "$base.dmg"
done
```

Mount each image read-only, verify its app with Gatekeeper and check its single architecture with `lipo -archs`. Check the Applications shortcut, installation instructions and macOS minimum against both images.

## Prepare and test the update

Fill the [release body template](release-notes-template.md) from both changelogs. Link both DMGs at the exact tag and explain how to identify the Mac in About This Mac. Set `notes` to the saved bilingual Markdown. Regenerate the manifest after any pre-publication change to notes or ZIPs.

```bash
base="$release_dir/SnipTick-$tag-macos"
python3 scripts/update-manifest.py generate "$tag" "$notes" "$base-arm64.zip" "$base-amd64.zip" --output-dir "$release_dir"
for arch in arm64 amd64; do
  SNIPTICK_CANDIDATE_DIR="$release_dir" GOARCH="$arch" CGO_ENABLED=1 go test -count=1 -run '^TestSplitReleaseCandidate$' .
done
```

To also exercise replacement and relaunch, export `SNIPTICK_UNIVERSAL_ZIP` pointing to the signed v0.6.0 Universal updater ZIP before running the loop. Use a desktop session where starting an isolated copy is appropriate. The test stages the downloaded candidate next to a temporary copy of v0.6.0, runs its original installation helper, verifies the relaunched executable and terminates only the test instance.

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

GitHub CLI accepts `path#label` when creating a release or uploading an asset. Keep the original filenames in the manifest, release links, website and Homebrew cask. Existing clients match ZIP names exactly. To correct a display label, edit only the asset's `label` field and preserve its `name`, URL and contents.

## Publish and verify

Before publication ensure the [tap sync](https://github.com/SoaringLabs/homebrew-tap/actions/workflows/sync-sniptick.yml) supports both architectures. Use the pushed tag and a release title describing the key changes.

```bash
base="$release_dir/SnipTick-$tag-macos"
gh release create "$tag" \
  "$base-arm64.dmg#SnipTick-$tag-Apple-Silicon.dmg" \
  "$base-amd64.dmg#SnipTick-$tag-Intel.dmg" \
  "$base-arm64.zip#SnipTick-$tag-Update-Apple-Silicon.zip" \
  "$base-amd64.zip#SnipTick-$tag-Update-Intel.zip" \
  "$release_dir/update.json" \
  --verify-tag --draft --title "$release_title" --notes-file "$notes"
```

Run this check on the draft and again after publishing. Compare all five names and labels with the table above. Resolve any mismatch before proceeding.

```bash
gh release view "$tag" --json assets --jq '.assets[] | [.name, (.label // "")] | @tsv'
```

After publishing as latest stable, confirm the four labels in the public Assets list, read back the public body against the filled template and compare both downloaded DMG hashes to the local files. The verifier checks the same latest manifest the app uses, then both tagged ZIP sizes and SHA-256 values.

```bash
python3 scripts/update-manifest.py verify "$release_dir/update.json" &&
  gh workflow run sync-sniptick.yml --repo SoaringLabs/homebrew-tap --ref main
```

Check the sync run and [public cask](https://github.com/SoaringLabs/homebrew-tap/blob/main/Casks/sniptick.rb) for the version, both architecture URLs and their SHA-256 values. The tap also checks hourly. A downgrade or changed same-version digest requires manual review.

Only after both DMGs are public, set the website build variable `SNIPTICK_RELEASE_VERSION` to the tag without v (for example `0.6.1`) and redeploy. Check both direct links on the home and guide pages. Without this variable the site retains the v0.6.0 release-page fallback. An immutable release body edit cannot change the attached manifest's in-app notes.
