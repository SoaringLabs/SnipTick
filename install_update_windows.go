package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Release builds may pin an Ed25519 update key. Portable or unpinned builds
// offer the release page but never execute unsigned downloaded content.
var windowsUpdateKey string

func handlePlatformArguments(args []string) bool {
	if len(args) > 1 && args[1] == "--quit" {
		id, err := instanceID()
		if err != nil || quitAndWait(id, 5*time.Second) != nil {
			os.Exit(1)
		}
		return true
	}
	if len(args) == 2 && args[1] == "--version" {
		fmt.Println(desktopVersion())
		return true
	}
	return false
}
func desktopUpdate(ctx context.Context, version string) (releaseManifest, error) {
	return findDesktopUpdate(ctx, version, windowsManifestURL, releaseManifest.hasWindowsAssets)
}
func localInstallation() bool {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return false
	}
	exe, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Clean(exe), filepath.Join(dir, "Programs", "SnipTick", "SnipTick.exe"))
}
func (r releaseManifest) desktopAsset() (releaseAsset, bool) {
	for _, a := range r.Assets {
		if verifyWindowsAsset(r.Tag, runtime.GOARCH, windowsUpdateKey, a) && localInstallation() {
			return a, true
		}
	}
	return releaseAsset{}, false
}
func installerCache() string {
	if app.prefsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(app.prefsPath), "Updates")
}
func pruneStagedInstallers() {
	dir := installerCache()
	if dir == "" {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "setup-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < time.Hour {
			continue
		}
		// Never sweep a directory tree, even under our own cache directory.
		path := filepath.Join(dir, entry.Name())
		_ = os.Remove(filepath.Join(path, "SnipTickSetup.exe"))
		_ = os.Remove(path)
	}
}
func stageReleaseUpdate(ctx context.Context, tag, version string, asset releaseAsset, progress func(float64)) (*stagedUpdate, error) {
	if err := requireNewerVersion(tag, version); err != nil {
		return nil, err
	}
	if !localInstallation() || !verifyWindowsAsset(tag, runtime.GOARCH, windowsUpdateKey, asset) {
		return nil, errReleaseManifest
	}
	root := installerCache()
	if root == "" {
		return nil, errors.New("Windows update cache unavailable")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "setup-")
	if err != nil {
		return nil, err
	}
	installer := filepath.Join(dir, "SnipTickSetup.exe")
	handedOff := false
	cleanup := func() {
		_ = os.Remove(installer)
		_ = os.Remove(dir)
	}
	defer func() {
		if !handedOff {
			cleanup()
		}
	}()
	if err = downloadUpdate(ctx, githubDownloadBase+tag+"/"+asset.Name, asset, installer, progress); err != nil {
		return nil, err
	}
	cmd := exec.Command(installer, "/S", "/UPGRADE")
	cmd.Dir = dir
	handedOff = true
	return &stagedUpdate{cmd: cmd, cleanup: cleanup}, nil
}
