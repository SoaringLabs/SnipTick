# SnipTick Workspace Rules

## GitHub Release Notes

For every stable macOS release, follow the [release procedure](docs/releasing.md) to generate `update.json`, include it in the release, and verify the public copy after publication.

Use the [release asset labels](docs/releasing.md#release-asset-labels) for every DMG and updater ZIP. Verify the labels on the draft and the published release. Preserve the original architecture filenames and URLs, and leave `update.json` unlabeled.

Start every app release or release-note edit from [the release body template](docs/release-notes-template.md). Use the corresponding entries in [CHANGELOG.en.md](CHANGELOG.en.md) and [CHANGELOG.md](CHANGELOG.md) for the version's changes.

1. Fill every placeholder. Verify the DMG download URL, minimum macOS version, supported architectures, and installation instructions against the release assets.
2. Keep the download line, English notes, divider, Chinese notes, and shared installation section in template order. Delimit the languages with the template's HTML comments. Use only its visible headings. If New / 新增 or Improved / 改进 has no entries, omit that section in both languages.
3. Treat the release title separately. When replacing a published body, keep its existing title unless the user explicitly changes it. After publishing or editing, read back the GitHub body and verify it matches the filled template.

## Build & Relaunch After Code Changes

Whenever you finish modifying application code in this workspace (skip for pure read-only Q&A or doc-only edits):

1. Run `go test ./...` in the worktree containing the changes.
2. Run `./scripts/run-dev.sh` from that worktree. It builds, verifies and relaunches `~/Applications/SnipTick Dev.app`.
3. Confirm the launcher reports a running Dev PID before handing off the build.
