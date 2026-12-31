package main

import (
	"errors"
	"image"
	"runtime"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"sniptick/internal/capture"
	"sniptick/internal/markup"
)

var (
	getDC              = user32.NewProc("GetDC")
	releaseDC          = user32.NewProc("ReleaseDC")
	createDC           = gdi32.NewProc("CreateCompatibleDC")
	deleteDC           = gdi32.NewProc("DeleteDC")
	createDIB          = gdi32.NewProc("CreateDIBSection")
	selectObject       = gdi32.NewProc("SelectObject")
	deleteObject       = gdi32.NewProc("DeleteObject")
	bitBlt             = gdi32.NewProc("BitBlt")
	gdiFlush           = gdi32.NewProc("GdiFlush")
	getCursorPos       = user32.NewProc("GetCursorPos")
	monitorInfo        = user32.NewProc("GetMonitorInfoW")
	getWindowRect      = user32.NewProc("GetWindowRect")
	getAffinity        = user32.NewProc("GetWindowDisplayAffinity")
	isIconic           = user32.NewProc("IsIconic")
	isHung             = user32.NewProc("IsHungAppWindow")
	printWindow        = user32.NewProc("PrintWindow")
	dwmWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	dwmFlush           = dwmapi.NewProc("DwmFlush")
	enumWindowCallback = windows.NewCallback(catalogWindow)
)

type pixelRect struct{ Left, Top, Right, Bottom int32 }

func (r pixelRect) rect() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

type displayInfo struct {
	mygo.Display
	physical image.Rectangle
}

func (d displayInfo) controlArea() ui.Rect {
	work := d.WorkArea
	return ui.Rect{X: float32(work.X - d.Bounds.X), Y: float32(work.Y - d.Bounds.Y), W: float32(work.Width), H: float32(work.Height)}
}

func describeDisplay(d mygo.Display) (displayInfo, bool) {
	var info struct {
		Size          uint32
		Monitor, Work pixelRect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := monitorInfo.Call(uintptr(d.ID), uintptr(unsafe.Pointer(&info)))
	r := info.Monitor.rect()
	return displayInfo{d, r}, ok != 0 && capture.ValidSize(r.Dx(), r.Dy()) && d.ScaleFactor > 0
}
func cursorPixels() image.Point {
	var p struct{ X, Y int32 }
	getCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return image.Pt(int(p.X), int(p.Y))
}

type bitmapHeader struct {
	Size               uint32
	Width, Height      int32
	Planes, Bits       uint16
	Compression, Bytes uint32
	Xppm, Yppm         int32
	Colors, Important  uint32
}

// One top-down DIB per capture worker. Reuse both the GDI allocation and the
// destination between scroll frames. The creating thread also releases the DC.
type desktopReader struct {
	screen, dc, bitmap, old uintptr
	bits                    unsafe.Pointer
	area                    image.Rectangle
	image                   *image.RGBA
}

func newDesktopReader(area image.Rectangle) (*desktopReader, error) {
	w, h := area.Dx(), area.Dy()
	if !capture.ValidSize(w, h) {
		return nil, errors.New("invalid display size")
	}
	r := &desktopReader{area: area}
	r.screen, _, _ = getDC.Call(0)
	if r.screen == 0 {
		return nil, errors.New("screen not available")
	}
	r.dc, _, _ = createDC.Call(r.screen)
	if r.dc != 0 {
		header := bitmapHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
		r.bitmap, _, _ = createDIB.Call(r.screen, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&r.bits)), 0, 0)
		if r.bitmap != 0 && r.bits != nil {
			r.old, _, _ = selectObject.Call(r.dc, r.bitmap)
		}
	}
	if r.old == 0 || r.old == ^uintptr(0) {
		r.close()
		return nil, errors.New("could not allocate desktop bitmap")
	}
	return r, nil
}
func (r *desktopReader) close() {
	if r.old != 0 && r.old != ^uintptr(0) {
		selectObject.Call(r.dc, r.old)
	}
	if r.bitmap != 0 {
		deleteObject.Call(r.bitmap)
	}
	if r.dc != 0 {
		deleteDC.Call(r.dc)
	}
	if r.screen != 0 {
		releaseDC.Call(0, r.screen)
	}
	*r = desktopReader{}
}
func (r *desktopReader) grab(hwnd uintptr) ([]byte, error) {
	w, h := r.area.Dx(), r.area.Dy()
	var ok uintptr
	if hwnd != 0 {
		if !windows.IsWindowVisible(windows.HWND(hwnd)) || protectedWindow(hwnd) {
			return nil, errors.New("window unavailable")
		}
		if hung, _, _ := isHung.Call(hwnd); hung != 0 {
			return nil, errors.New("window is not responding")
		}
		// PW_RENDERFULLCONTENT includes composed child surfaces. Never paint
		// over a protected window using another capture method.
		ok, _, _ = printWindow.Call(hwnd, r.dc, 2)
	} else {
		const srccopy = 0x00CC0020
		const captureblt = 0x40000000
		ok, _, _ = bitBlt.Call(r.dc, 0, 0, uintptr(w), uintptr(h), r.screen, uintptr(r.area.Min.X), uintptr(r.area.Min.Y), srccopy|captureblt)
	}
	if ok == 0 {
		return nil, errors.New("Windows could not read the screen")
	}
	gdiFlush.Call()
	return unsafe.Slice((*byte)(r.bits), w*h*4), nil
}
func (r *desktopReader) read(hwnd uintptr) (*image.RGBA, error) {
	w, h := r.area.Dx(), r.area.Dy()
	raw, err := r.grab(hwnd)
	if err != nil {
		return nil, err
	}
	if r.image == nil {
		r.image = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	capture.CopyBGRA(r.image.Pix, raw)
	return r.image, nil
}
func capturePixels(area image.Rectangle, hwnd uintptr) (*image.RGBA, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, err := newDesktopReader(area)
	if err != nil {
		return nil, err
	}
	defer r.close()
	return r.read(hwnd)
}

type visibleWindow struct {
	handle      uintptr
	pid         uint32
	rect, frame image.Rectangle
	protected   bool
}
type winCatalog struct {
	owner    uint32
	settings uintptr
	windows  []visibleWindow
}

func getCatalog(settings uintptr) []visibleWindow {
	cat := winCatalog{owner: windows.GetCurrentProcessId(), settings: settings}
	// EnumWindows passes the original address back as LPARAM even if a
	// callback grows the capture goroutine's stack.
	var pin runtime.Pinner
	pin.Pin(&cat)
	defer pin.Unpin()
	_ = windows.EnumWindows(enumWindowCallback, unsafe.Pointer(&cat))
	return cat.windows
}
func protectedWindow(hwnd uintptr) bool {
	var affinity uint32
	ok, _, _ := getAffinity.Call(hwnd, uintptr(unsafe.Pointer(&affinity)))
	return ok != 0 && affinity != 0
}
func catalogWindow(hwnd uintptr, ptr unsafe.Pointer) uintptr {
	if !windows.IsWindowVisible(windows.HWND(hwnd)) {
		return 1
	}
	cat := (*winCatalog)(ptr)
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	if pid == cat.owner && hwnd != cat.settings {
		return 1
	}
	if minimized, _, _ := isIconic.Call(hwnd); minimized != 0 {
		return 1
	}
	var hidden uint32
	dwmWindowAttribute.Call(hwnd, 14, uintptr(unsafe.Pointer(&hidden)), 4)
	if hidden != 0 {
		return 1
	}
	var class [128]uint16
	windows.GetClassName(windows.HWND(hwnd), &class[0], int32(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "WorkerW", "Progman", "tooltips_class32", "SysShadow", "TaskListThumbnailWnd", "Windows.UI.Core.CoreWindow.Host":
		return 1
	}
	var frame, ext pixelRect
	if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&frame))); ok == 0 {
		return 1
	}
	rect := frame.rect()
	if hr, _, _ := dwmWindowAttribute.Call(hwnd, 9, uintptr(unsafe.Pointer(&ext)), unsafe.Sizeof(ext)); !hrFailed(hr) && !ext.rect().Empty() {
		rect = ext.rect().Intersect(rect)
	}
	if rect.Dx() < 8 || rect.Dy() < 8 {
		return 1
	}
	cat.windows = append(cat.windows, visibleWindow{hwnd, pid, rect, frame.rect(), protectedWindow(hwnd)})
	return 1
}
func targets(catalog []visibleWindow, display image.Rectangle) []markup.Window {
	var out []markup.Window
	for _, w := range catalog {
		r := w.rect.Intersect(display)
		if r.Empty() {
			continue
		}
		out = append(out, markup.Window{Handle: w.handle, Bounds: r.Sub(display.Min)})
	}
	return out
}
func occludedWindow(catalog []visibleWindow, handle uintptr, screen image.Rectangle) (visibleWindow, bool) {
	for i, w := range catalog {
		if w.handle != handle {
			continue
		}
		r := w.rect.Intersect(screen)
		for _, other := range catalog[:i] {
			if other.rect.Overlaps(r) {
				return w, true
			}
		}
		return w, false
	}
	return visibleWindow{}, false
}
func readWindow(w visibleWindow, screen image.Rectangle) (*image.RGBA, error) {
	var pid uint32
	var now pixelRect
	windows.GetWindowThreadProcessId(windows.HWND(w.handle), &pid)
	getWindowRect.Call(w.handle, uintptr(unsafe.Pointer(&now)))
	if pid != w.pid || w.protected || now.rect() != w.frame {
		return nil, errors.New("selected window changed")
	}
	img, err := capturePixels(w.frame, w.handle)
	if err != nil {
		return nil, err
	}
	r := w.rect.Intersect(screen).Sub(w.frame.Min)
	if !r.In(img.Bounds()) || r.Empty() {
		return nil, errors.New("selected window is out of bounds")
	}
	// Some apps decline PrintWindow but still return success with an
	// entirely blank surface. Do not substitute a different app's pixels.
	sample := img.RGBAAt(r.Min.X, r.Min.Y)
	if sample.R|sample.G|sample.B == 0 {
		nonempty := false
		for y := r.Min.Y; y < r.Max.Y && !nonempty; y += max(1, r.Dy()/80) {
			for x := r.Min.X; x < r.Max.X; x += max(1, r.Dx()/100) {
				c := img.RGBAAt(x, y)
				if c.R|c.G|c.B != 0 {
					nonempty = true
					break
				}
			}
		}
		if !nonempty {
			return nil, errors.New("blank window surface")
		}
	}
	return img.SubImage(r).(*image.RGBA), nil
}
