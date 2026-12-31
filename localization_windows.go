package main

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
)

//go:embed locales/zh-Hans.lproj/Localizable.strings
var windowsCatalog string

var windowsChinese bool
var windowsStrings map[string]string

// Strings are quoted UTF-8 pairs, one per line. Keep one source of translations
// for the Mac bundle and the single-file executable on Windows.
func readCatalog(raw string) map[string]string {
	values := make(map[string]string)
	for line := range strings.Lines(raw) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), " = ")
		if !ok {
			continue
		}
		k, ke := strconv.Unquote(key)
		v, ve := strconv.Unquote(strings.TrimSuffix(value, ";"))
		if ke == nil && ve == nil {
			values[k] = v
		}
	}
	return values
}

func initWindowsLocale() {
	setWindowsLocale(strings.HasPrefix(mygo.App.Locale(), "zh"))
}

func setWindowsLocale(chinese bool) {
	windowsChinese = chinese
	labels := strings.NewReplacer(" Mac ", "设备", " Mac", "设备", "钥匙串", "凭据管理器", "⌘", "Ctrl+")
	windowsStrings = readCatalog(windowsCatalog)
	for k, v := range windowsStrings {
		if windowsChinese {
			windowsStrings[k] = labels.Replace(v)
		} else {
			windowsStrings[k] = windowsEnglish(k)
		}
	}
}

var winCopy = map[string][2]string{
	"Leave space around the selection for the scroll controls.": {"Leave space around the selection for the scroll controls.", "请在选区外为滚动截图工具栏留出空间。"},
	"Actual Size": {"Actual Size", "实际大小"},
	"← → Navigate · Click image to zoom · Esc to close": {"Arrow keys to navigate · Click image to zoom · Esc to close", "左右方向键切换 · 点击图片缩放 · Esc 关闭"},

	"Minimize":           {"Minimize", "最小化"},
	"Maximize":           {"Maximize", "最大化"},
	"Restore":            {"Restore", "还原"},
	"Get Codex ↗":        {"Get Codex", "获取 Codex"},
	"Open Setup Guide ↗": {"Open Setup Guide", "打开安装指引"},
	"User Guide ↗":       {"User Guide", "使用指南"},

	"Local recognition unavailable. Check masks manually.": {"Local recognition unavailable. Check masks manually.", "本机识别不可用，请手动检查打码范围。"},
	"Couldn’t load local text recognition.":                {"Couldn’t load local text recognition.", "本机文字识别加载失败。"},
	"No text recognized.":                                  {"No text recognized.", "未识别到文字。"},
	"Screen Recording":                                     {"Screen Capture", "屏幕截图"},
	"Allowed":                                              {"Available", "可用"},
	"Open in Preview":                                      {"Open in Default App", "用默认应用打开"},
	"Couldn’t Open in Preview":                             {"Couldn’t Open Image", "无法打开图片"},
	"Keychain stores your API key. Verification sends a test image.":                                            {"Windows Credential Manager stores your API key. Verification sends a test image.", "API Key 仅存本机凭据管理器 · 回车保存后用内置样图验证"},
	"Couldn’t access the API key in Keychain.":                                                                  {"Couldn’t access the API key in Credential Manager.", "无法访问凭据管理器中的 API Key。"},
	"Couldn’t access the device sync identity in Keychain. Unlock Keychain or check permissions and try again.": {"Couldn’t open the sync identity in Credential Manager. Check permissions and try again.", "无法读取凭据管理器中的设备同步身份，请检查权限后重试。"},
	"This Device (%s)":     {"This PC (%s)", "本机（%s）"},
	"Add LAN Device":       {"Add Device", "添加局域网设备"},
	"Open System Settings": {"Open Settings", "打开系统设置"},
	"Your Mac recognizes text locally. Only the recognized text is sent to your AI provider. If recognition fails, translation stops.": {"Text is recognized on this PC. Only the recognized text is sent to your AI provider. If recognition fails, translation stops.", "翻译时仅将本机识别出的文字发送给 AI 服务商。识别失败时停止翻译，不会发送图片。"},
	"Your Mac couldn’t recognize the text. Send Text Only is on, so no image was sent. Try a clearer selection.":                       {"No text was recognized. Send Text Only is on, so no image was sent. Try a clearer selection.", "本机未能识别文字。已开启「仅发送文字」，未发送图片。请尝试框选更清晰的文字。"},
}

var windowsLabels = strings.NewReplacer(" Macs", " devices", " Mac", " device", "Keychain", "Credential Manager", "⌘", "Ctrl+", "⌥", "Alt+", "⇧", "Shift+", "⌃", "Ctrl+")

func windowsEnglish(s string) string { return windowsLabels.Replace(s) }
func localized(english string) string {
	if pair, ok := winCopy[english]; ok {
		if windowsChinese {
			return pair[1]
		}
		return pair[0]
	}
	if translation, ok := windowsStrings[english]; ok {
		return translation
	}
	return english
}

func desktopModifiers(mods uint32) string {
	var keys []string
	for _, m := range []struct {
		mask  uint32
		label string
	}{{modControl, "Ctrl"}, {modOption, "Alt"}, {modShift, "Shift"}, {modCommand, "Win"}} {
		if mods&m.mask != 0 {
			keys = append(keys, m.label)
		}
	}
	return strings.Join(keys, "+")
}
func (s shortcut) displayLabel() string {
	keys := desktopModifiers(s.Modifiers)
	if s.DoubleTap {
		return keys + " → " + keys
	}
	if s.Label == "Space" {
		s.Label = localized("Space")
	}
	if keys == "" {
		return s.Label
	}
	return keys + "+" + s.Label
}

const (
	findShortcutLabel   = "Ctrl+F"
	copyShortcutHint    = " (Ctrl+C)"
	saveShortcutHint    = " (Ctrl+S)"
	defaultChordExample = "Ctrl"
	defaultTapExample   = "Alt"
)
