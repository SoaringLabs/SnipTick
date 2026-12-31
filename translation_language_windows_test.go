package main

import (
	"testing"
	"unsafe"
)

func TestWindowsLanguageDetection(t *testing.T) {
	if unsafe.Sizeof(languageOptions{}) != 80 || unsafe.Sizeof(languageBag{}) != 64 || unsafe.Sizeof(languageRange{}) != 72 {
		t.Fatalf("unexpected ELS ABI %d %d %d", unsafe.Sizeof(languageOptions{}), unsafe.Sizeof(languageBag{}), unsafe.Sizeof(languageRange{}))
	}
	for _, pair := range [][2]string{{"文件保存位置，区域和方案", "zh-Hans"}, {"這個應用程式可以擷取螢幕畫面", "zh-Hant"}, {"画像をコピーする", "ja"}, {"스크린샷을 복사합니다", "ko"}, {"Hello, take a screenshot.", "en"}, {"Bonjour, les captures sont dans le dossier.", "fr"}, {"Die Bilder und das Fenster", "de"}, {"Hola, gracias por la captura.", "es"}, {"Всем привет!", "ru"}, {"٠١٢ مرحبا", "ar"}, {" ...123!", ""}} {
		if got := fallbackLanguage(pair[0]); got != pair[1] {
			t.Errorf("fallback for %q = %q (want %q)", pair[0], got, pair[1])
		}
	}
	for _, pair := range [][2]string{{"This is a test of the screenshot translation language picker.", "en"}, {"请将这段文字翻译成英语，保留主要内容以及图片中的标点符号。", "zh-Hans"}} {
		if got := detectTranslationLanguage(pair[0]); got != pair[1] {
			t.Errorf("system detection for %q = %q", pair[0], got)
		}
	}
}
