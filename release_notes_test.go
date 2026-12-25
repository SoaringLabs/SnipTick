package main

import (
	"os"
	"strings"
	"testing"
)

func TestReleaseNotesSelectMarkedLanguage(t *testing.T) {
	body, err := os.ReadFile("testdata/update-preview.md")
	if err != nil {
		t.Fatal(err)
	}
	release := releaseManifest{
		Tag:  "v0.4.0",
		Body: strings.ReplaceAll(string(body)+"\n## English\nLegacy notes.\n", "\n", "\r\n"),
	}
	for _, tc := range []struct {
		locale, intro, headings, otherLanguage string
	}{
		{"en-GB", "SnipTick 0.4.0 adds", "### New\r\n\r\n- **Screenshot redaction.**", "截图打码"},
		{"zh-CN", "SnipTick 0.4.0 新增", "### 新增\r\n\r\n- **截图打码。**", "Screenshot redaction"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			notes := releaseNotes(release, tc.locale)
			if !strings.HasPrefix(notes, tc.intro) || !strings.Contains(notes, tc.headings) {
				t.Fatalf("notes did not preserve localized Markdown: %q", notes)
			}
			for _, excluded := range []string{tc.otherLanguage, "Download for Mac", "Install / 安装", "sniptick-release-notes:", "Legacy notes."} {
				if strings.Contains(notes, excluded) {
					t.Errorf("notes include %q: %q", excluded, notes)
				}
			}
		})
	}
}

func TestReleaseNotesRequiresCompleteLanguageBlock(t *testing.T) {
	release := releaseManifest{Tag: "v999.0.0", Body: `~~~md
<!-- sniptick-release-notes:en -->
An example inside a code fence.
<!-- sniptick-release-notes:end -->
~~~

<!-- sniptick-release-notes:en -->
Unfinished English notes.

<!-- sniptick-release-notes:zh-Hans -->
中文说明。
<!-- sniptick-release-notes:end -->

## English
Legacy English notes.
`}
	if got := releaseNotes(release, "en"); got != "Legacy English notes." {
		t.Errorf("English notes = %q, want legacy notes", got)
	}
	if got := releaseNotes(release, "zh-Hans"); got != "中文说明。" {
		t.Errorf("Chinese notes = %q, want marked notes", got)
	}
}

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
	release := releaseManifest{Tag: "v0.4.0", Body: body}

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
		notes := releaseNotes(releaseManifest{Tag: tc.tag, Body: "Old unmarked notes"}, tc.locale)
		if !strings.Contains(notes, tc.contains) || strings.Contains(notes, "Old unmarked notes") ||
			strings.Contains(notes, "## v0.") {
			t.Errorf("%s %s: unexpected historical notes %q", tc.tag, tc.locale, notes)
		}
	}
}

func TestReleaseNotesDoesNotUseOtherLanguageOrVersion(t *testing.T) {
	release := releaseManifest{Tag: "v999.0.0", Body: "## English\nEnglish only."}
	if got := releaseNotes(release, "zh-Hans"); got != "" {
		t.Errorf("got notes in another language or version: %q", got)
	}
}

func TestUpdateContent(t *testing.T) {
	body, err := os.ReadFile("testdata/update-preview.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, locale := range []string{"zh-Hans", "en"} {
		notes := releaseNotes(releaseManifest{Tag: "v0.4.0", Body: string(body)}, locale)
		parsed := parseUpdateContent(notes)
		if parsed.intro == "" || len(parsed.sections) != 2 || len(parsed.sections[0].items) != 2 || parsed.sections[0].items[0].title == "" || parsed.sections[1].items[0].title != "" {
			t.Fatalf("unexpected %s structure: %+v", locale, parsed)
		}
	}
	if notes := parseUpdateContent("### 修复\n- 测试\n### 其他\n- 更多"); len(notes.sections) != 2 || notes.sections[1].name != "其他" {
		t.Fatal("missing custom section")
	}
	for _, raw := range []string{"legacy notes", "### New\n- [Open](https://example.com)", "### New\n- **Incomplete", "### New\n- foo\n  continued"} {
		if parseUpdateContent(raw).markdown != raw {
			t.Errorf("lost Markdown: %s", raw)
		}
	}
}
