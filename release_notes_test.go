package main

import (
	"strings"
	"testing"
)

func TestReleaseNotesSelectLanguage(t *testing.T) {
	body := strings.Join([]string{
		"# Release overview",
		"## English",
		"### Updates",
		"- Better screenshots.",
		"```text",
		"## 简体中文",
		"```",
		"## 简体中文",
		"- 改进截图。",
		"## Downloads",
		"ZIP",
	}, "\r\n")
	release := githubRelease{Tag: "v0.4.0", Body: body}

	wantEnglish := "### Updates\r\n- Better screenshots.\r\n```text\r\n## 简体中文\r\n```"
	for _, tc := range []struct {
		locale string
		want   string
	}{
		{locale: "en-GB", want: wantEnglish},
		{locale: "zh-Hans", want: "- 改进截图。"},
		{locale: "zh-CN", want: "- 改进截图。"},
		{locale: "de", want: wantEnglish},
	} {
		got := releaseNotes(release, tc.locale)
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.locale, got, tc.want)
		}
	}
}

func TestReleaseNotesUsesMatchingHistoricalEntry(t *testing.T) {
	for _, tc := range []struct {
		tag, locale, contains string
	}{
		{tag: "v0.3.1", locale: "zh-Hans", contains: "DMG 安装包"},
		{tag: "v0.3.1", locale: "en", contains: "DMG installer"},
		{tag: "v0.3.0", locale: "zh-Hans", contains: "首个开源版本"},
		{tag: "v0.3.0", locale: "en", contains: "first open-source release"},
		{tag: "0.2.0", locale: "zh-Hans", contains: "首个 GitHub Release"},
	} {
		notes := releaseNotes(githubRelease{Tag: tc.tag, Body: "Old unmarked notes"}, tc.locale)
		if !strings.Contains(notes, tc.contains) || strings.Contains(notes, "Old unmarked notes") ||
			strings.Contains(notes, "## v0.") {
			t.Errorf("%s %s: unexpected historical notes %q", tc.tag, tc.locale, notes)
		}
	}
}

func TestReleaseNotesDoesNotUseOtherLanguageOrVersion(t *testing.T) {
	release := githubRelease{Tag: "v999.0.0", Body: "## English\nEnglish only."}
	if got := releaseNotes(release, "zh-Hans"); got != "" {
		t.Errorf("got notes in another language or version: %q", got)
	}
}
