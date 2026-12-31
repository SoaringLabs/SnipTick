package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func windowsTestInstaller(arch string) releaseAsset {
	return releaseAsset{Name: windowsSetupName("v2.0.1", arch), Size: 23 << 20, Digest: "sha256:" + strings.Repeat("b8", 32)}
}

func TestWindowsUpdateRestrictsPlatformAndVersions(t *testing.T) {
	a, b := windowsTestInstaller("amd64"), windowsTestInstaller("arm64")
	r := releaseManifest{Tag: "v2.0.1", Assets: []releaseAsset{a, b}}
	if !r.hasWindowsAssets() || r.hasValidAssets() || windowsSetupName(r.Tag, "386") != "" {
		t.Fatal("invalid platform selection")
	}
	invalid := []releaseManifest{
		{Tag: r.Tag, Assets: []releaseAsset{a, a}},
		{Tag: r.Tag, Assets: []releaseAsset{b}, Prerelease: true},
		{Tag: r.Tag, Assets: []releaseAsset{a}, Draft: true},
		{Tag: "2.0.1", Assets: []releaseAsset{{Name: windowsSetupName("2.0.1", "amd64"), Size: a.Size, Digest: a.Digest}}},
		{Tag: "v2.00.1", Assets: []releaseAsset{a}},
		{Tag: r.Tag},
	}
	for _, a := range []releaseAsset{
		{Name: "../" + a.Name, Size: a.Size, Digest: a.Digest},
		{Name: "SnipTick-v2.0.1-macos-universal.zip", Size: a.Size, Digest: a.Digest},
		{Name: "SnipTick-v2.0.1-windows-x64.zip", Size: a.Size, Digest: a.Digest},
		{Name: a.Name, Size: 0, Digest: a.Digest},
		{Name: a.Name, Size: 128<<20 + 1, Digest: a.Digest},
		{Name: a.Name, Size: a.Size, Digest: "sha256:" + strings.Repeat("zz", 32)},
		{Name: a.Name, Size: a.Size, Digest: a.Digest[1:]},
	} {
		invalid = append(invalid, releaseManifest{Tag: r.Tag, Assets: []releaseAsset{a}})
	}
	for _, bad := range invalid {
		if bad.hasWindowsAssets() {
			t.Errorf("accepted invalid feed %+v", bad)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(r) }))
	defer s.Close()
	for current, tag := range map[string]string{"2.0.0": r.Tag, "2.0.1": "", "2.1.0": ""} {
		got, err := findDesktopUpdate(t.Context(), current, s.URL, releaseManifest.hasWindowsAssets)
		if err != nil || got.Tag != tag {
			t.Errorf("version %s: got %q %v", current, got.Tag, err)
		}
	}
}

func TestWindowsInstallerRequiresMatchingTrustedSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(pub)
	tag := "v2.0.1"
	a := windowsTestInstaller("amd64")
	// Use the packager's wire format independently of the Go implementation.
	message := "SnipTick Windows update v1\nv2.0.1\nSnipTick-v2.0.1-windows-x64-setup.exe\n24117248\n" + a.Digest + "\n"
	a.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(message)))
	if !verifyWindowsAsset(tag, "amd64", key, a) {
		t.Fatal("valid installer was rejected")
	}
	if verifyWindowsAsset(tag, "arm64", key, a) || verifyWindowsAsset(tag, "386", key, a) || verifyWindowsAsset(tag, "amd64", "", a) || verifyWindowsAsset("v2.0.2", "amd64", key, a) {
		t.Fatal("accepted wrong architecture, tag or unpinned signer")
	}
	for _, change := range []func(*releaseAsset){
		func(b *releaseAsset) { b.Size++ },
		func(b *releaseAsset) { b.Name = windowsSetupName(tag, "arm64") },
		func(b *releaseAsset) { b.Digest = "sha256:" + strings.Repeat("0", 64) },
		func(b *releaseAsset) { b.Signature = "" },
		func(b *releaseAsset) { b.Signature = "invalid" },
	} {
		b := a
		change(&b)
		if verifyWindowsAsset(tag, "amd64", key, b) {
			t.Error("changed asset accepted")
		}
	}
}
