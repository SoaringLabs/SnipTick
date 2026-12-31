//go:build !sniptick_release

package main

// A plain go build must never claim the installed client's hotkeys, history,
// sign-in credentials or update channel. The packager sets sniptick_release.
var appBundleID = productionBundleID + ".dev"
