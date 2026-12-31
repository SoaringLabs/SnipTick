package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

func hideWorkerConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
func installedCodex() (string, error) {
	// npm exposes a .cmd shim, but app-server is a native binary. Launch that
	// executable directly instead of involving cmd.exe and its argument parser.
	var roots []string
	if path, err := exec.LookPath("codex.exe"); err == nil && filepath.IsAbs(path) {
		return path, nil
	}
	if path, err := exec.LookPath("codex.cmd"); err == nil && filepath.IsAbs(path) {
		roots = append(roots, filepath.Dir(path))
	}
	home, _ := os.UserHomeDir()
	roots = append(roots, filepath.Join(os.Getenv("APPDATA"), "npm"), filepath.Join(home, ".local", "bin"), filepath.Join(home, ".cargo", "bin"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "resources"))
	arch, sub := "x86_64-pc-windows-msvc", "win32-x64"
	if runtime.GOARCH == "arm64" {
		arch, sub = "aarch64-pc-windows-msvc", "win32-arm64"
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		pkg := filepath.Join(root, "node_modules", "@openai", "codex")
		for _, path := range []string{
			filepath.Join(root, "codex.exe"), filepath.Join(pkg, "vendor", arch, "codex", "codex.exe"),
			filepath.Join(pkg, "node_modules", "@openai", "codex-"+sub, "vendor", arch, "codex", "codex.exe"),
			filepath.Join(filepath.Dir(pkg), "codex-"+sub, "vendor", arch, "codex", "codex.exe"),
		} {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", errAICodexMissing
}
