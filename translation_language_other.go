//go:build !darwin || ios

package main

func detectTranslationLanguage(string) string { return "" }
