//go:build darwin && !ios

package main

/*
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>

static int snipTickSwapBundles(const char *staged, const char *installed) {
	if (renamex_np(staged, installed, RENAME_SWAP) == 0) return 0;
	return errno;
}
*/
import "C"

import (
	"archive/zip"
	"context"

	"debug/macho"
	"errors"
	"fmt"
	"log"

	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const updateStagePrefix = ".sniptick-update-"

// Require the same notarized Developer ID identity as the public SnipTick release.
const releaseSignature = `identifier "` + productionBundleID + `" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "45JA4GW37W" and notarized`

func stageReleaseUpdate(ctx context.Context, tag, installedVersion string, asset releaseAsset, progress func(float64)) (*stagedUpdate, error) {
	if err := requireNewerVersion(tag, installedVersion); err != nil {
		return nil, err
	}
	executable, target, err := runningAppBundle()
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(filepath.Dir(target), updateStagePrefix)
	if err != nil {
		return nil, err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.RemoveAll(work)
		}
	}()

	archive := filepath.Join(work, "update.zip")
	if err := downloadUpdate(ctx, githubDownloadBase+tag+"/"+asset.Name, asset, archive, progress); err != nil {
		return nil, err
	}
	if err := validateUpdateArchive(archive); err != nil {
		return nil, err
	}
	if err := runUpdateTool(ctx, "/usr/bin/ditto", "-x", "-k", archive, work); err != nil {
		return nil, err
	}
	if err := verifyUpdateBundle(ctx, filepath.Join(work, "SnipTick.app"), tag); err != nil {
		return nil, err
	}

	// Install only after the old app quits, so the new process can register
	// its global shortcut immediately and Launch Services reopens the same path.
	helper := exec.Command(executable, "--install-staged-update", strconv.Itoa(os.Getpid()), work, tag)
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	handedOff = true
	return &stagedUpdate{cmd: helper, cleanup: func() { _ = os.RemoveAll(work) }}, nil
}

func validateUpdateArchive(archive string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	var uncompressed uint64
	for _, file := range reader.File {
		name := strings.TrimSuffix(file.Name, "/")
		if path.Clean(name) != name || strings.Contains(name, "\\") ||
			(name != "SnipTick.app" && !strings.HasPrefix(name, "SnipTick.app/")) ||
			(!file.Mode().IsRegular() && !file.Mode().IsDir()) {
			return fmt.Errorf("unexpected ZIP entry %q", file.Name)
		}
		const maxUncompressed = 256 << 20
		if file.UncompressedSize64 > maxUncompressed-uncompressed {
			return errors.New("update archive expands beyond the supported size")
		}
		uncompressed += file.UncompressedSize64
	}
	return nil
}

func verifyUpdateBundle(ctx context.Context, bundle, tag string) error {
	if err := runUpdateTool(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", "--test-requirement", "="+releaseSignature, bundle); err != nil {
		return err
	}
	expected, err := releaseVersion(tag)
	if err != nil {
		return err
	}
	actual, err := bundleVersion(ctx, bundle)
	if err != nil {
		return err
	}
	if actual != expected {
		return errors.New("update bundle version does not match its release")
	}
	executable := filepath.Join(bundle, "Contents", "MacOS", "SnipTick")
	switch runtime.GOARCH {
	case "arm64":
		return verifyUpdateArchitecture(executable, macho.CpuArm64)
	case "amd64":
		return verifyUpdateArchitecture(executable, macho.CpuAmd64)
	default:
		return errors.New("unsupported update architecture")
	}
}

func verifyUpdateArchitecture(executable string, expected macho.Cpu) error {
	universal, err := macho.OpenFat(executable)
	if err == nil {
		defer universal.Close()
		for _, arch := range universal.Arches {
			if arch.Cpu == expected && arch.File.Cpu == expected {
				return nil
			}
		}
		return errors.New("update bundle is missing the current architecture")
	}
	if !errors.Is(err, macho.ErrNotFat) {
		return err
	}

	file, err := macho.Open(executable)
	if err != nil {
		return err
	}
	defer file.Close()
	if file.Cpu != expected {
		return errors.New("update bundle is for a different architecture")
	}
	return nil
}

func bundleVersion(ctx context.Context, bundle string) ([3]uint64, error) {
	output, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	if err != nil {
		return [3]uint64{}, err
	}
	return releaseVersion(strings.TrimSpace(string(output)))
}

func runningAppBundle() (executable, bundle string, err error) {
	if isDevelopmentBuild() {
		return "", "", errors.New("release updates are unavailable in SnipTick Dev")
	}
	executable, err = os.Executable()
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err != nil {
		return "", "", err
	}
	bundle = filepath.Dir(filepath.Dir(filepath.Dir(executable)))
	if filepath.Ext(bundle) != ".app" || executable != filepath.Join(bundle, "Contents", "MacOS", "SnipTick") {
		return "", "", errors.New("updates require an installed SnipTick app bundle")
	}
	return executable, bundle, nil
}

func finishStagedUpdate(parentPID, work, tag string) error {
	pid, err := strconv.Atoi(parentPID)
	if err != nil || pid < 2 {
		return errors.New("invalid update parent process")
	}
	_, target, err := runningAppBundle()
	if err != nil {
		return err
	}
	work = filepath.Clean(work)
	if filepath.Dir(work) != filepath.Dir(target) || !strings.HasPrefix(filepath.Base(work), updateStagePrefix) {
		return errors.New("invalid update staging directory")
	}
	info, err := os.Lstat(work)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("unsafe update staging directory")
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(work)
		}
	}()
	targetInfo, err := os.Stat(target)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for syscall.Kill(pid, 0) == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	currentInfo, err := os.Stat(target)
	if err != nil || !os.SameFile(currentInfo, targetInfo) {
		return errors.New("installed bundle changed while preparing the update")
	}
	staged := filepath.Join(work, "SnipTick.app")
	if err := verifyUpdateBundle(ctx, staged, tag); err != nil {
		return errors.Join(err, reopenUpdatedApp(target, "--update-install-failed"))
	}
	current, err := bundleVersion(ctx, target)
	if err != nil {
		return errors.Join(err, reopenUpdatedApp(target, "--update-install-failed"))
	}
	next, _ := releaseVersion(tag)
	if slices.Compare(next[:], current[:]) <= 0 {
		return errors.Join(errors.New("installed version is already up to date"), reopenUpdatedApp(target, "--update-install-failed"))
	}
	if err := swapUpdateBundles(staged, target); err != nil {
		return errors.Join(err, reopenUpdatedApp(target, "--update-install-failed"))
	}
	if err := reopenUpdatedApp(target, ""); err != nil {
		if rollbackErr := swapUpdateBundles(staged, target); rollbackErr != nil {
			keepBackup = true
			return errors.Join(err, rollbackErr)
		}
		return errors.Join(err, reopenUpdatedApp(target, "--update-install-failed"))
	}
	return nil
}

func swapUpdateBundles(staged, installed string) error {
	source, target := C.CString(staged), C.CString(installed)
	defer C.free(unsafe.Pointer(source))
	defer C.free(unsafe.Pointer(target))
	if errno := C.snipTickSwapBundles(source, target); errno != 0 {
		return syscall.Errno(errno)
	}
	return nil
}

func reopenUpdatedApp(bundle, arg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := []string{"-n"}
	for _, key := range []string{"HOME", "TMPDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			args = append(args, "--env", key+"="+value)
		}
	}
	args = append(args, bundle)
	if arg != "" {
		args = append(args, "--args", arg)
	}
	return runUpdateTool(ctx, "/usr/bin/open", args...)
}

func runUpdateTool(ctx context.Context, executable string, args ...string) error {
	output, err := exec.CommandContext(ctx, executable, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(executable), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func handlePlatformArguments(args []string) bool {
	if len(args) != 5 || args[1] != "--install-staged-update" {
		return false
	}
	if err := finishStagedUpdate(args[2], args[3], args[4]); err != nil {
		log.Printf("finish update: %v", err)
	}
	return true
}
func desktopUpdate(ctx context.Context, version string) (releaseManifest, error) {
	return findUpdate(ctx, version, updateManifestURL)
}
func (r releaseManifest) desktopAsset() (releaseAsset, bool) { return r.macOSAsset(runtime.GOARCH) }
