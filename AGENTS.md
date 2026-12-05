# SnipTick Workspace Rules

## Build & Relaunch After Code Changes

Whenever you finish modifying application code in this workspace (skip for pure read-only Q&A or doc-only edits):

1. Run `go test ./...` in the worktree containing the changes.
2. Run `./scripts/run-dev.sh` from that worktree. It builds, verifies and relaunches `~/Applications/SnipTick Dev.app`.
3. Confirm the launcher reports a running Dev PID before handing off the build.
