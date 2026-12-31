package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// Windows language packs are optional. Keep the font used for translation
// menus, recognized text and annotation export private and offline.
//
//go:embed assets/windows/SnipTickUI.ttf
var fallbackUI []byte

var (
	desktopFont string
	dsFontMono  = "Cascadia Mono, Consolas, monospace, Microsoft YaHei UI"
)

func prepareWindowsFonts() {
	root, _ := windows.GetWindowsDirectory()
	has := func(names ...string) bool {
		for _, name := range names {
			if root != "" {
				if _, err := os.Stat(filepath.Join(root, "Fonts", name)); err == nil {
					return true
				}
			}
		}
		return false
	}
	hasHan := has("msyh.ttc", "msyh.ttf")
	complete := hasHan && has("msjh.ttc", "msjh.ttf") && has("YuGothM.ttc", "meiryo.ttc") && has("malgun.ttf")
	private := false
	if !complete {
		if err := ui.RegisterFont(fallbackUI, "SnipTick UI"); err != nil {
			log.Printf("could not register the offline UI font: %v", err)
		} else {
			private = true
		}
	}
	selectWindowsFonts(hasHan, private)
}

func selectWindowsFonts(hasHan, private bool) {
	const native = "Microsoft YaHei UI, Microsoft YaHei, Microsoft JhengHei UI, Yu Gothic UI, Malgun Gothic"
	const symbols = ", Segoe UI Symbol"
	desktopFont = "system-ui, " + native
	dsFontMono = "Cascadia Mono, Consolas, monospace, " + native
	if private {
		desktopFont += ", SnipTick UI"
		dsFontMono += ", SnipTick UI"
		if windowsChinese && !hasHan {
			desktopFont = "SnipTick UI, system-ui"
			dsFontMono = "SnipTick UI, Consolas, monospace"
		}
	}
	desktopFont += symbols
}

// The full-screen editor has its own material and palette. It still needs
// the same script coverage as the settings, text and translation windows.
func captureContent(view func(*ui.Context)) *ui.Content {
	return ui.View(func(c *ui.Context) {
		if desktopFont != "" {
			theme := *c.Theme()
			theme.Font = desktopFont
			c.SetTheme(&theme)
		}
		view(c)
	})
}
