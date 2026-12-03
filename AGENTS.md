# SnipTick Workspace Rules

## Build & Relaunch After Code Changes

Whenever you finish modifying application code in this workspace (skip for pure read-only Q&A or doc-only edits):

1. Run tests: `go test ./...`
2. Build the macOS app bundle and capture its path: `app_bundle=$(./scripts/build.sh)`
3. Restart the app so the user can test the updated build immediately:
   ```sh
   pkill -x SnipTick 2>/dev/null || true; sleep 0.3; open "$app_bundle"
   ```
4. Verify the new `SnipTick` process is running before replying.
