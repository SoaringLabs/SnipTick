package main

import (
	_ "embed"
	"strings"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui/markdown/parser"
)

//go:embed CHANGELOG.md
var chineseChangelog string

//go:embed CHANGELOG.en.md
var englishChangelog string

func releaseNotes(release releaseManifest, locale string) string {
	language, heading, changelog := "en", "English", englishChangelog
	if i18n.Match([]string{locale}, []string{"zh-Hans", "en"}) == "zh-Hans" {
		language, heading, changelog = "zh-Hans", "简体中文", chineseChangelog
	}

	doc := parser.Parse(release.Body)
	if notes := markedReleaseNotes(doc, language); notes != "" {
		return notes
	}
	notes := releaseNotesSection(doc, func(section string) bool {
		return section == heading
	})
	if notes != "" {
		return notes
	}

	// Older releases may have no language sections. Use the local entry for
	// the exact release if one exists, keeping the same language.
	tag := "v" + strings.TrimPrefix(release.Tag, "v")
	return releaseNotesSection(parser.Parse(changelog), func(section string) bool {
		suffix, found := strings.CutPrefix(section, tag)
		return found && (suffix == "" || strings.HasPrefix(suffix, " ") || strings.HasPrefix(suffix, "（"))
	})
}

func markedReleaseNotes(doc *parser.Document, language string) string {
	source := doc.Source()
	opening := "<!-- sniptick-release-notes:" + language + " -->"
	start := -1
	for i := range doc.Children(0) {
		block := doc.Block(i)
		if block.Kind != parser.HTMLBlock {
			continue
		}
		switch strings.TrimSpace(source[block.Start:block.End]) {
		case opening:
			start = block.End
		case "<!-- sniptick-release-notes:en -->", "<!-- sniptick-release-notes:zh-Hans -->":
			start = -1
		case "<!-- sniptick-release-notes:end -->":
			if start >= 0 {
				return strings.TrimSpace(source[start:block.Start])
			}
		}
	}
	return ""
}

func releaseNotesSection(doc *parser.Document, matches func(heading string) bool) string {
	source := doc.Source()
	start := -1
	for i := range doc.Children(0) {
		block := doc.Block(i)
		if block.Kind != parser.Heading || block.Level > 2 {
			continue
		}
		if start >= 0 {
			return strings.TrimSpace(source[start:block.Start])
		}
		heading := strings.TrimSpace(source[block.Start:block.End])
		if block.Level == 2 && matches(strings.TrimSpace(strings.TrimPrefix(heading, "##"))) {
			start = block.End
		}
	}
	if start >= 0 {
		return strings.TrimSpace(source[start:])
	}
	return ""
}
