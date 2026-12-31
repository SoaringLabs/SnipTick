package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"sniptick/internal/capture"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"golang.org/x/sys/windows"
)

type clipboardResult uint8

const (
	clipboardSkipped clipboardResult = iota
	clipboardCopied
	clipboardFailed
)

var (
	openClipboard              = user32.NewProc("OpenClipboard")
	closeClipboard             = user32.NewProc("CloseClipboard")
	emptyClipboard             = user32.NewProc("EmptyClipboard")
	setClipboardData           = user32.NewProc("SetClipboardData")
	getClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	registerClipboardFormat    = user32.NewProc("RegisterClipboardFormatW")
	globalAlloc                = kernel32.NewProc("GlobalAlloc")
	globalLock                 = kernel32.NewProc("GlobalLock")
	globalUnlock               = kernel32.NewProc("GlobalUnlock")
	globalFree                 = kernel32.NewProc("GlobalFree")
)

func clipboardChangeCount() int64 {
	n, _, _ := getClipboardSequenceNumber.Call()
	return int64(uint32(n))
}
func winFormat(name string) uintptr {
	p, _ := windows.UTF16PtrFromString(name)
	f, _, _ := registerClipboardFormat.Call(uintptr(unsafe.Pointer(p)))
	return f
}

type clipboardBlock struct{ format, mem uintptr }

func allocateBlock(format uintptr, size int, fill func([]byte)) clipboardBlock {
	if format == 0 || size == 0 {
		return clipboardBlock{}
	}
	mem, _, _ := globalAlloc.Call(2, uintptr(size)) // GMEM_MOVEABLE
	if mem == 0 {
		return clipboardBlock{}
	}
	data, _, _ := globalLock.Call(mem)
	if data == 0 {
		globalFree.Call(mem)
		return clipboardBlock{}
	}
	fill(unsafe.Slice((*byte)(nativePointer(data)), size))
	globalUnlock.Call(mem)
	return clipboardBlock{format, mem}
}

func byteBlock(format uintptr, data []byte) clipboardBlock {
	return allocateBlock(format, len(data), func(dst []byte) { copy(dst, data) })
}

func releaseBlocks(blocks []clipboardBlock) {
	for _, block := range blocks {
		if block.mem != 0 {
			globalFree.Call(block.mem)
		}
	}
}

// Capture and OCR finish asynchronously. Check the clipboard generation
// inside the open interval before clearing it. On success Windows owns each
// HGLOBAL, including when SnipTick exits immediately afterwards.
func putBlocks(owner uintptr, expected int64, blocks ...clipboardBlock) clipboardResult {
	defer releaseBlocks(blocks)
	if owner == 0 || len(blocks) == 0 {
		return clipboardFailed
	}
	for _, b := range blocks {
		if b.mem == 0 {
			return clipboardFailed
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for retry := 0; ; retry++ {
		if ok, _, _ := openClipboard.Call(owner); ok != 0 {
			break
		}
		if retry == 5 {
			return clipboardFailed
		}
		time.Sleep(time.Duration(retry+1) * time.Millisecond)
	}
	defer closeClipboard.Call()
	if expected >= 0 && clipboardChangeCount() != expected {
		return clipboardSkipped
	}
	if ok, _, _ := emptyClipboard.Call(); ok == 0 {
		return clipboardFailed
	}
	var copied bool
	for i, b := range blocks {
		if ok, _, _ := setClipboardData.Call(b.format, b.mem); ok != 0 {
			blocks[i].mem = 0
			copied = true
		}
	}
	if copied {
		return clipboardCopied
	}
	return clipboardFailed
}

func putImage(owner uintptr, data []byte, img *image.RGBA, expected int64) clipboardResult {
	if len(data) == 0 || img == nil || !capture.ValidSize(img.Rect.Dx(), img.Rect.Dy()) {
		return clipboardFailed
	}
	return putBlocks(owner, expected, byteBlock(winFormat("PNG"), data), dibBlock(img))
}

func dibBlock(img *image.RGBA) clipboardBlock {
	return allocateBlock(8, 40+4*img.Rect.Dx()*img.Rect.Dy(), func(b []byte) { capture.DIB(b, img) })
}

// Only read a frozen, fully annotated image. Build the preview and native
// bitmap alongside PNG compression, before opening the shared clipboard.
// The UI remains free to cancel. A newer copy still wins in putBlocks.
func encodeAndCopy(owner uintptr, img *image.RGBA, expected int64, live func() bool) ([]byte, *image.RGBA, clipboardResult, error) {
	if img == nil || !capture.ValidSize(img.Rect.Dx(), img.Rect.Dy()) {
		return nil, nil, clipboardFailed, errors.New("invalid screenshot dimensions")
	}
	var dib clipboardBlock
	var thumb *image.RGBA
	prepare := func() {
		dib = dibBlock(img)
		thumb = capture.Thumbnail(img, 624, 328)
	}
	var group sync.WaitGroup
	if img.Rect.Dx()*img.Rect.Dy() >= 512<<10 && runtime.GOMAXPROCS(0) >= 3 {
		group.Go(prepare)
	} else {
		prepare()
	}
	data, err := capture.Encode(img)
	group.Wait()
	if err != nil || !live() {
		releaseBlocks([]clipboardBlock{dib})
		return data, thumb, clipboardSkipped, err
	}
	result := putBlocks(owner, expected, byteBlock(winFormat("PNG"), data), dib)
	return data, thumb, result, nil
}

func writeClipboard(data []byte) clipboardResult {
	if len(data) == 0 {
		return clipboardFailed
	}
	// Native OLE advertises PNG, CF_DIB and CF_DIBV5, rendering the fallback
	// formats on request. Re-copying a pin never decodes it on the UI thread.
	rep := transfer.Lazy(transfer.PNG, func() ([]byte, error) { return data, nil })
	if err := mygo.Clipboard.Write(transfer.New(transfer.NewItem(rep))); err != nil {
		return clipboardFailed
	}
	app.notifySyncedRecopy(data)
	return clipboardCopied
}

func putText(owner uintptr, text string, expected int64) clipboardResult {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	raw, err := windows.UTF16FromString(text)
	if err != nil || len(raw) < 2 {
		return clipboardFailed
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(&raw[0])), len(raw)*2)
	return putBlocks(owner, expected, byteBlock(13, data)) // CF_UNICODETEXT
}

func writeRecognizedText(text string, expected int64) clipboardResult {
	r := putText(app.settings.NativeHandle(), text, expected)
	if r == clipboardCopied {
		app.notifySyncedOCRText(text)
	}
	return r
}

var writeTranslationClipboard = func(text string) clipboardResult {
	return putText(app.settings.NativeHandle(), text, clipboardChangeCount())
}

type nativeSyncClipboard struct{}

func (nativeSyncClipboard) ChangeCount() int64 { return clipboardChangeCount() }
func (nativeSyncClipboard) WriteSilentText(text string, expected int64) bool {
	return putText(syncOwner.Load(), text, expected) == clipboardCopied
}
func (nativeSyncClipboard) WriteSilentPNG(data []byte, expected int64) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !capture.ValidSize(cfg.Width, cfg.Height) {
		return false
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	rgba, ok := img.(*image.RGBA)
	if !ok {
		rgba = capture.Thumbnail(img, cfg.Width, cfg.Height)
	}
	return putImage(syncOwner.Load(), data, rgba, expected) == clipboardCopied
}
