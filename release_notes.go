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

// Only split the plain release template. Preserve rich or historical notes
// verbatim for the Markdown renderer instead of losing links or nested lists.
type updateContent struct {
	intro, markdown string
	sections        []updateSection
}
type updateSection struct {
	name  string
	items []updateItem
}
type updateItem struct{ title, detail string }

func parseUpdateContent(notes string) updateContent {
	fallback := updateContent{markdown: notes}
	var out updateContent
	var group *updateSection
	for _, line := range strings.Split(notes, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			return fallback
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if name, ok := strings.CutPrefix(line, "### "); ok {
			if (group != nil && len(group.items) == 0) || len([]rune(name)) > 18 || strings.ContainsAny(name, "*[]<`_") {
				return fallback
			}
			out.sections = append(out.sections, updateSection{name: strings.TrimSpace(name)})
			group = &out.sections[len(out.sections)-1]
			continue
		}
		if group == nil {
			if out.intro != "" || strings.HasPrefix(line, "- ") || strings.ContainsAny(line, "#*[]<`_") {
				return fallback
			}
			out.intro = line
			continue
		}
		detail, ok := strings.CutPrefix(line, "- ")
		if !ok {
			return fallback
		}
		var title string
		if bold, ok := strings.CutPrefix(detail, "**"); ok {
			title, detail, ok = strings.Cut(bold, "**")
			if !ok {
				return fallback
			}
			title = strings.TrimSuffix(strings.TrimSuffix(title, "。"), ".")
			detail = strings.TrimSpace(detail)
		}
		if strings.ContainsAny(title+detail, "*[]<`_") || title+detail == "" {
			return fallback
		}
		group.items = append(group.items, updateItem{title, detail})
	}
	if group == nil || len(group.items) == 0 {
		return fallback
	}
	return out
}
