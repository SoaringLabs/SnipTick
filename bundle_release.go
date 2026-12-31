//go:build !windows || sniptick_release

package main

// The macOS build script overrides this with the bundle's signing identifier.
var appBundleID = productionBundleID
