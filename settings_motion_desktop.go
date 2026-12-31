//go:build (darwin && !ios) || windows

package main

import (
	"time"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

type settingsMotion struct {
	player *kubai.Player
	start  time.Time
	raw    string
	icon   *ui.SVG
}

type settingsIcon func() *kubai.Player

// Keep the player on the owning row. Its label distinguishes rows reused
// at the same position when switching pages.
func drawSettingsIcon(c *ui.Context, owner ui.Element, label string, create settingsIcon, slot, size float32) {
	motion := ui.Local(owner, label, func() settingsMotion { return settingsMotion{player: create()} })
	icon := motion.frame(c.Now(), owner.Hovered() && !owner.IsDisabled(), c.Preferences().ReduceMotion)
	if motion.player.Running() {
		c.AnimationFrame()
	}
	// ui.Icon flattens Layered artwork to a single foreground mask.
	inset := (slot - size) / 2
	ui.Box(c).Size(slot, slot).Shrink(0).IgnoreInput(true).AccessHidden(true).Children(func() {
		ui.Image(c, icon).Absolute().Left(inset).Top(inset).Size(size, size).Fit(ui.Contain).IgnoreInput(true).AccessHidden(true)
	})
}

func (m *settingsMotion) frame(now time.Time, hover, reduced bool) *ui.SVG {
	if m.start.IsZero() {
		m.start = now
	}
	ms := float64(now.Sub(m.start)) / float64(time.Millisecond)
	raw := m.player.Frame(ms)
	m.player.Hover(ms, hover)
	if reduced && m.player.Running() {
		// Advance the local clock too, so a subsequent toggle of the
		// system preference never leaves playback waiting for real time.
		m.start = m.start.Add(-460 * time.Millisecond)
		raw = m.player.Frame(ms + 460)
	}
	if raw != m.raw {
		m.icon = ui.MustParseSVG([]byte(raw))
		m.raw = raw
	}
	return m.icon
}

// The whole button drives hover, including the label and padding.
func drawActionIcon(c *ui.Context, button ui.Element, icon *line.Icon, size float32, color ui.Color) ui.Element {
	return icon.View(c, line.Options{
		Size: size, Color: color, Still: true,
		Hovered: button.Hovered() && !button.IsDisabled(),
	}).Shrink(0).IgnoreInput(true).AccessHidden(true)
}
