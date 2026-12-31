package main

import (
	"runtime"
	"strings"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/text/unicode/norm"
)

var (
	elsCore          = windows.NewLazySystemDLL("elscore.dll")
	elsGet           = elsCore.NewProc("MappingGetServices")
	elsFree          = elsCore.NewProc("MappingFreeServices")
	elsRecognize     = elsCore.NewProc("MappingRecognizeText")
	elsFreeBag       = elsCore.NewProc("MappingFreePropertyBag")
	languageDetector = guid("cf7e00b1-909b-4d95-a8f4-611f7c377702")
)

// Windows Extended Linguistic Services. Only the first result is needed.
// Use the system's language models without sending captured text online.
type languageOptions struct {
	size    uintptr
	filters [7]uintptr
	service *windows.GUID
	flags   uint32
}
type languageRange struct {
	start, end        uint32
	description       uintptr
	descriptionLength uint32
	data              *uint16
	bytes             uint32
	content, actions  uintptr
	count             uint32
	names             uintptr
}
type languageBag struct {
	size        uintptr
	ranges      *languageRange
	count       uint32
	service     uintptr
	serviceSize uint32
	caller      uintptr
	callerSize  uint32
	context     uintptr
}

func detectTranslationLanguage(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if result := windowsLanguage(text); result != "" {
		return canonicalLanguageKey(result)
	}
	return fallbackLanguage(text)
}
func windowsLanguage(text string) string {
	if elsGet.Find() != nil || elsFree.Find() != nil || elsRecognize.Find() != nil || elsFreeBag.Find() != nil {
		return ""
	}
	sample := norm.NFC.String(text)
	value, err := windows.UTF16FromString(sample)
	if err != nil || len(value) < 2 {
		return ""
	}
	var opts languageOptions
	opts.size = unsafe.Sizeof(opts)
	opts.service = &languageDetector
	var services uintptr
	var count uint32
	hr, _, _ := elsGet.Call(uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&services)), uintptr(unsafe.Pointer(&count)))
	if hrFailed(hr) || services == 0 {
		return ""
	}
	defer elsFree.Call(services)
	if count == 0 {
		return ""
	}
	// The service borrows this buffer until MappingFreePropertyBag.
	var pin runtime.Pinner
	pin.Pin(&value[0])
	defer pin.Unpin()
	var bag languageBag
	bag.size = unsafe.Sizeof(bag)
	hr, _, _ = elsRecognize.Call(services, uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)-1), 0, 0, uintptr(unsafe.Pointer(&bag)))
	if hrFailed(hr) {
		return ""
	}
	defer elsFreeBag.Call(uintptr(unsafe.Pointer(&bag)))
	r := bag.ranges
	if bag.count == 0 || r == nil || r.data == nil || r.bytes < 4 || r.bytes > 65536 || r.bytes%2 != 0 {
		return ""
	}
	// ELS returns a REG_MULTI_SZ sorted by confidence.
	v := windows.UTF16ToString(unsafe.Slice(r.data, r.bytes/2))
	if v == "und" || len(v) > 64 {
		return ""
	}
	return v
}

func fallbackLanguage(text string) string {
	var latin, han, kana, hangul, traditional, cyrillic, arabic int
	for _, c := range text {
		switch {
		case unicode.In(c, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Hangul, c):
			hangul++
		case unicode.Is(unicode.Han, c):
			han++
			if strings.ContainsRune("這個體臺灣與說譯嗎裡圖螢檔應該顯識別關開閉長對齊詞簡軟選擇擷標燈時會過讓為讀發現動態數據區請點擊儲複製覽語訊連線裝設機資顏預網頁邊畫錄視結轉換權樣單當條內訂驗證務學習歡樂顧問聯絡國門見獲實際處貼鍵", c) {
				traditional++
			}
		case unicode.Is(unicode.Latin, c):
			latin++
		case unicode.Is(unicode.Cyrillic, c):
			cyrillic++
		case unicode.Is(unicode.Arabic, c):
			arabic++
		}
	}
	switch {
	case kana > 0 && kana+han > latin/4:
		return "ja"
	case hangul > han && hangul*3 > latin:
		return "ko"
	case han > 0 && han*3 >= latin:
		if traditional > 0 {
			return "zh-Hant"
		}
		return "zh-Hans"
	case cyrillic > latin:
		return "ru"
	case arabic > latin:
		return "ar"
	case latin > 0:
		lower := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }), " ") + " "
		for _, lang := range []struct {
			code  string
			words []string
		}{
			{"fr", []string{" le ", " les ", " une ", " des ", " est ", " pour ", " vous ", " dans ", " avec ", "être", "bonjour"}},
			{"es", []string{" el ", " los ", " las ", " una ", " con ", " para ", " que ", " está ", " por ", "hola", "gracias"}},
			{"de", []string{" der ", " die ", " das ", " ein ", " eine ", " und ", " auf ", " nicht ", " sie ", " ist ", " für "}},
		} {
			count := 0
			for _, word := range lang.words {
				if strings.Contains(lower, word) {
					count++
				}
			}
			if count >= 2 {
				return lang.code
			}
		}
		return "en"
	}
	return ""
}
