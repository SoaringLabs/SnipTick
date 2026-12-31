package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// The Windows feed is separate from the macOS updater, including the asset
// allowlist. Never derive a URL or launch a program named by an arbitrary feed.
const windowsManifestURL = githubLatestRelease + "/download/update-windows.json"

func windowsSetupName(tag, arch string) string {
	switch arch {
	case "amd64":
		arch = "x64"
	case "arm64":
	default:
		return ""
	}
	return "SnipTick-" + tag + "-windows-" + arch + "-setup.exe"
}
func (r releaseManifest) hasWindowsAssets() bool {
	if r.Draft || r.Prerelease || !strings.HasPrefix(r.Tag, "v") || len(r.Assets) == 0 || len(r.Assets) > 2 {
		return false
	}
	if _, err := releaseVersion(r.Tag); err != nil {
		return false
	}
	seen := map[string]bool{}
	for _, asset := range r.Assets {
		if asset.Name != windowsSetupName(r.Tag, "amd64") && asset.Name != windowsSetupName(r.Tag, "arm64") || seen[asset.Name] || asset.Size <= 0 || asset.Size > 128<<20 {
			return false
		}
		seen[asset.Name] = true
		hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok || len(hash) != 64 {
			return false
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return false
		}
	}
	return true
}
func windowsAssetMessage(tag string, asset releaseAsset) []byte {
	return []byte(fmt.Sprintf("SnipTick Windows update v1\n%s\n%s\n%d\n%s\n", tag, asset.Name, asset.Size, asset.Digest))
}
func verifyWindowsAsset(tag, arch, key string, asset releaseAsset) bool {
	if arch != "amd64" && arch != "arm64" || asset.Name != windowsSetupName(tag, arch) {
		return false
	}
	r := releaseManifest{Tag: tag, Assets: []releaseAsset{asset}}
	if !r.hasWindowsAssets() {
		return false
	}
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(asset.Signature)
	return err == nil && ed25519.Verify(ed25519.PublicKey(pub), windowsAssetMessage(tag, asset), sig)
}
