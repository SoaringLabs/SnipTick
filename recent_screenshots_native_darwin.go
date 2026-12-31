//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"sync"
	"time"
	"unsafe"
)

type recentActionState = C.SNPRecentActionState

const (
	recentStateIdle    = C.SNPRecentActionIdle
	recentStateBusy    = C.SNPRecentActionBusy
	recentStateSuccess = C.SNPRecentActionSuccess
	recentStateError   = C.SNPRecentActionError
)

func hideNativeRecentLightbox() { C.SNPHideRecentLightbox() }

var (
	tzCacheMu   sync.Mutex
	tzCacheName string
	tzCacheLoc  *time.Location
)

func liveLocalTime(base time.Time) time.Time {
	var nameBuf [128]C.char
	offset := int(C.SNPCurrentTimeZoneOffsetSeconds(&nameBuf[0], C.size_t(len(nameBuf))))
	name := C.GoString(&nameBuf[0])

	var loc *time.Location
	if name != "" {
		tzCacheMu.Lock()
		if tzCacheName == name && tzCacheLoc != nil {
			loc = tzCacheLoc
		}
		tzCacheMu.Unlock()
		if loc == nil {
			if loaded, err := time.LoadLocation(name); err == nil {
				tzCacheMu.Lock()
				tzCacheName = name
				tzCacheLoc = loaded
				tzCacheMu.Unlock()
				loc = loaded
			}
		}
	}
	if loc == nil {
		if name == "" {
			name = "Local"
		}
		loc = time.FixedZone(name, offset)
	}
	return base.In(loc)
}

func withCLightboxState(st recentLightboxState, fn func(*C.SNPRecentLightboxState)) {
	cTitle := C.CString(st.Title)
	cSpecs := C.CString(st.Specs)
	cCopy := C.CString(st.CopyLabel)
	cSave := C.CString(st.SaveLabel)
	var cToast *C.char
	if st.ToastText != "" {
		cToast = C.CString(st.ToastText)
	}
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cSpecs))
		C.free(unsafe.Pointer(cCopy))
		C.free(unsafe.Pointer(cSave))
		if cToast != nil {
			C.free(unsafe.Pointer(cToast))
		}
	}()
	cs := C.SNPRecentLightboxState{
		title:      cTitle,
		specs:      cSpecs,
		isLatest:   C.bool(st.IsLatest),
		canPrev:    C.bool(st.CanPrev),
		canNext:    C.bool(st.CanNext),
		copyState:  st.CopyState,
		copyLabel:  cCopy,
		saveState:  st.SaveState,
		saveLabel:  cSave,
		toastText:  cToast,
		toastError: C.bool(st.ToastError),
	}
	fn(&cs)
}

func showRecentLightbox(handle nativeHandle, data []byte, state recentLightboxState) bool {
	var ok bool
	withCLightboxState(state, func(cs *C.SNPRecentLightboxState) {
		ok = C.SNPShowRecentLightbox(
			handle,
			unsafe.Pointer(unsafe.SliceData(data)),
			C.size_t(len(data)),
			cs,
		) != 0
	})
	return ok
}
func updateRecentLightbox(state recentLightboxState) {
	withCLightboxState(state, func(cs *C.SNPRecentLightboxState) {
		C.SNPUpdateRecentLightboxState(cs)
	})
}

//export SNPRecentLightboxStep
func SNPRecentLightboxStep(delta C.int) {
	app.stepRecentLightbox(int(delta))
}

//export SNPRecentLightboxCopy
func SNPRecentLightboxCopy() {
	app.copyRecentLightbox()
}

//export SNPRecentLightboxSave
func SNPRecentLightboxSave() {
	app.saveRecentLightbox()
}
