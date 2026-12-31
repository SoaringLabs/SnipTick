//go:build (darwin && !ios) || windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *snipTick) appearanceControl(c *ui.Context) {
	if dsSegmented(c, &a.prefs.Appearance, localized("Appearance Mode"), []dsSegment[appearanceMode]{
		{appearanceSystem, localized("Follow System")},
		{appearanceLight, localized("Light")},
		{appearanceDark, localized("Dark")},
	}) {
		a.status = ""
		if a.settings != nil {
			mygo.Theme.SetSource(mygo.ThemeSource(a.prefs.Appearance))
		}
		a.savePreferences()
	}
}
