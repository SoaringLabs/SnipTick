package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"image"
	"image/color"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"sniptick/internal/capture"
)

// This must run in a separate process. Station assignment is process wide.
// Never read, clear or write the interactive user's clipboard, even on error.
func TestWindowsPrivateClipboard(t *testing.T) {
	if os.Getenv("SNIPTICK_WINDOWS_INTEGRATION") != "1" {
		t.Skip("opt-in private window station")
	}
	if os.Getenv("SNIPTICK_CLIPBOARD_CHILD") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestWindowsPrivateClipboard$", "-test.count=1")
		cmd.Env = append(os.Environ(), "SNIPTICK_CLIPBOARD_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated clipboard: %v\n%s", err, out)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	name := "SnipTickTest" + hex.EncodeToString(nonce[:])
	getStation := user32.NewProc("GetProcessWindowStation")
	setStation := user32.NewProc("SetProcessWindowStation")
	getDesktop := user32.NewProc("GetThreadDesktop")
	setDesktop := user32.NewProc("SetThreadDesktop")
	parent, _, _ := getStation.Call()
	thread := uintptr(windows.GetCurrentThreadId())
	previous, _, _ := getDesktop.Call(thread)
	if parent == 0 || previous == 0 {
		t.Fatal("missing original station")
	}
	// CWF_CREATE_ONLY and a random name preclude opening an existing station.
	station, _, err := user32.NewProc("CreateWindowStationW").Call(uintptr(unsafe.Pointer(wstr(name))), 1, 0x037f, 0)
	if station == 0 || station == parent {
		t.Fatalf("create private station: %v", err)
	}
	defer user32.NewProc("CloseWindowStation").Call(station)
	if ok, _, err := setStation.Call(station); ok == 0 {
		t.Fatal(err)
	}
	defer setStation.Call(parent)
	desk, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(wstr(name))), 0, 0, 0, 0x01ff, 0)
	if desk == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("CloseDesktop").Call(desk)
	if ok, _, err := setDesktop.Call(desk); ok == 0 {
		t.Fatal(err)
	}
	defer setDesktop.Call(previous)
	readName := func(object uintptr) string {
		var buf [128]uint16
		ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(object, 2, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), 0)
		if ok == 0 {
			return ""
		}
		return windows.UTF16ToString(buf[:])
	}
	active, _, _ := getStation.Call()
	current, _, _ := getDesktop.Call(thread)
	if active == parent || current == previous || readName(active) != name || readName(current) != name {
		t.Fatal("private station or desktop not active")
	}
	var flags [3]uint32 // USEROBJECTFLAGS
	if ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(active, 1, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), 0); ok == 0 || flags[2]&1 != 0 {
		t.Fatal("expected a noninteractive window station")
	}
	if owner, _, _ := user32.NewProc("GetClipboardOwner").Call(); owner != 0 {
		t.Fatal("unexpected clipboard owner in private station")
	}
	if n, _, _ := user32.NewProc("CountClipboardFormats").Call(); n != 0 {
		t.Fatal("unexpected data in fresh clipboard")
	}
	const messageOnly = ^uintptr(2) // HWND_MESSAGE
	owner, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wstr("STATIC"))), 0, 0, 0, 0, 1, 1, messageOnly, 0, 0, 0)
	if owner == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyWindow").Call(owner)
	check := func(format uintptr, want []byte) {
		t.Helper()
		if ok, _, err := openClipboard.Call(owner); ok == 0 {
			t.Fatal(err)
		}
		defer closeClipboard.Call()
		mem, _, _ := user32.NewProc("GetClipboardData").Call(format)
		length, _, _ := kernel32.NewProc("GlobalSize").Call(mem)
		if mem == 0 || length < uintptr(len(want)) {
			t.Fatalf("clipboard format %d: %d bytes, want at least %d", format, length, len(want))
		}
		ptr, _, _ := globalLock.Call(mem)
		if ptr == 0 {
			t.Fatal("locked clipboard data unavailable")
		}
		defer globalUnlock.Call(mem)
		if !bytes.Equal(unsafe.Slice((*byte)(nativePointer(ptr)), len(want)), want) {
			t.Fatalf("clipboard format %d differs", format)
		}
	}
	before := clipboardChangeCount()
	if putText(owner, "one\n截图", before) != clipboardCopied {
		t.Fatal("text was not copied")
	}
	out, _ := windows.UTF16FromString("one\r\n截图")
	want := unsafe.Slice((*byte)(unsafe.Pointer(&out[0])), len(out)*2)
	check(13, want)
	src := image.NewRGBA(image.Rect(0, 0, 11, 9))
	for y := range 9 {
		for x := range 11 {
			src.SetRGBA(x, y, color.RGBA{byte(x * 19), byte(y * 21), 147, 255})
		}
	}
	img := src.SubImage(image.Rect(3, 1, 10, 8)).(*image.RGBA)
	data, err := capture.Encode(img)
	if err != nil {
		t.Fatal(err)
	}
	syncOwner.Store(owner)
	defer syncOwner.Store(0)
	receiver := nativeSyncClipboard{}
	if receiver.WriteSilentPNG(data, before) {
		t.Fatal("overwrote a more recent text copy")
	}
	check(13, want)
	if receiver.WriteSilentPNG(data[:len(data)/2], receiver.ChangeCount()) {
		t.Fatal("incomplete synced PNG replaced the clipboard")
	}
	check(13, want)
	if !receiver.WriteSilentPNG(data, receiver.ChangeCount()) {
		t.Fatal("image was not copied")
	}
	check(winFormat("PNG"), data)
	dib := make([]byte, 40+4*img.Rect.Dx()*img.Rect.Dy())
	if !capture.DIB(dib, img) {
		t.Fatal("invalid DIB")
	}
	check(8, dib)
	alphaSrc := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	alphaExpected := image.NewRGBA(alphaSrc.Rect)
	for y := range 3 {
		for x := range 4 {
			alphaSrc.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 0})
			alphaExpected.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	alphaSrc.SetNRGBA(1, 0, color.NRGBA{200, 100, 50, 128})
	alphaExpected.SetRGBA(1, 0, color.RGBA{228, 177, 152, 255})
	alphaSrc.SetNRGBA(2, 0, color.NRGBA{13, 11, 37, 255})
	alphaExpected.SetRGBA(2, 0, color.RGBA{13, 11, 37, 255})
	alphaSrc.SetNRGBA(3, 2, color.NRGBA{0, 0, 0, 128})
	alphaExpected.SetRGBA(3, 2, color.RGBA{127, 127, 127, 255})
	alphaData, err := capture.Encode(alphaSrc)
	if err != nil {
		t.Fatal(err)
	}
	if !receiver.WriteSilentPNG(alphaData, receiver.ChangeCount()) {
		t.Fatal("transparent image was not copied")
	}
	check(winFormat("PNG"), alphaData)
	alphaDIB := make([]byte, 40+4*alphaExpected.Rect.Dx()*alphaExpected.Rect.Dy())
	if !capture.DIB(alphaDIB, alphaExpected) {
		t.Fatal("invalid white-composited DIB")
	}
	check(8, alphaDIB)
	sequence := clipboardChangeCount()
	if _, _, result, err := encodeAndCopy(owner, img, sequence, func() bool { return false }); err != nil || result != clipboardSkipped || clipboardChangeCount() != sequence {
		t.Fatalf("canceled capture reached clipboard: %v %v", result, err)
	}
	if data, thumb, result, err := encodeAndCopy(owner, img, sequence, func() bool { return true }); err != nil || result != clipboardCopied || thumb.Bounds().Size() != img.Rect.Size() {
		t.Fatalf("capture copy: %v %v", result, err)
	} else {
		check(winFormat("PNG"), data)
		check(8, dib)
	}
}

// Supply a zero owner and stop before any clipboard access. Include the
// native DIB allocation, compression and thumbnail, excluding the handoff.
func BenchmarkWindowsCapturePreparation(b *testing.B) {
	for _, dim := range []struct {
		name string
		w, h int
	}{{"HD", 1920, 1080}, {"4K", 3840, 2160}} {
		b.Run(dim.name, func(b *testing.B) {
			src := image.NewRGBA(image.Rect(0, 0, dim.w, dim.h))
			for y := range dim.h {
				for x := range dim.w {
					c := color.RGBA{242, 243, 248, 255}
					if x < 175 {
						c = color.RGBA{224, 225, 233, 255}
					} else if x < dim.w-85 && y%41 < 9 && x%68 < 55 {
						c = color.RGBA{44, 46, 54, 255}
					}
					src.SetRGBA(x, y, c)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				data, thumb, result, err := encodeAndCopy(0, src, 0, func() bool { return false })
				if err != nil || len(data) == 0 || thumb == nil || result != clipboardSkipped {
					b.Fatal("invalid prepared capture")
				}
			}
		})
	}
}
