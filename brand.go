package main

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/logo-128.png
var logoIconPNG []byte

//go:embed assets/tray-icon.png
var trayIconPNG []byte

var (
	brandLogoOnce   sync.Once
	brandLogoBitmap *ui.Bitmap
)

func trayIcon() []byte {
	return trayIconPNG
}

func appLogoBitmap() *ui.Bitmap {
	brandLogoOnce.Do(func() {
		bmp, err := ui.DecodeBitmap(logoIconPNG)
		if err == nil {
			brandLogoBitmap = bmp
		}
	})
	return brandLogoBitmap
}
