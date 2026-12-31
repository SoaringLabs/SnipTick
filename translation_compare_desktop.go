//go:build (darwin && !ios) || windows

package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

type translationComparison struct {
	source, target ui.ScrollState
	reveal         float32
	streaming      bool
	shownBytes     int
	hover          int // signed, one-based paragraph index, negative for the source
	since          time.Time
	located        bool
}

func (t *translationController) canCompare() bool {
	return t.errKind == translationErrNone && t.result.HasText && strings.TrimSpace(t.result.SourceText) != ""
}

func (t *translationController) comparing() bool { return t.showOriginal && t.canCompare() }

// Use the same eased fraction for the window and the source viewport so
// the translation stays in place while the top edge moves.
func (t *translationController) animateComparison(c *ui.Context) {
	var goal float32
	if t.comparing() {
		goal = 1
	}
	s := &t.comparison
	previous := s.reveal
	s.reveal = c.Root().AnimateTo("translation-compare", goal, ui.Animation{Duration: 240 * time.Millisecond, Ease: dsEaseOut})
	if !t.canCompare() || (!t.showOriginal && previous == 0) {
		s.reveal = goal
	}
	if previous != s.reveal && t.manualHeight == 0 {
		t.bottomAnchored = true
	}
}

func (t *translationController) compareButton(c *ui.Context, p dsPalette, pp previewPalette) {
	label := localized("Compare")
	btn := ui.ButtonBase(c.Key("toggle-original")).Height(previewActionHeight).Padding(0, 8).Gap(4).Shrink(0).Radius(dsRadiusSM).Center().
		Label(label).Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro)).OnClick(func() {
		t.showOriginal = !t.showOriginal
		t.owner.prefs.TranslationShowOriginal = t.showOriginal
		t.owner.savePreferences()
		t.comparison.hover = 0
		if t.window != nil {
			t.window.Invalidate()
		}
	})
	bg, fg := ui.Transparent, pp.btnText
	if btn.Hovered() || btn.Pressed() {
		bg = pp.btnBg
	}
	if t.showOriginal {
		bg, fg = p.accent.Alpha(.12), p.accent
	}
	btn.Background(bg).Children(func() {
		drawActionIcon(c, btn, line.Rows(), 13, fg)
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}

// Vision emits one newline per visual line. Reflow likely English prose
// only in the reading pane, keeping the transcript intact for retranslation.
var sourceBlockStart = regexp.MustCompile(`^([-*+•#>]|[0-9]+[.)])\s|^https?://`)

// starts maps each displayed line back to its first OCR line.
func comparisonSource(r aiTranslation) (text string, starts []int) {
	if canonicalLanguageKey(r.SourceLanguage) != "en" || !strings.Contains(r.SourceText, "\n") {
		return r.SourceText, nil
	}
	lines := strings.Split(normalizeTranslationMultiline(r.SourceText), "\n")
	starts = []int{0}
	var b strings.Builder
	fenced := false
	for i, line := range lines {
		if i > 0 {
			prev := lines[i-1]
			sep := "\n"
			if !fenced && englishContinuation(prev, line) {
				sep = " "
				if strings.HasSuffix(prev, "-") {
					sep = ""
				}
			}
			if sep == "\n" {
				starts = append(starts, i)
			}
			b.WriteString(sep)
		}
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		b.WriteString(line)
	}
	return b.String(), starts
}

func englishContinuation(prev, line string) bool {
	if len(prev) < 8 || line == "" || strings.TrimSpace(prev) != prev || strings.TrimSpace(line) != line ||
		sourceBlockStart.MatchString(line) || strings.ContainsAny(prev+line, "\t{}=|`") ||
		strings.ContainsAny(prev[len(prev)-1:], ".!?:;\")") || !strings.Contains(prev, " ") {
		return false
	}
	return line[0] >= 'a' && line[0] <= 'z' || len(prev) >= 40 && line[0] >= 'A' && line[0] <= 'Z'
}

// A bullet starts an item, even when Vision wrapped the preceding item
// after a full stop. Keep the heading and trailing disclosure link separate.
var comparisonBullet = regexp.MustCompile(`^(?:[•●◦▪‣]|[-*+]\s|[0-9]+[.)、]\s*)`)

func comparisonList(text string) (parts []string, shape string) {
	lines := strings.Split(text, "\n")
	start := 0
	var kinds strings.Builder
	for i, line := range lines {
		line = strings.TrimSpace(line)
		kind := byte('b')
		switch {
		case strings.HasPrefix(line, "▶"):
			kind = 'l'
		case comparisonBullet.MatchString(line):
		default:
			continue
		}
		if i > start {
			if start == 0 && kinds.Len() == 0 {
				kinds.WriteByte('h')
			}
			parts = append(parts, strings.Join(lines[start:i], "\n"))
		}
		kinds.WriteByte(kind)
		start = i
	}
	if kinds.Len() == 0 {
		return nil, ""
	}
	parts = append(parts, strings.Join(lines[start:], "\n"))
	// Store extra blank lines with the next item, outside its hover area.
	for i := 1; i < len(parts); i++ {
		trimmed := strings.TrimRight(parts[i-1], "\n")
		parts[i] = parts[i-1][len(trimmed):] + parts[i]
		parts[i-1] = trimmed
	}
	return parts, kinds.String()
}

// Keep each side's spacing independent. Extra newlines are rendered as
// gaps, so joining the pieces with a single newline recovers the input.
func comparisonBlocks(text string, blankOnly bool) []string {
	var blocks []string
	start := 0
	for i := 1; i+1 < len(text); i++ {
		if text[i] != '\n' || text[i-1] == '\n' || (blankOnly && text[i+1] != '\n') {
			continue
		}
		blocks = append(blocks, text[start:i])
		start = i + 1
	}
	return append(blocks, text[start:])
}

func translationParagraphs(src, dst string) ([]string, []string) {
	src, dst = normalizeTranslationMultiline(src), normalizeTranslationMultiline(dst)
	if src == "" || dst == "" {
		return nil, nil
	}
	a, sa := comparisonList(src)
	b, sb := comparisonList(dst)
	if sa != "" && sa == sb && strings.Contains(sa, "b") {
		return a, b
	}
	if strings.Contains(src, "\n\n") && strings.Contains(dst, "\n\n") {
		a, b = comparisonBlocks(src, true), comparisonBlocks(dst, true)
		if len(a) == len(b) {
			return a, b
		}
	}
	a, b = comparisonBlocks(src, false), comparisonBlocks(dst, false)
	if len(a) != len(b) {
		return nil, nil
	}
	return a, b
}

// Some providers preserve every OCR line even when we reflow the source.
// Group those translated lines without changing the text or its line breaks.
func comparisonParagraphs(r aiTranslation, source string, starts []int) ([]string, []string) {
	a, b := translationParagraphs(source, r.Translation)
	if a != nil || len(starts) == 0 {
		return a, b
	}
	// A blank line denotes an explicit paragraph boundary. The normal
	// matcher above already handles those, so only remap single line breaks.
	raw := normalizeTranslationMultiline(r.SourceText)
	translated := strings.Split(normalizeTranslationMultiline(r.Translation), "\n")
	if strings.Contains(raw, "\n\n") || len(translated) != strings.Count(raw, "\n")+1 || len(translated) <= len(starts) {
		return nil, nil
	}
	for _, line := range translated {
		if strings.TrimSpace(line) == "" {
			return nil, nil
		}
	}
	if len(starts) != strings.Count(source, "\n")+1 {
		return nil, nil
	}
	a = strings.Split(source, "\n")
	b = make([]string, len(starts))
	for i, start := range starts {
		end := len(translated)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		b[i] = strings.Join(translated[start:end], "\n")
	}
	return a, b
}

// These elements are valid only for the current frame.
type translationPair struct {
	source, target          []string
	originals, translations []ui.Element

	hover        int
	sourceTail   string
	targetOffset int
}

// Only promote fully revealed paragraphs. The unfinished tail stays in
// the normal rich text renderer so its fade and grapheme timing continue.
func (t *translationController) alignedPair() translationPair {
	var pair translationPair
	if len(t.result.ranges) == 0 {
		return pair
	}
	lines := alignmentLines(t.result.SourceText)
	text := t.visibleTranslation()
	stable := len(text)
	if t.stream != nil && len(t.stream.fades) > 0 {
		stable = t.stream.fades[0].start
	}
	last := 0
	for _, span := range t.result.ranges {
		if span.end > stable {
			break
		}
		if span.first != last+1 || span.last > len(lines) || span.last < span.first || span.start >= span.end {
			return translationPair{}
		}
		group := lines[span.first-1 : span.last]
		original := strings.Join(group, "\n")
		if canonicalLanguageKey(t.result.SourceLanguage) == "en" {
			original = strings.Join(group, " ")
		}
		pair.source = append(pair.source, original)
		// Preserve any additional blank lines before this paragraph.
		pair.target = append(pair.target, text[pair.targetOffset:span.end])
		pair.targetOffset = min(len(text), span.end+1)
		last = span.last
	}
	if last > 0 && last < len(lines) {
		rest := t.result
		rest.SourceText = strings.Join(lines[last:], "\n")
		pair.sourceTail, _ = comparisonSource(rest)
	}
	return pair
}

func (t *translationController) comparisonPanes(c *ui.Context, p dsPalette, pp previewPalette) translationPair {
	pair := t.alignedPair()
	if pair.source == nil {
		source, starts := comparisonSource(t.result)
		if !t.loading && t.stream == nil {
			pair.source, pair.target = comparisonParagraphs(t.result, source, starts)
		}
		if pair.source == nil {
			pair.sourceTail = source
		}
	}
	reveal := t.comparison.reveal
	ui.Scroll(c.Key("source-scroll")).TrackScroll(&t.comparison.source).FillWidth().Basis(0).Grow(35 * reveal).MinHeight(0).Clip().Opacity(reveal).Background(p.surfaceRecessed).Children(func() {
		ui.Column(c).FillWidth().Padding(8, translationReadingPadX).Translate(0, 7*(1-reveal)).Selectable().Children(func() {
			if pair.source != nil {
				pair.paragraphs(c, p, true)
			}
			if pair.sourceTail != "" {
				ui.Text(c, pair.sourceTail).FillWidth().FontSize(13).LineHeight(translationBodyLineHeight).TextColor(p.textSecondary).Wrap()
			}
		})
	})
	ui.Box(c).FillWidth().Height(reveal).Shrink(0).Background(pp.toolbarDivider).Opacity(reveal)
	return pair
}

func (pair *translationPair) paragraphs(c *ui.Context, p dsPalette, source bool) {
	parts, rows, size, fg, sign := pair.target, &pair.translations, float32(translationBodyFontSize), p.textPrimary, 1
	if source {
		parts, rows, size, fg, sign = pair.source, &pair.originals, 13, p.textSecondary, -1
	}
	*rows = make([]ui.Element, len(parts))
	for i, text := range parts {
		if trimmed := strings.TrimLeft(text, "\n"); len(trimmed) < len(text) {
			ui.Box(c).Height(float32(len(text)-len(trimmed)) * size * translationBodyLineHeight).Shrink(0)
			text = trimmed
		}
		row := ui.Column(c.Key(strconv.Itoa(i))).FillWidth().Radius(4).Transition(dsColorTransition(dsDurFast))
		(*rows)[i] = row
		if row.Hovered() {
			pair.hover = sign * (i + 1)
		}
		row.Children(func() {
			ui.Text(c, text).FillWidth().FontSize(size).LineHeight(translationBodyLineHeight).TextColor(fg).Wrap()
		})
	}
}

func (pair *translationPair) link(c *ui.Context, state *translationComparison, p dsPalette) {
	if pair.hover != state.hover {
		state.hover, state.since, state.located = pair.hover, c.Now(), false
	}
	if pair.hover == 0 {
		return
	}
	i, other, scroll := pair.hover, pair.originals, &state.source
	if i < 0 {
		i, other, scroll = -i, pair.translations, &state.target
	}
	i--
	tint := p.accent.Alpha(.09)
	pair.originals[i].Background(tint)
	pair.translations[i].Background(tint)
	if state.located {
		return
	}
	if wait := 300*time.Millisecond - c.Now().Sub(state.since); wait > 0 {
		c.After(wait)
		return
	}
	state.located = true
	box, view := other[i].Bounds(), scroll.Bounds(c)
	if box.Y+box.H <= view.Y || box.Y >= view.Y+view.H {
		scroll.ScrollTo(0, max(0, scroll.Y+box.Y-view.Y-8), ui.Animation{Duration: 240 * time.Millisecond, Ease: dsEaseOut})
		c.AnimationFrame()
	}
}
