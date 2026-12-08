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
	"crypto/sha256"
	"debug/macho"
	"errors"
	"fmt"
	"io"
	"net/http"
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

func stageReleaseUpdate(ctx context.Context, tag, installedVersion string, asset releaseAsset, progress func(float64)) error {
	if err := requireNewerVersion(tag, installedVersion); err != nil {
		return err
	}
	executable, target, err := runningAppBundle()
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(target), updateStagePrefix)
	if err != nil {
		return err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.RemoveAll(work)
		}
	}()

	archive := filepath.Join(work, "update.zip")
	if err := downloadUpdate(ctx, githubDownloadBase+tag+"/"+asset.Name, asset, archive, progress); err != nil {
		return err
	}
	if err := validateUpdateArchive(archive); err != nil {
		return err
	}
	if err := runUpdateTool(ctx, "/usr/bin/ditto", "-x", "-k", archive, work); err != nil {
		return err
	}
	if err := verifyUpdateBundle(ctx, filepath.Join(work, "SnipTick.app"), tag); err != nil {
		return err
	}

	// Install only after the old app quits, so the new process can register
	// its global shortcut immediately and Launch Services reopens the same path.
	helper := exec.Command(executable, "--install-staged-update", strconv.Itoa(os.Getpid()), work, tag)
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := helper.Start(); err != nil {
		return err
	}
	handedOff = true
	_ = helper.Process.Release()
	return nil
}

func downloadUpdate(ctx context.Context, url string, asset releaseAsset, dest string, progress func(float64)) error {
	if asset.Size <= 0 || asset.Size > 128<<20 {
		return errors.New("unsupported update size")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.Scheme != "https" {
			return errors.New("invalid update download redirect")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || (res.ContentLength >= 0 && res.ContentLength != asset.Size) {
		return fmt.Errorf("unexpected update download response (HTTP %d)", res.StatusCode)
	}

	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	writer := &updateDownload{Writer: io.MultiWriter(file, digest), total: asset.Size, progress: progress}
	count, err := io.Copy(writer, io.LimitReader(res.Body, asset.Size+1))
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if count != asset.Size {
		return errors.New("incomplete update download")
	}
	if asset.Digest != "" && !strings.EqualFold(asset.Digest, fmt.Sprintf("sha256:%x", digest.Sum(nil))) {
		return errors.New("update digest mismatch")
	}
	progress(1)
	return nil
}

type updateDownload struct {
	io.Writer
	total, received int64
	lastFrame       time.Time
	progress        func(float64)
}

func (d *updateDownload) Write(data []byte) (int, error) {
	n, err := d.Writer.Write(data)
	d.received += int64(n)
	if d.received < d.total && time.Since(d.lastFrame) >= 80*time.Millisecond {
		d.lastFrame = time.Now()
		d.progress(float64(d.received) / float64(d.total))
	}
	return n, err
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

func requireNewerVersion(tag, installed string) error {
	next, err := releaseVersion(tag)
	if err != nil {
		return err
	}
	current, err := releaseVersion(installed)
	if err != nil {
		return err
	}
	if slices.Compare(next[:], current[:]) <= 0 {
		return errors.New("update release is not newer than the installed version")
	}
	return nil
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
