package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Line numbers count non-empty OCR lines. Offsets are bytes in the clean
// translation, so the same mapping works during grapheme-by-grapheme reveal.
type translationRange struct {
	first, last int
	start, end  int
}

func alignmentLines(text string) []string {
	lines := strings.Split(normalizeTranslationMultiline(text), "\n")
	out := lines[:0]
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func (r aiTranslationRequest) transcriptPrompt() string {
	lines := alignmentLines(r.SourceText)
	if len(lines) < 2 || strings.Contains(r.SourceText, "[[L") {
		return "\n\nOCR transcript:\n" + r.SourceText
	}
	var b strings.Builder
	b.WriteString("\nFor the translation only, output one line per logical paragraph. Start each with its source tag [[L1]] or a contiguous range like [[L2-4]] followed by a space. Merge visual wraps within a paragraph. Keep headings, list items, links and controls separate. Cover every numbered line exactly once in order, without gaps or overlaps. Preserve actual bullets and citations. Tags are metadata, not content.\n\nOCR transcript:\n")
	n := 0
	for i, line := range strings.Split(normalizeTranslationMultiline(r.SourceText), "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		if strings.TrimSpace(line) != "" {
			n++
			fmt.Fprintf(&b, "[[L%d]] %s", n, line)
		}
	}
	return b.String()
}

var alignmentTag = regexp.MustCompile(`^\[\[L([0-9]+)(?:-([0-9]+))?\]\][ \t]*`)

// A provider may put several tags on one line or vary the range delimiter.
// Discard that mapping but keep the prose, including ordinary [1] citations.
var strayAlignmentTag = regexp.MustCompile(`\[\[L[0-9][0-9L ,:–—-]*\]\][ \t]*`)

func unmarkedTail(text string) string {
	if i := strings.LastIndex(text, "[[L"); i >= 0 && !strings.Contains(text[i:], "]]") {
		text = text[:i]
	} else if strings.HasSuffix(text, "[[") {
		text = strings.TrimSuffix(text, "[[")
	} else if strings.HasSuffix(text, "[") {
		text = strings.TrimSuffix(text, "[")
	}
	if strings.Contains(text, "[[L") {
		return strayAlignmentTag.ReplaceAllString(text, "")
	}
	return text
}

// Only the unfinished line needs reparsing as network chunks arrive.
// A partial tag must never become visible, including when split after '['.
type alignmentDecoder struct {
	total   int
	pending string
	clean   strings.Builder
	ranges  []translationRange
	invalid bool
}

func newAlignmentDecoder(source string) *alignmentDecoder {
	n := len(alignmentLines(source))
	if n < 2 || strings.Contains(source, "[[L") {
		n = 0
	}
	return &alignmentDecoder{total: n}
}

func (d *alignmentDecoder) push(chunk string, final bool) (string, []translationRange) {
	d.pending += chunk
	for {
		line, rest, ok := strings.Cut(d.pending, "\n")
		if !ok && !final {
			break
		}
		d.pending = rest
		text := strings.TrimSuffix(line, "\r")
		tag := alignmentTag.FindStringSubmatch(strings.TrimLeft(text, " \t"))
		if d.total > 0 && tag != nil {
			text = strings.TrimPrefix(strings.TrimLeft(text, " \t"), tag[0])
			first, _ := strconv.Atoi(tag[1])
			last := first
			if tag[2] != "" {
				last, _ = strconv.Atoi(tag[2])
			}
			next := 1
			if len(d.ranges) > 0 {
				next = d.ranges[len(d.ranges)-1].last + 1
			}
			if first != next || last < first || last > d.total || strings.TrimSpace(text) == "" {
				d.invalid = true
			}
			if !d.invalid {
				d.ranges = append(d.ranges, translationRange{first, last, d.clean.Len(), d.clean.Len() + len(text)})
			}
		} else if strings.TrimSpace(text) != "" {
			d.invalid = true
		}
		if d.total > 0 && strings.Contains(text, "[[L") {
			d.invalid = true
			text = strayAlignmentTag.ReplaceAllString(text, "")
		}
		d.clean.WriteString(text)
		if !ok {
			break
		}
		d.clean.WriteByte('\n')
	}
	tail := strings.TrimSuffix(d.pending, "\r")
	if d.total > 0 {
		trimmed := strings.TrimLeft(tail, " \t")
		if tag := alignmentTag.FindString(trimmed); tag != "" {
			tail = trimmed[len(tag):]
		} else if strings.HasPrefix("[[L", trimmed) || strings.HasPrefix(trimmed, "[[L") && !strings.Contains(trimmed, "]]") {
			tail = ""
		}
		tail = unmarkedTail(tail)
	}
	if final && (len(d.ranges) == 0 || d.ranges[len(d.ranges)-1].last != d.total) {
		d.invalid = true
	}
	text := d.clean.String() + tail
	if d.invalid {
		return text, nil
	}
	return text, d.ranges
}

func cleanAlignedTranslation(source, output string) (string, []translationRange) {
	output = normalizeTranslationMultiline(output)
	if !strings.Contains(output, "[[L") {
		return output, nil
	}
	text, ranges := newAlignmentDecoder(source).push(output, true)
	return strings.TrimRight(text, " \t\r\n"), ranges
}
