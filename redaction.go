package main

import (
	"context"
	"math"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

type redactionOrigin int

const (
	redactionOriginLocal  redactionOrigin = 0
	redactionOriginCloud  redactionOrigin = 1
	redactionOriginManual redactionOrigin = 2
)

type redactionScanSource int

const (
	redactionScanSourceLocal redactionScanSource = 0
	redactionScanSourceCloud redactionScanSource = 1
)

// normalizedRect uses top-left origin coordinates in [0, 1].
type normalizedRect struct {
	Left   float64
	Top    float64
	Right  float64
	Bottom float64
}

func (r normalizedRect) width() float64  { return r.Right - r.Left }
func (r normalizedRect) height() float64 { return r.Bottom - r.Top }

func (r normalizedRect) area() float64 {
	if !r.valid() {
		return 0
	}
	return r.width() * r.height()
}

func (r normalizedRect) valid() bool {
	return !math.IsNaN(r.Left) && !math.IsNaN(r.Top) && !math.IsNaN(r.Right) && !math.IsNaN(r.Bottom) &&
		!math.IsInf(r.Left, 0) && !math.IsInf(r.Top, 0) && !math.IsInf(r.Right, 0) && !math.IsInf(r.Bottom, 0) &&
		r.Left >= 0 && r.Top >= 0 && r.Right <= 1 && r.Bottom <= 1 &&
		r.Right > r.Left && r.Bottom > r.Top
}

func (r normalizedRect) clamped() (normalizedRect, bool) {
	if math.IsNaN(r.Left) || math.IsNaN(r.Top) || math.IsNaN(r.Right) || math.IsNaN(r.Bottom) ||
		math.IsInf(r.Left, 0) || math.IsInf(r.Top, 0) || math.IsInf(r.Right, 0) || math.IsInf(r.Bottom, 0) {
		return normalizedRect{}, false
	}
	out := normalizedRect{
		Left:   clamp01(r.Left),
		Top:    clamp01(r.Top),
		Right:  clamp01(r.Right),
		Bottom: clamp01(r.Bottom),
	}
	if out.Right <= out.Left || out.Bottom <= out.Top {
		return normalizedRect{}, false
	}
	return out, true
}

func (r normalizedRect) intersection(other normalizedRect) normalizedRect {
	left := math.Max(r.Left, other.Left)
	top := math.Max(r.Top, other.Top)
	right := math.Min(r.Right, other.Right)
	bottom := math.Min(r.Bottom, other.Bottom)
	if right <= left || bottom <= top {
		return normalizedRect{}
	}
	return normalizedRect{Left: left, Top: top, Right: right, Bottom: bottom}
}

func (r normalizedRect) iou(other normalizedRect) float64 {
	inter := r.intersection(other).area()
	if inter <= 0 {
		return 0
	}
	union := r.area() + other.area() - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// normalizedRectFromAIBox converts cloud AI [left, top, right, bottom] (0..1000,
// top-left origin) into a normalizedRect in [0, 1].
func normalizedRectFromAIBox(box []int) (normalizedRect, bool) {
	if len(box) != 4 {
		return normalizedRect{}, false
	}
	if box[0] < 0 || box[1] < 0 || box[2] > 1000 || box[3] > 1000 || box[0] >= box[2] || box[1] >= box[3] {
		return normalizedRect{}, false
	}
	return (normalizedRect{
		Left:   float64(box[0]) / 1000.0,
		Top:    float64(box[1]) / 1000.0,
		Right:  float64(box[2]) / 1000.0,
		Bottom: float64(box[3]) / 1000.0,
	}).clamped()
}

type redactionCandidate struct {
	Bounds normalizedRect
	Origin redactionOrigin
	Label  string
}

type sensitiveSpan struct {
	UTF16Start int
	UTF16Len   int
	Kind       string
}

type byteSpan struct {
	start int
	end   int
	kind  string
}

type redactionFieldKind int

const (
	redactionFieldUnknown redactionFieldKind = iota
	redactionFieldPassword
	redactionFieldCVV
	redactionFieldCardExpiry
	redactionFieldSSN
	redactionFieldStreetAddress
	redactionFieldPhone
	redactionFieldCardNumber
)

func sensitiveFieldKind(label string) redactionFieldKind {
	label = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(label), ":："))
	label = strings.ToLower(strings.Join(strings.Fields(normalizeOCRField(label)), " "))
	label = strings.ReplaceAll(strings.ReplaceAll(label, " /", "/"), "/ ", "/")
	switch label {
	case "password", "login password", "密码", "登录密码":
		return redactionFieldPassword
	case "cvv", "cvv2", "cvc", "cvc2", "card security code", "安全码/cvv", "信用卡安全码", "卡片安全码":
		return redactionFieldCVV
	case "card expiry", "card expiration", "card expiration date", "card expiry date", "卡片到期日", "信用卡到期日", "信用卡有效期":
		return redactionFieldCardExpiry
	case "ssn", "social security number", "社会保障号码", "社会保障号", "社保号码":
		return redactionFieldSSN
	case "street", "street address", "address line 1", "street and house number", "街道", "街道地址", "门牌地址":
		return redactionFieldStreetAddress
	case "phone", "phone number", "mobile number", "电话号码", "手机号", "手机号码":
		return redactionFieldPhone
	case "card number", "credit card number", "银行卡号", "信用卡号", "信用卡卡号":
		return redactionFieldCardNumber
	default:
		return redactionFieldUnknown
	}
}

func normalizeOCRField(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - 0xfee0
		case strings.ContainsRune("‐‑‒–−", r):
			return '-'
		case unicode.IsSpace(r):
			return ' '
		default:
			return r
		}
	}, text)
}

var (
	reEmail          = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,24}`)
	reIPv4           = regexp.MustCompile(`(?:\d{1,3}\.){3}\d{1,3}`)
	reIPv6           = regexp.MustCompile(`[0-9A-Fa-f:]{2,39}`)
	reCNMobile       = regexp.MustCompile(`(?:\+?86[\s\-]?)?1[3-9]\d[\s\-]?\d{4}[\s\-]?\d{4}`)
	reCNLandline     = regexp.MustCompile(`0\d{2,3}[\-\s]\d{7,8}`)
	reIntlPhone      = regexp.MustCompile(`\+[1-9]\d{0,2}[\s\-\.]?\(?\d{1,4}\)?[\s\-\.]?\d{2,4}[\s\-\.]?\d{3,4}(?:[\s\-\.]?\d{1,4})?`)
	reUSPhone        = regexp.MustCompile(`(?:\+?1[\s\-\.])?(?:\(\d{3}\)[\s\-\.]?|\d{3}[\-\s\.])\d{3}[\-\s\.]\d{4}`)
	reCNResidentID   = regexp.MustCompile(`[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]`)
	reBankCard       = regexp.MustCompile(`\d(?:[\d \-]{11,22})\d`)
	rePrefixedSecret = regexp.MustCompile(`\b(?:sk-proj-|sk-ant-|sk-live-|sk-test-|sk-)[A-Za-z0-9_\-]{16,}\b|\b(?:ghp_|gho_|ghu_|ghs_|ghr_|github_pat_)[A-Za-z0-9_]{20,}\b|\b(?:AKIA|ASIA)[0-9A-Z]{16}\b|\bAIza[0-9A-Za-z_\-]{30,}\b|\bxox[baprs]-[0-9A-Za-z\-]{10,}\b|\beyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\b`)
	reBearerToken    = regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._\-+/=]{20,})`)
	reFieldCVV       = regexp.MustCompile(`^\d{3,4}$`)
	reFieldExpiry    = regexp.MustCompile(`^(?:0[1-9]|1[0-2])\s*/\s*(?:\d{2}|\d{4})$`)
	reFieldSSN       = regexp.MustCompile(`^\d{3}[- ]\d{2}[- ]\d{4}$`)
	reFieldStreet    = regexp.MustCompile(`^(?:\d{1,6}[A-Za-z]?\s+.*\p{L}|.*\d+\s*[号弄室])`)
	reFieldPhone     = regexp.MustCompile(`^[+()\d .-]+$`)
	reFieldCard      = regexp.MustCompile(`^[\d -]+$`)
)

func isSensitiveFieldValue(kind redactionFieldKind, value string) bool {
	value = strings.TrimSpace(normalizeOCRField(value))
	switch kind {
	case redactionFieldPassword:
		return len(value) >= 4 && len(value) <= 96 && strings.IndexFunc(value, unicode.IsSpace) == -1 &&
			!strings.EqualFold(value, "none") && !strings.EqualFold(value, "hidden") &&
			strings.IndexFunc(value, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
	case redactionFieldCVV:
		return reFieldCVV.MatchString(value)
	case redactionFieldCardExpiry:
		return reFieldExpiry.MatchString(value)
	case redactionFieldSSN:
		return reFieldSSN.MatchString(value)
	case redactionFieldStreetAddress:
		return reFieldStreet.MatchString(value)
	case redactionFieldPhone:
		digits := len(onlyDigits(value))
		return digits >= 7 && digits <= 15 && reFieldPhone.MatchString(value)
	case redactionFieldCardNumber:
		digits := len(onlyDigits(value))
		return digits >= 12 && digits <= 19 && reFieldCard.MatchString(value)
	default:
		return false
	}
}

// findSensitiveTextSpans detects format-defined sensitive items (email, phone, IP)
// and strictly validated sensitive patterns (CN resident ID, Luhn bank cards,
// prefixed API secrets/tokens) and returns sorted, non-overlapping UTF-16 ranges
// compatible with NSString NSRange / VNRecognizedText.boundingBoxForRange:.
func findSensitiveTextSpans(line string) []sensitiveSpan {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	var raw []byteSpan
	if separator := strings.IndexAny(line, ":："); separator >= 0 {
		_, separatorWidth := utf8.DecodeRuneInString(line[separator:])
		start := separator + separatorWidth
		value := strings.TrimSpace(line[start:])
		if isSensitiveFieldValue(sensitiveFieldKind(line[:separator]), value) {
			start += strings.Index(line[start:], value)
			raw = append(raw, byteSpan{start, start + len(value), "field"})
		}
	}

	// 1. Emails
	for _, loc := range reEmail.FindAllStringIndex(line, -1) {
		tok := line[loc[0]:loc[1]]
		if validEmailToken(tok) && !isASCIIAlphaNumBefore(line, loc[0]) && !isASCIIAlphaNumAfter(line, loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "email"})
		}
	}

	// 2. Prefixed secrets / JWT / Bearer tokens
	for _, loc := range rePrefixedSecret.FindAllStringIndex(line, -1) {
		raw = append(raw, byteSpan{loc[0], loc[1], "secret"})
	}
	for _, loc := range reBearerToken.FindAllStringSubmatchIndex(line, -1) {
		if len(loc) >= 4 && loc[2] >= 0 && loc[3] > loc[2] {
			raw = append(raw, byteSpan{loc[2], loc[3], "secret"})
		}
	}

	// 3. IPv4
	for _, loc := range reIPv4.FindAllStringIndex(line, -1) {
		if validIPv4Span(line, loc[0], loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "ip"})
		}
	}

	// 4. IPv6
	for _, loc := range reIPv6.FindAllStringIndex(line, -1) {
		if validIPv6Span(line, loc[0], loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "ip"})
		}
	}

	// 5. Chinese 18-digit Resident ID (strict date + MOD 11-2 checksum)
	for _, loc := range reCNResidentID.FindAllStringIndex(line, -1) {
		if !isASCIIAlphaNumBefore(line, loc[0]) && !isASCIIAlphaNumAfter(line, loc[1]) &&
			validCNResidentID(line[loc[0]:loc[1]]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "id"})
		}
	}

	// 6. Bank / Credit cards (strict BIN prefix + Luhn checksum)
	for _, loc := range reBankCard.FindAllStringIndex(line, -1) {
		if validBankCardSpan(line, loc[0], loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "card"})
		}
	}

	// 7. Phone numbers (CN mobile, CN landline, international, US/formatted)
	for _, loc := range reCNMobile.FindAllStringIndex(line, -1) {
		if validPhoneBoundary(line, loc[0], loc[1]) && validCNMobile(line[loc[0]:loc[1]]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "phone"})
		}
	}
	for _, loc := range reCNLandline.FindAllStringIndex(line, -1) {
		if validPhoneBoundary(line, loc[0], loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "phone"})
		}
	}
	for _, loc := range reIntlPhone.FindAllStringIndex(line, -1) {
		if validPhoneBoundary(line, loc[0], loc[1]) && validIntlPhone(line[loc[0]:loc[1]]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "phone"})
		}
	}
	for _, loc := range reUSPhone.FindAllStringIndex(line, -1) {
		if validUSPhoneSpan(line, loc[0], loc[1]) {
			raw = append(raw, byteSpan{loc[0], loc[1], "phone"})
		}
	}

	if len(raw) == 0 {
		return nil
	}

	merged := mergeByteSpans(raw)
	offsets := buildUTF16ByteOffsets(line)
	spans := make([]sensitiveSpan, 0, len(merged))
	for _, m := range merged {
		start := offsets[m.start]
		end := offsets[m.end]
		if end > start {
			spans = append(spans, sensitiveSpan{
				UTF16Start: start,
				UTF16Len:   end - start,
				Kind:       m.kind,
			})
		}
	}
	return spans
}

func buildUTF16ByteOffsets(s string) []int {
	offsets := make([]int, len(s)+1)
	u16 := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		n16 := utf16.RuneLen(r)
		if n16 < 0 {
			n16 = 1
		}
		for b := 0; b < size; b++ {
			offsets[i+b] = u16
		}
		u16 += n16
		i += size
	}
	offsets[len(s)] = u16
	return offsets
}

func mergeByteSpans(spans []byteSpan) []byteSpan {
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})
	merged := make([]byteSpan, 0, len(spans))
	for _, sp := range spans {
		if len(merged) == 0 {
			merged = append(merged, sp)
			continue
		}
		last := &merged[len(merged)-1]
		if sp.start <= last.end {
			if sp.end > last.end {
				last.end = sp.end
			}
			continue
		}
		merged = append(merged, sp)
	}
	return merged
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isASCIIAlphaNumBefore(s string, idx int) bool {
	return idx > 0 && isASCIIAlphaNum(s[idx-1])
}

func isASCIIAlphaNumAfter(s string, idx int) bool {
	return idx < len(s) && isASCIIAlphaNum(s[idx])
}

func validEmailToken(tok string) bool {
	local, domain, ok := strings.Cut(tok, "@")
	if !ok || local == "" || domain == "" {
		return false
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func validIPv4Span(line string, start, end int) bool {
	if start > 0 {
		prev := line[start-1]
		if isASCIIAlphaNum(prev) || prev == '.' {
			return false
		}
	}
	if end < len(line) {
		next := line[end]
		if isASCIIAlphaNum(next) || next == '.' {
			return false
		}
	}
	addr, err := netip.ParseAddr(line[start:end])
	return err == nil && addr.Is4()
}

func validIPv6Span(line string, start, end int) bool {
	tok := line[start:end]
	colons := strings.Count(tok, ":")
	if colons < 2 {
		return false
	}
	// Trim any leading/trailing single colon caused by prose like "IP: ::1"
	if strings.HasPrefix(tok, ":") && !strings.HasPrefix(tok, "::") {
		return false
	}
	if strings.HasSuffix(tok, ":") && !strings.HasSuffix(tok, "::") {
		return false
	}
	if start > 0 && (isASCIIAlphaNum(line[start-1]) || line[start-1] == ':') {
		return false
	}
	if end < len(line) && (isASCIIAlphaNum(line[end]) || line[end] == ':') {
		return false
	}
	// Skip bare "::" or loopback "::1" noise unless it's a real address with >= 3 groups or non-trivial hex.
	if tok == "::" || tok == "::1" {
		return false
	}
	addr, err := netip.ParseAddr(tok)
	return err == nil && addr.Is6()
}

func validPhoneBoundary(line string, start, end int) bool {
	if start > 0 {
		prev := line[start-1]
		if isASCIIAlphaNum(prev) || prev == '-' || prev == '_' {
			return false
		}
	}
	if end < len(line) {
		next := line[end]
		if isASCIIAlphaNum(next) || next == '-' || next == '_' {
			return false
		}
	}
	return true
}

func onlyDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func validCNMobile(tok string) bool {
	d := onlyDigits(tok)
	if len(d) == 13 && strings.HasPrefix(d, "86") {
		d = d[2:]
	}
	return len(d) == 11 && d[0] == '1' && d[1] >= '3' && d[1] <= '9'
}

func validIntlPhone(tok string) bool {
	if !strings.HasPrefix(tok, "+") {
		return false
	}
	d := onlyDigits(tok)
	return len(d) >= 8 && len(d) <= 15
}

func validUSPhoneSpan(line string, start, end int) bool {
	if !validPhoneBoundary(line, start, end) {
		return false
	}
	tok := line[start:end]
	d := onlyDigits(tok)
	if len(d) != 10 && !(len(d) == 11 && d[0] == '1') {
		return false
	}
	// Reject version/date-like strings with dots if there are no parentheses or +1
	if strings.Contains(tok, ".") && !strings.HasPrefix(tok, "+") && !strings.Contains(tok, "(") {
		return false
	}
	return true
}

func validCNResidentID(id string) bool {
	if len(id) != 18 {
		return false
	}
	year, errY := strconv.Atoi(id[6:10])
	month, errM := strconv.Atoi(id[10:12])
	day, errD := strconv.Atoi(id[12:14])
	if errY != nil || errM != nil || errD != nil {
		return false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return false
	}
	weights := [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for i := 0; i < 17; i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
		sum += int(id[i]-'0') * weights[i]
	}
	const checkTable = "10X98765432"
	expected := checkTable[sum%11]
	actual := byte(unicode.ToUpper(rune(id[17])))
	return actual == expected
}

func validBankCardSpan(line string, start, end int) bool {
	if start > 0 {
		prev := line[start-1]
		if isASCIIAlphaNum(prev) || prev == '-' || prev == '.' || prev == '_' {
			return false
		}
	}
	if end < len(line) {
		next := line[end]
		if isASCIIAlphaNum(next) || next == '-' || next == '.' || next == '_' {
			return false
		}
	}
	tok := line[start:end]
	if strings.Contains(tok, "  ") || strings.Contains(tok, "--") {
		return false
	}
	digits := onlyDigits(tok)
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	return knownCardBIN(digits) && luhnValid(digits)
}

func knownCardBIN(d string) bool {
	if len(d) < 6 {
		return false
	}
	switch {
	case d[0] == '4' && (len(d) == 13 || len(d) == 16 || len(d) == 19):
		return true // Visa
	case strings.HasPrefix(d, "34") || strings.HasPrefix(d, "37"):
		return len(d) == 15 // Amex
	case strings.HasPrefix(d, "62"):
		return len(d) >= 16 && len(d) <= 19 // UnionPay
	case strings.HasPrefix(d, "6011") || strings.HasPrefix(d, "65"):
		return len(d) == 16 // Discover
	}
	p2, _ := strconv.Atoi(d[:2])
	if p2 >= 51 && p2 <= 55 && len(d) == 16 {
		return true // Mastercard
	}
	p4, _ := strconv.Atoi(d[:4])
	if p4 >= 2221 && p4 <= 2720 && len(d) == 16 {
		return true // Mastercard 2-series
	}
	if p4 >= 3528 && p4 <= 3589 && len(d) == 16 {
		return true // JCB
	}
	return false
}

func luhnValid(digits string) bool {
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		n := int(digits[i] - '0')
		if n < 0 || n > 9 {
			return false
		}
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

// filterAndSplitCandidates deduplicates incoming auto candidates against active
// regions and manually suppressed zones without losing unmasked sensitive portions
// or overriding manually edited/deleted regions.
func filterAndSplitCandidates(
	incoming []redactionCandidate,
	existing []redactionCandidate,
	suppressed []normalizedRect,
	autoCleared bool,
) []redactionCandidate {
	if autoCleared || len(incoming) == 0 {
		return nil
	}

	blockers := make([]normalizedRect, 0, len(existing)+len(suppressed)+len(incoming))
	duplicates := make([]normalizedRect, 0, cap(blockers))
	for _, s := range suppressed {
		if clamped, ok := s.clamped(); ok {
			blockers = append(blockers, clamped)
			duplicates = append(duplicates, clamped)
		}
	}
	for _, e := range existing {
		if clamped, ok := e.Bounds.clamped(); ok {
			blockers = append(blockers, clamped)
			if e.Origin != redactionOriginManual {
				duplicates = append(duplicates, clamped)
			}
		}
	}

	var accepted []redactionCandidate
	for _, cand := range incoming {
		bounds, ok := cand.Bounds.clamped()
		if !ok {
			continue
		}
		if isDuplicateOrSuppressed(bounds, duplicates) {
			continue
		}

		pieces := subtractRects([]normalizedRect{bounds}, blockers)
		for _, p := range pieces {
			if p != bounds && !isMeaningfulRemainder(p, bounds) {
				continue
			}
			accepted = append(accepted, redactionCandidate{
				Bounds: p,
				Origin: cand.Origin,
				Label:  cand.Label,
			})
			blockers = append(blockers, p)
			duplicates = append(duplicates, p)
		}
	}
	return accepted
}

func isDuplicateOrSuppressed(cand normalizedRect, blockers []normalizedRect) bool {
	candArea := cand.area()
	if candArea <= 0 {
		return true
	}
	for _, b := range blockers {
		inter := cand.intersection(b)
		if inter.area() <= 0 {
			continue
		}
		cov := inter.area() / candArea
		if cov >= 0.78 {
			return true
		}
		if cand.iou(b) >= 0.50 && isPaddingJitter(cand, b) {
			return true
		}
	}
	return false
}

func isPaddingJitter(cand, blocker normalizedRect) bool {
	padX := math.Max(0.018, blocker.width()*0.25)
	padY := math.Max(0.015, blocker.height()*0.40)
	return (blocker.Left-cand.Left) <= padX &&
		(cand.Right-blocker.Right) <= padX &&
		(blocker.Top-cand.Top) <= padY &&
		(cand.Bottom-blocker.Bottom) <= padY
}

func subtractRects(rects []normalizedRect, blockers []normalizedRect) []normalizedRect {
	current := rects
	for _, b := range blockers {
		if len(current) == 0 {
			break
		}
		var next []normalizedRect
		for _, r := range current {
			next = append(next, subtractOneRect(r, b)...)
		}
		current = next
	}
	return current
}

// subtractOneRect splits r \ blocker into up to 4 non-overlapping rectangles,
// preserving full-height left and right strips first for clean horizontal text splits.
func subtractOneRect(r, blocker normalizedRect) []normalizedRect {
	inter := r.intersection(blocker)
	if inter.area() <= 0 {
		return []normalizedRect{r}
	}
	var out []normalizedRect
	if inter.Left > r.Left {
		out = append(out, normalizedRect{Left: r.Left, Top: r.Top, Right: inter.Left, Bottom: r.Bottom})
	}
	if inter.Right < r.Right {
		out = append(out, normalizedRect{Left: inter.Right, Top: r.Top, Right: r.Right, Bottom: r.Bottom})
	}
	if inter.Top > r.Top {
		out = append(out, normalizedRect{Left: inter.Left, Top: r.Top, Right: inter.Right, Bottom: inter.Top})
	}
	if inter.Bottom < r.Bottom {
		out = append(out, normalizedRect{Left: inter.Left, Top: inter.Bottom, Right: inter.Right, Bottom: r.Bottom})
	}
	return out
}

func isMeaningfulRemainder(piece, original normalizedRect) bool {
	if !piece.valid() {
		return false
	}
	pw, ph := piece.width(), piece.height()
	ow, oh := original.width(), original.height()
	if ow <= 0 || oh <= 0 {
		return false
	}
	// Horizontal unmasked text portion (keeps most of the line height, non-trivial width)
	if ph >= oh*0.55 && pw >= math.Max(0.015, ow*0.15) {
		return true
	}
	// Vertical unmasked portion (keeps most of the line width, non-trivial height)
	if pw >= ow*0.55 && ph >= math.Max(0.012, oh*0.25) {
		return true
	}
	// Substantial corner/area remainder
	return pw >= 0.025 && ph >= 0.015 && piece.area() >= original.area()*0.15
}

type redactionSourceResult struct {
	SessionID uint64
	Source    redactionScanSource
	Regions   []redactionCandidate
	Err       error
}

// redactionCoordinator runs local and optional cloud redaction tasks concurrently
// off the UI thread, guarding result publication by exact session generation ID
// and canceling in-flight requests on confirm, cancel, or new capture.
type redactionCoordinator struct {
	mu              sync.Mutex
	activeSessionID uint64
	activeCancel    context.CancelFunc
}

func (c *redactionCoordinator) start(
	sessionID uint64,
	runLocal func(context.Context) ([]redactionCandidate, error),
	runCloud func(context.Context) ([]redactionCandidate, error),
	publish func(redactionSourceResult),
) bool {
	if sessionID == 0 {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())

	c.mu.Lock()
	if c.activeCancel != nil {
		c.activeCancel()
	}
	c.activeSessionID = sessionID
	c.activeCancel = cancel
	c.mu.Unlock()

	launch := func(source redactionScanSource, fn func(context.Context) ([]redactionCandidate, error)) {
		go func() {
			regions, err := fn(ctx)
			c.mu.Lock()
			stillActive := c.activeSessionID == sessionID && ctx.Err() == nil
			c.mu.Unlock()
			if !stillActive {
				return
			}
			if publish != nil {
				publish(redactionSourceResult{
					SessionID: sessionID,
					Source:    source,
					Regions:   regions,
					Err:       err,
				})
			}
		}()
	}

	if runLocal != nil {
		launch(redactionScanSourceLocal, runLocal)
	}
	if runCloud != nil {
		launch(redactionScanSourceCloud, runCloud)
	}
	return runCloud != nil
}

func (c *redactionCoordinator) cancel(sessionID uint64) {
	c.mu.Lock()
	if c.activeSessionID == 0 || (sessionID != 0 && c.activeSessionID != sessionID) {
		c.mu.Unlock()
		return
	}
	cancel := c.activeCancel
	c.activeSessionID = 0
	c.activeCancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
