//go:build windows || (darwin && !ios)

package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Use the client verifier and downloader against the final release artifacts.
// No installer is executed and no access to the private signing key is needed.
func TestWindowsReleaseCandidate(t *testing.T) {
	dir := os.Getenv("SNIPTICK_WINDOWS_CANDIDATE_DIR")
	if dir == "" {
		t.Skip("set SNIPTICK_WINDOWS_CANDIDATE_DIR to check a signed Windows feed")
	}
	key, err := os.ReadFile("scripts/windows-update-public.txt")
	if err != nil {
		t.Fatal(err)
	}
	pub := strings.TrimSpace(string(key))
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	r, err := findDesktopUpdate(t.Context(), "0.0.0", server.URL+"/update-windows.json", releaseManifest.hasWindowsAssets)
	if err != nil || len(r.Assets) != 2 {
		t.Fatalf("expected both Windows installers: %v", err)
	}
	notes, err := os.ReadFile("docs/release-notes-" + r.Tag + ".md")
	if err != nil || r.Body != string(notes) || strings.Contains(r.Body, "{{") {
		t.Fatalf("release notes mismatch: %v", err)
	}
	for _, lang := range []string{"en", "zh-CN"} {
		content := parseUpdateContent(releaseNotes(r, lang))
		if content.intro == "" || len(content.sections) == 0 {
			t.Fatalf("release notes do not render as structured content for %s", lang)
		}
	}
	for _, arch := range []string{"arm64", "amd64"} {
		for _, asset := range r.Assets {
			if asset.Name != windowsSetupName(r.Tag, arch) {
				continue
			}
			if !verifyWindowsAsset(r.Tag, arch, pub, asset) {
				t.Fatalf("untrusted %s", asset.Name)
			}
			if err := downloadUpdate(t.Context(), server.URL+"/"+asset.Name, asset, filepath.Join(t.TempDir(), asset.Name), func(float64) {}); err != nil {
				t.Fatal(err)
			}
			name := strings.TrimSuffix(asset.Name, "-setup.exe") + ".zip"
			z, err := zip.OpenReader(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			f, err := z.Open("SnipTick/SnipTick.exe")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data, err := io.ReadAll(f)
			if err != nil || !bytes.HasPrefix(data, []byte("MZ")) || bytes.Contains(data, []byte(pub)) {
				t.Fatalf("expected a manual-update portable executable in %s: %v", name, err)
			}
		}
	}
}
