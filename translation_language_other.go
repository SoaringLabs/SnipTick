//go:build (!darwin && !windows) || ios

package main

func detectTranslationLanguage(string) string { return "" }
