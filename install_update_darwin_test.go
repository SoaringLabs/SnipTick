//go:build darwin && !ios

package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSelectUpdateAsset(t *testing.T) {
	asset := releaseAsset{Name: "SnipTick-v0.3.0-macos-arm64.zip", Size: 1234}
	release := githubRelease{Tag: "v0.3.0", Assets: []releaseAsset{
		{Name: "SnipTick-v0.3.0-macos-amd64.zip", Size: 4321},
		asset,
	}}
	if pkg, ok := release.macOSAsset("arm64"); !ok || pkg != asset {
		t.Fatalf("selected %v, available %v", pkg, ok)
	}
	if _, ok := release.macOSAsset("unsupported"); ok {
		t.Fatal("selected an asset for an unsupported architecture")
	}
}

func TestDownloadUpdateVerifiesSizeAndDigest(t *testing.T) {
	const content = "test payload"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, content)
	}))
	defer server.Close()

	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
	for _, tc := range []struct {
		name, digest string
		size         int64
		wantOK       bool
	}{
		{name: "verified", digest: digest, size: int64(len(content)), wantOK: true},
		{name: "wrong digest", digest: digest + "0", size: int64(len(content))},
		{name: "wrong size", digest: digest, size: int64(len(content) + 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "release.zip")
			complete := false
			err := downloadUpdate(t.Context(), server.URL, releaseAsset{Size: tc.size, Digest: tc.digest}, target, func(value float64) {
				complete = value == 1
			})
			if (err == nil) != tc.wantOK || complete != tc.wantOK {
				t.Fatalf("download error %v, complete %t, want success %t", err, complete, tc.wantOK)
			}
		})
	}
}

func TestValidateUpdateArchive(t *testing.T) {
	for _, tc := range []struct {
		name, entry string
		mode        os.FileMode
		wantOK      bool
	}{
		{name: "signed bundle layout", entry: "SnipTick.app/Contents/Info.plist", mode: 0644, wantOK: true},
		{name: "outside bundle", entry: "readme", mode: 0644},
		{name: "noncanonical path", entry: "SnipTick.app/Contents/../Info.plist", mode: 0644},
		{name: "symlink", entry: "SnipTick.app/Contents/Example", mode: os.ModeSymlink | 0777},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := os.Create(filepath.Join(t.TempDir(), "release.zip"))
			if err != nil {
				t.Fatal(err)
			}
			writer := zip.NewWriter(file)
			header := &zip.FileHeader{Name: tc.entry}
			header.SetMode(tc.mode)
			if _, err := writer.CreateHeader(header); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			if err := validateUpdateArchive(file.Name()); (err == nil) != tc.wantOK {
				t.Fatalf("archive error %v, want success %t", err, tc.wantOK)
			}
		})
	}
}

func TestSwapUpdateBundlesIsReversible(t *testing.T) {
	root := t.TempDir()
	staged := filepath.Join(root, "staged.app")
	installed := filepath.Join(root, "installed.app")
	for _, bundle := range []string{staged, installed} {
		if err := os.Mkdir(bundle, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bundle, "marker"), []byte(filepath.Base(bundle)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, expected := range []string{"staged.app", "installed.app"} {
		if err := swapUpdateBundles(staged, installed); err != nil {
			t.Fatal(err)
		}
		marker, err := os.ReadFile(filepath.Join(installed, "marker"))
		if err != nil || string(marker) != expected {
			t.Fatalf("installed contents %q, error %v, want %s", marker, err, expected)
		}
	}
}
