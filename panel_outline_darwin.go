//go:build darwin && !ios

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// AppKit already composites the transparent gutters and soft card shadows.
type panelOutline struct{}

func beginPanelOutline(*ui.Context, *mygo.Window) *panelOutline { return nil }
func (*panelOutline) add(ui.Rect, float32)                      {}
func (*panelOutline) submit()                                   {}
