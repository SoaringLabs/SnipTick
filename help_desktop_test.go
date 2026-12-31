//go:build (darwin && !ios) || windows

package main

import "testing"

func TestWebsiteHelpRoutes(t *testing.T) {
	for locale, prefix := range map[string]string{"zh-Hans": "zh-CN/", "en": "", "": ""} {
		for _, path := range []string{"", "guide/", "guide/#install", "guide/#pins", "guide/#redact"} {
			if got := websiteURL(locale, path); got != "https://sniptick.soaring-labs.com/"+prefix+path {
				t.Errorf("websiteURL(%q,%q) = %q", locale, path, got)
			}
		}
	}
}
