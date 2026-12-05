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

func releaseNotes(release githubRelease, locale string) string {
	heading, changelog := "English", englishChangelog
	if i18n.Match([]string{locale}, []string{"zh-Hans", "en"}) == "zh-Hans" {
		heading, changelog = "简体中文", chineseChangelog
	}

	notes := releaseNotesSection(release.Body, func(section string) bool {
		return section == heading
	})
	if notes != "" {
		return notes
	}

	// Older releases predate the language headings. Use the local entry for
	// the exact release if one exists, keeping the same language.
	tag := "v" + strings.TrimPrefix(release.Tag, "v")
	return releaseNotesSection(changelog, func(section string) bool {
		suffix, found := strings.CutPrefix(section, tag)
		return found && (suffix == "" || strings.HasPrefix(suffix, " ") || strings.HasPrefix(suffix, "（"))
	})
}

func releaseNotesSection(source string, matches func(heading string) bool) string {
	doc := parser.Parse(source)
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
