//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"sync"
	"unsafe"
)

var localizedStrings sync.Map

// The bundle's language is chosen at launch. Cache strings used on each
// preview animation frame so rendering doesn't repeatedly cross into AppKit.
func localized(english string) string {
	if value, ok := localizedStrings.Load(english); ok {
		return value.(string)
	}
	key := C.CString(english)
	defer C.free(unsafe.Pointer(key))
	value := C.SNPCopyLocalizedString(key)
	if value == nil {
		return english
	}
	defer C.free(unsafe.Pointer(value))
	translation := C.GoString(value)
	localizedStrings.Store(english, translation)
	return translation
}

func (s shortcut) displayLabel() string {
	if s.Label == "Space" {
		s.Label = localized("Space")
	}
	return s.String()
}

func desktopModifiers(mods uint32) string { return modifierSymbols(mods) }

const (
	findShortcutLabel   = "⌘F"
	copyShortcutHint    = " (⌘C)"
	saveShortcutHint    = " (⌘S)"
	defaultChordExample = "⌘"
	defaultTapExample   = "⌃"
)
