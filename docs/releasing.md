# SnipTick macOS releases

Every stable GitHub Release includes the DMG, the updater ZIP and `update.json`. SnipTick reads `update.json` from `/releases/latest/download/update.json` and downloads ZIPs from the exact tag listed in the manifest.

1. Prepare the signed and notarized DMG and final updater ZIP. Fill the [release body template](release-notes-template.md) and save the final bilingual Markdown. Use those same files for the next step and for the GitHub Release.
2. Generate the manifest and attach it to the same draft as the DMG and ZIP. Set `tag` to the pushed release tag, `release_title` to the GitHub release title, `notes` to the filled release body, `dmg` and `zip` to the final archives, and `release_dir` to an existing output directory. The script records the ZIP's byte count and SHA-256. If the release includes separate architecture ZIPs, pass all of them to the generator and upload them all with the draft.

   ```sh
   python3 scripts/update-manifest.py generate "$tag" "$notes" "$zip" --output-dir "$release_dir" &&
     gh release create "$tag" "$dmg" "$zip" "$release_dir/update.json" \
       --verify-tag --draft --title "$release_title" --notes-file "$notes"
   ```

3. Review the draft and its assets, then publish it as the latest stable release. Read back the public release body and run the commands below. It downloads the same manifest that the app uses and checks each public ZIP against its size and SHA-256. If the check fails, investigate the latest release selection and attachments before treating the release as ready for in-app updates.

   ```sh
   python3 scripts/update-manifest.py verify "$release_dir/update.json" &&
     gh workflow run sync-sniptick.yml --repo SoaringLabs/homebrew-tap --ref main
   ```

4. Confirm the [Homebrew sync run](https://github.com/SoaringLabs/homebrew-tap/actions/workflows/sync-sniptick.yml) succeeded and read back the [published cask](https://github.com/SoaringLabs/homebrew-tap/blob/main/Casks/sniptick.rb). Its version must match the tag without the leading `v`, and its SHA-256 must match the published Universal DMG. The workflow downloads and verifies `SnipTick-<tag>-macos-universal.dmg` before updating the tap. Review any changes to macOS requirements separately.

   Dispatch requires Actions write access to the tap. The tap also checks the latest stable release hourly, independently of the local verifier. If dispatch fails, check the run history and retry the dispatch. A downgrade or a changed digest for the same version requires manual review.

The manifest captures the notes at generation time. If the notes or ZIPs change before publishing, regenerate the manifest and replace the draft attachment. After publication, review any notes correction for its impact on the in-app copy. An immutable release can accept a body edit, while its attached manifest stays fixed.
