//go:build (darwin && !ios) || windows

package main

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/provider-logos/codex-color.svg
var codexLogoSVG []byte

//go:embed assets/provider-logos/openai.svg
var openAILogoSVG []byte

//go:embed assets/provider-logos/gemini-color.svg
var geminiLogoSVG []byte

//go:embed assets/provider-logos/anthropic.svg
var anthropicLogoSVG []byte

//go:embed assets/provider-logos/deepseek-color.svg
var deepSeekLogoSVG []byte

var aiProviderLogos = map[string]*ui.SVG{
	"codex":     ui.MustParseSVG(codexLogoSVG),
	"openai":    ui.MustParseSVG(openAILogoSVG),
	"gemini":    ui.MustParseSVG(geminiLogoSVG),
	"anthropic": ui.MustParseSVG(anthropicLogoSVG),
	"deepseek":  ui.MustParseSVG(deepSeekLogoSVG),
}

var customAPIIcon = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path d="m8 6-6 6 6 6m8-12 6 6-6 6m-2-14-4 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
))

func aiProviderIcon(c *ui.Context, id string) {
	logo := aiProviderLogos[id]
	if logo == nil {
		logo = customAPIIcon
	}
	theme := c.Theme()
	ui.Row(c).Size(22, 22).Shrink(0).Radius(6).Center().AccessHidden(true).
		Background(theme.Surface.Mix(theme.Text, 0.05)).Children(func() {
		ui.Image(c, logo).Size(17, 17).Fit(ui.Contain).TextColor(theme.Text).AccessHidden(true)
	})
}

func aiConnectionLogo(conn aiConnection) string {
	if conn.Protocol == aiCodex {
		return "codex"
	}
	if preset, ok := presetForConnection(conn); ok {
		return preset.logo
	}
	return ""
}
