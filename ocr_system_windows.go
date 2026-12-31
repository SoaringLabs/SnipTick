package main

import (
	"errors"
	"image"
	"math"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"sniptick/internal/capture"
	"sniptick/internal/winocr"
)

var (
	iidBufferFactory = guid("71af914d-c10f-484b-bc50-14bc623b3a27")
	iidBufferBytes   = guid("905a0fef-bc53-11df-8c49-001e4fc686da")
	iidBitmapStatics = guid("df0385db-672f-4a9d-806e-c2442f343e86")
	iidOCRStatics    = guid("5bffa85a-3384-3540-9940-699120d428a8")
	iidAsyncInfo     = guid("00000036-0000-0000-c000-000000000046")
	rawString        = runtimeAPI.NewProc("WindowsGetStringRawBuffer")
	errWindowsOCR    = errors.New("system text recognition unavailable")
)

// Keep the out parameter off the movable goroutine stack while its
// address is passed through the variadic COM call.
//
//go:uintptrescapes
func (obj *comObject) object(index int, args ...uintptr) *comObject {
	var out *comObject
	var pin runtime.Pinner
	pin.Pin(&out)
	defer pin.Unpin()
	params := append(args, uintptr(unsafe.Pointer(&out)))
	if hrFailed(obj.invoke(index, params...)) {
		return nil
	}
	return out
}
func (obj *comObject) query(iid *windows.GUID) *comObject {
	return obj.object(0, uintptr(unsafe.Pointer(iid)))
}
func (obj *comObject) stringAt(index int) string {
	var value uintptr
	if hrFailed(obj.invoke(index, uintptr(unsafe.Pointer(&value)))) || value == 0 {
		return ""
	}
	defer deleteString.Call(value)
	var length uint32
	address, _, _ := rawString.Call(value, uintptr(unsafe.Pointer(&length)))
	if address == 0 || length > 1<<22 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(nativePointer(address)), length))
}
func awaitOCR(op *comObject) *comObject {
	info := op.query(&iidAsyncInfo)
	if info == nil {
		return nil
	}
	defer info.release()
	until := time.Now().Add(20 * time.Second)
	for time.Now().Before(until) {
		var status uint32
		if hrFailed(info.invoke(7, uintptr(unsafe.Pointer(&status)))) {
			return nil
		}
		if status == 1 {
			return op.object(8)
		}
		if status != 0 {
			return nil
		}
		time.Sleep(8 * time.Millisecond)
	}
	info.invoke(9)
	return nil
}
func winBitmap(src *image.RGBA) *comObject {
	factory := activationFactory("Windows.Storage.Streams.Buffer", &iidBufferFactory)
	if factory == nil {
		return nil
	}
	defer factory.release()
	w, h := src.Rect.Dx(), src.Rect.Dy()
	n := uintptr(w * h * 4)
	buffer := factory.object(6, n)
	if buffer == nil {
		return nil
	}
	defer buffer.release()
	bytes := buffer.query(&iidBufferBytes)
	if bytes == nil {
		return nil
	}
	defer bytes.release()
	var base *byte
	if hrFailed(bytes.invoke(3, uintptr(unsafe.Pointer(&base)))) || base == nil {
		return nil
	}
	dest := unsafe.Slice(base, n)
	for y := 0; y < h; y++ {
		capture.CopyBGRA(dest[y*w*4:(y+1)*w*4], src.Pix[y*src.Stride:])
	}
	if hrFailed(buffer.invoke(8, n)) {
		return nil
	}
	statics := activationFactory("Windows.Graphics.Imaging.SoftwareBitmap", &iidBitmapStatics)
	if statics == nil {
		return nil
	}
	defer statics.release()
	// BitmapPixelFormat.Bgra8 and BitmapAlphaMode.Ignore.
	return statics.object(10, uintptr(unsafe.Pointer(buffer)), 87, uintptr(w), uintptr(h), 2)
}
func eachObject(v *comObject, visit func(*comObject)) {
	if v == nil {
		return
	}
	defer v.release()
	var count uint32
	if hrFailed(v.invoke(7, uintptr(unsafe.Pointer(&count)))) || count > 65536 {
		return
	}
	for i := uint32(0); i < count; i++ {
		if obj := v.object(6, uintptr(i)); obj != nil {
			visit(obj)
			obj.release()
		}
	}
}
func systemOCR(img *image.RGBA) (winocr.Result, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := runtimeAPI.NewProc("RoInitialize").Call(1)
	if hrFailed(hr) {
		return winocr.Result{}, errWindowsOCR
	}
	defer runtimeAPI.NewProc("RoUninitialize").Call()
	factory := activationFactory("Windows.Media.Ocr.OcrEngine", &iidOCRStatics)
	if factory == nil {
		return winocr.Result{}, errWindowsOCR
	}
	defer factory.release()
	engine := factory.object(10)
	if engine == nil {
		return winocr.Result{}, errWindowsOCR
	}
	defer engine.release()
	var maxDimension uint32
	if hrFailed(factory.invoke(6, uintptr(unsafe.Pointer(&maxDimension)))) || maxDimension < 64 {
		return winocr.Result{}, errWindowsOCR
	}
	src := img
	if max(img.Rect.Dx(), img.Rect.Dy()) > int(maxDimension) {
		src = capture.Thumbnail(img, int(maxDimension), int(maxDimension))
	}
	bitmap := winBitmap(src)
	if bitmap == nil {
		return winocr.Result{}, errWindowsOCR
	}
	defer bitmap.release()
	op := engine.object(6, uintptr(unsafe.Pointer(bitmap)))
	if op == nil {
		return winocr.Result{}, errWindowsOCR
	}
	defer op.release()
	result := awaitOCR(op)
	if result == nil {
		return winocr.Result{}, errWindowsOCR
	}
	defer result.release()
	sx := float64(img.Rect.Dx()) / float64(src.Rect.Dx())
	sy := float64(img.Rect.Dy()) / float64(src.Rect.Dy())
	var lines []winocr.Line
	eachObject(result.object(6), func(raw *comObject) {
		l := winocr.Line{Text: raw.stringAt(7), Score: 1}
		var boxes []image.Rectangle
		eachObject(raw.object(6), func(word *comObject) {
			var b [4]float32
			if hrFailed(word.invoke(6, uintptr(unsafe.Pointer(&b)))) {
				return
			}
			r := image.Rect(int(float64(b[0])*sx), int(float64(b[1])*sy), int(math.Ceil(float64(b[0]+b[2])*sx)), int(math.Ceil(float64(b[1]+b[3])*sy)))
			boxes = append(boxes, r)
			l.Box = l.Box.Union(r.Add(img.Rect.Min))
		})
		if l.Text != "" && !l.Box.Empty() {
			l.Text = winocr.SystemLineText(l.Text, boxes)
			lines = append(lines, l)
		}
	})
	return winocr.Assemble(lines), nil
}
