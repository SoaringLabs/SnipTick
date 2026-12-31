//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func hideWorkerConsole(*exec.Cmd) {}
func installedCodex() (string, error) {
	if path, err := exec.LookPath("codex"); err == nil && filepath.IsAbs(path) {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{
		filepath.Join(home, ".local/bin/codex"), filepath.Join(home, ".npm-global/bin/codex"),
		filepath.Join(home, ".cargo/bin/codex"), "/opt/homebrew/bin/codex", "/usr/local/bin/codex",
		"/Applications/Codex.app/Contents/Resources/codex", "/Applications/ChatGPT.app/Contents/Resources/codex",
	} {
		if !filepath.IsAbs(path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path, nil
		}
	}
	return "", errAICodexMissing
}
