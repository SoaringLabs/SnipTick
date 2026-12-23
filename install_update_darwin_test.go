//go:build darwin && !ios

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSelectUpdateAsset(t *testing.T) {
	const tag = "v0.4.0"
	arm := releaseAsset{Name: "SnipTick-v0.4.0-macos-arm64.zip", Size: 1234}
	intel := releaseAsset{Name: "SnipTick-v0.4.0-macos-amd64.zip", Size: 4321}
	universal := releaseAsset{Name: "SnipTick-v0.4.0-macos-universal.zip", Size: 5555}
	oversized := releaseAsset{Name: universal.Name, Size: (128 << 20) + 1}
	installer := releaseAsset{Name: "SnipTick-v0.4.0-macos-universal.dmg", Size: 5555}
	for _, tc := range []struct {
		name, architecture string
		assets             []releaseAsset
		want               releaseAsset
	}{
		{"prefer universal on Apple silicon", "arm64", []releaseAsset{arm, universal}, universal},
		{"prefer universal on Intel", "amd64", []releaseAsset{intel, universal}, universal},
		{"legacy Apple silicon", "arm64", []releaseAsset{intel, arm}, arm},
		{"legacy Intel", "amd64", []releaseAsset{arm, intel}, intel},
		{"oversized universal", "arm64", []releaseAsset{oversized, arm}, arm},
		{"only installer", "arm64", []releaseAsset{installer}, releaseAsset{}},
		{"only another architecture", "arm64", []releaseAsset{intel}, releaseAsset{}},
		{"unsupported architecture", "unsupported", []releaseAsset{universal}, releaseAsset{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := releaseManifest{Tag: tag, Assets: tc.assets}
			if got, ok := release.macOSAsset(tc.architecture); got != tc.want || ok != (tc.want != (releaseAsset{})) {
				t.Fatalf("selected %v, available %t, want %v", got, ok, tc.want)
			}
		})
	}
}

func TestVerifyUpdateArchitecture(t *testing.T) {
	arm := writeUpdateMachO(t, macho.CpuArm64)
	intel := writeUpdateMachO(t, macho.CpuAmd64)
	universal := writeUpdateMachO(t, macho.CpuArm64, macho.CpuAmd64)
	for _, tc := range []struct {
		name, executable string
		expected         macho.Cpu
		wantOK           bool
	}{
		{"universal on Apple silicon", universal, macho.CpuArm64, true},
		{"universal on Intel", universal, macho.CpuAmd64, true},
		{"single Apple silicon", arm, macho.CpuArm64, true},
		{"single Intel", intel, macho.CpuAmd64, true},
		{"wrong architecture", arm, macho.CpuAmd64, false},
		{"missing from universal", universal, macho.Cpu386, false},
		{"missing file", filepath.Join(t.TempDir(), "missing"), macho.CpuArm64, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifyUpdateArchitecture(tc.executable, tc.expected); (err == nil) != tc.wantOK {
				t.Fatalf("architecture error %v, want success %t", err, tc.wantOK)
			}
		})
	}
}

func writeUpdateMachO(t *testing.T, cpus ...macho.Cpu) string {
	t.Helper()
	var contents bytes.Buffer
	write := func(order binary.ByteOrder, value any) {
		t.Helper()
		if err := binary.Write(&contents, order, value); err != nil {
			t.Fatal(err)
		}
	}
	const machHeaderSize = 32
	if len(cpus) > 1 {
		write(binary.BigEndian, macho.MagicFat)
		write(binary.BigEndian, uint32(len(cpus)))
		offset := uint32(contents.Len() + len(cpus)*binary.Size(macho.FatArchHeader{}))
		for _, cpu := range cpus {
			write(binary.BigEndian, macho.FatArchHeader{Cpu: cpu, Offset: offset, Size: machHeaderSize})
			offset += machHeaderSize
		}
	}
	for _, cpu := range cpus {
		write(binary.LittleEndian, macho.FileHeader{Magic: macho.Magic64, Cpu: cpu, Type: macho.TypeExec})
		write(binary.LittleEndian, uint32(0)) // The 64-bit header's reserved word.
	}
	executable := filepath.Join(t.TempDir(), "SnipTick")
	if err := os.WriteFile(executable, contents.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return executable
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

// Run for each target against final, notarized artifacts before publishing.
// Serve only the local candidates and never replace the installed application.
func TestSplitReleaseCandidate(t *testing.T) {
	dir := os.Getenv("SNIPTICK_CANDIDATE_DIR")
	if dir == "" {
		t.Skip("set SNIPTICK_CANDIDATE_DIR to verify signed release artifacts")
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	ctx := t.Context()
	release, err := findUpdate(ctx, "0.6.0", server.URL+"/update.json")
	if err != nil {
		t.Fatal(err)
	}
	asset, ok := release.macOSAsset(runtime.GOARCH)
	if !ok || asset.Name != "SnipTick-"+release.Tag+"-macos-"+runtime.GOARCH+".zip" {
		t.Fatalf("wrong asset for %s: %s", runtime.GOARCH, asset.Name)
	}
	work := t.TempDir()
	archive := filepath.Join(work, "update.zip")
	if err := downloadUpdate(ctx, server.URL+"/"+asset.Name, asset, archive, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if err := validateUpdateArchive(archive); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateTool(ctx, "/usr/bin/ditto", "-x", "-k", archive, work); err != nil {
		t.Fatal(err)
	}
	if err := verifyUpdateBundle(ctx, filepath.Join(work, "SnipTick.app"), release.Tag); err != nil {
		t.Fatal(err)
	}
	if old := os.Getenv("SNIPTICK_UNIVERSAL_ZIP"); old != "" {
		testUniversalReplacement(t, old, work, release.Tag)
	}
}

// Exercise the original signed helper on an isolated copy. Only opt in on a
// desktop session where launching a second SnipTick instance is appropriate.
func testUniversalReplacement(t *testing.T, old, work, tag string) {
	t.Helper()
	ctx := t.Context()
	// The helper resolves its executable through /var -> /private/var before
	// requiring the staging directory to be a sibling of the running bundle.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := validateUpdateArchive(old); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateTool(ctx, "/usr/bin/ditto", "-x", "-k", old, root); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "SnipTick.app")
	exe := filepath.Join(app, "Contents", "MacOS", "SnipTick")
	if err := verifyUpdateBundle(ctx, app, "v0.6.0"); err != nil {
		t.Fatal(err)
	}
	for _, cpu := range []macho.Cpu{macho.CpuArm64, macho.CpuAmd64} {
		if err := verifyUpdateArchitecture(exe, cpu); err != nil {
			t.Fatal(err)
		}
	}
	stage, err := os.MkdirTemp(root, updateStagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(work, "SnipTick.app"), filepath.Join(stage, "SnipTick.app")); err != nil {
		t.Fatal(err)
	}
	cpu := map[string]string{"arm64": "arm64", "amd64": "x86_64"}[runtime.GOARCH]
	parent := exec.CommandContext(ctx, "/bin/sleep", "1")
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	go parent.Wait()
	cmd := exec.CommandContext(ctx, "/usr/bin/arch", "-"+cpu, exe,
		"--install-staged-update", strconv.Itoa(parent.Process.Pid), stage, tag)
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TMPDIR="+t.TempDir())
	// The reopened app may inherit the helper's output descriptors.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	// Match the exact temporary executable, never another installed copy.
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		time.Sleep(250 * time.Millisecond)
		out, err := exec.CommandContext(ctx, "/bin/ps", "-axww", "-o", "pid=,args=").Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			pid, args, ok := strings.Cut(strings.TrimSpace(line), " ")
			if !ok || strings.TrimSpace(args) != exe {
				continue
			}
			id, err := strconv.Atoi(pid)
			if err != nil {
				t.Fatal(err)
			}
			process, err := os.FindProcess(id)
			if err != nil {
				t.Fatal(err)
			}
			defer process.Signal(syscall.SIGTERM)
			if err := verifyUpdateBundle(ctx, app, tag); err != nil {
				t.Fatal(err)
			}
			arch, err := exec.CommandContext(ctx, "/usr/bin/lipo", "-archs", exe).Output()
			if err != nil || strings.TrimSpace(string(arch)) != cpu {
				t.Fatalf("unexpected installed architectures %q: %v", arch, err)
			}
			t.Logf("v0.6.0 Universal replaced and relaunched as %s %s (PID %d)", tag, cpu, id)
			return
		}
	}
	t.Fatal("updated application did not relaunch")
}
