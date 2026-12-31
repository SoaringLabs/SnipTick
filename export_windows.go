package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/tiff"
	"golang.org/x/sys/windows"
)

var (
	ole32           = windows.NewLazySystemDLL("ole32.dll")
	createCOM       = ole32.NewProc("CoCreateInstance")
	initApartment   = ole32.NewProc("CoInitializeEx")
	createShellItem = shell32.NewProc("SHCreateItemFromParsingName")
)

func wstr(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func guid(id string) windows.GUID {
	g, err := windows.GUIDFromString("{" + id + "}")
	if err != nil {
		panic(err)
	}
	return g
}

type comObject struct{ vt *[128]uintptr }

//go:uintptrescapes
func (obj *comObject) invoke(index int, args ...uintptr) uintptr {
	params := [16]uintptr{uintptr(unsafe.Pointer(obj))}
	copy(params[1:], args)
	ret, _, _ := syscall.SyscallN(obj.vt[index], params[:len(args)+1]...)
	runtime.KeepAlive(obj)
	return ret
}
func (obj *comObject) release() { obj.invoke(2) }
func hrFailed(hr uintptr) bool  { return int32(hr) < 0 }

func saveScreenshot(configuredFolder, format string, capturedAt time.Time, parent *mygo.Window, data []byte) (path string, err error) {
	folder := screenshotSaveFolder(configuredFolder)
	name := screenshotExportFilename(capturedAt, format)
	path, err = runFileDialog(parent, func(owner uintptr) (string, error) {
		return saveDialog(owner, folder, name, format)
	})
	if err != nil || path == "" {
		return path, err
	}
	return path, writeScreenshotExport(path, data)
}

// Shell dialogs can pump a private modal message loop. Run all their COM
// operations, including releasing returned shell items, on the caller's own
// STA. Only a HWND crosses threads. This keeps the main event loop available
// for redraws, pending OCR, and the result of the background save.
func runFileDialog(parent *mygo.Window, show func(uintptr) (string, error)) (string, error) {
	var owner uintptr
	if parent != nil {
		owner = parent.NativeHandle()
		if owner == 0 {
			return "", nil
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := initApartment.Call(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if hrFailed(hr) {
		return "", fmt.Errorf("initialize file dialog: HRESULT %x", hr)
	}
	defer windows.CoUninitialize()
	return show(owner)
}

func openScreenshotFolder(o mygo.OpenDialogOptions) ([]string, error) {
	path, err := runFileDialog(o.Parent, func(owner uintptr) (string, error) {
		clsid := guid("dc1c5a9c-e88a-4dde-a5a1-60f82a20aef7")
		iid := guid("d57c7288-d4ad-4768-be02-9d969532d960")
		var dlg *comObject
		hr, _, _ := createCOM.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dlg)))
		if hrFailed(hr) || dlg == nil {
			return "", fmt.Errorf("open folder dialog: HRESULT %x", hr)
		}
		defer dlg.release()
		const pickFolders = 0x20
		if err := setDialogOptions(dlg, pickFolders); err != nil {
			return "", err
		}
		dlg.invoke(18, uintptr(unsafe.Pointer(wstr(o.ButtonLabel))))
		return showFileDialog(dlg, owner, o.DefaultPath, o.Title)
	})
	if err != nil || path == "" {
		return nil, err
	}
	return []string{path}, nil
}

func setDialogOptions(dlg *comObject, extra uintptr) error {
	var options uint32
	const forceFileSystem = 0x40
	const pathMustExist = 0x800
	const noChangeDir = 8
	if hrFailed(dlg.invoke(10, uintptr(unsafe.Pointer(&options)))) ||
		hrFailed(dlg.invoke(9, uintptr(options)|extra|forceFileSystem|pathMustExist|noChangeDir)) {
		return errors.New("configure file dialog")
	}
	return nil
}

// IFileDialog::SetDefaultExtension keeps the suffix in sync with changes to
// the format picker, before Windows performs the overwrite confirmation.
func saveDialog(owner uintptr, folder, name, format string) (string, error) {
	clsid := guid("c0b4e2f3-ba21-4773-8dba-335ec946eb8b")
	iid := guid("84bccd23-5fde-4cdb-aea4-af64b83d78ab")
	var dlg *comObject
	hr, _, _ := createCOM.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dlg)))
	if hrFailed(hr) || dlg == nil {
		return "", fmt.Errorf("open save panel: HRESULT %x", hr)
	}
	defer dlg.release()
	type spec struct{ label, pattern *uint16 }
	formats := [...]string{screenshotFormatPNG, screenshotFormatJPEG, screenshotFormatTIFF, screenshotFormatWebP}
	patterns := [...]string{"*.png", "*.jpeg;*.jpg", "*.tiff;*.tif", "*.webp"}
	var filters [4]spec
	index := 0
	for i, f := range formats {
		filters[i] = spec{wstr(f), wstr(patterns[i])}
		if f == format {
			index = i
		}
	}
	const overwritePrompt = 2
	if err := setDialogOptions(dlg, overwritePrompt); err != nil {
		return "", err
	}
	if hrFailed(dlg.invoke(4, uintptr(len(filters)), uintptr(unsafe.Pointer(&filters[0])))) ||
		hrFailed(dlg.invoke(5, uintptr(index+1))) ||
		hrFailed(dlg.invoke(22, uintptr(unsafe.Pointer(wstr(strings.ToLower(formats[index])))))) {
		return "", errors.New("set screenshot save formats")
	}
	dlg.invoke(15, uintptr(unsafe.Pointer(wstr(name))))
	return showFileDialog(dlg, owner, folder, localized("Save Screenshot"))
}

func showFileDialog(dlg *comObject, owner uintptr, folder, title string) (string, error) {
	iidItem := guid("43826d1e-e718-42ee-bc55-a1e261c37bfe")
	var item *comObject
	hr, _, _ := createShellItem.Call(uintptr(unsafe.Pointer(wstr(folder))), 0, uintptr(unsafe.Pointer(&iidItem)), uintptr(unsafe.Pointer(&item)))
	if !hrFailed(hr) && item != nil {
		dlg.invoke(12, uintptr(unsafe.Pointer(item)))
		item.release()
	}
	dlg.invoke(17, uintptr(unsafe.Pointer(wstr(title))))
	hr = dlg.invoke(3, owner)
	if uint32(hr) == 0x800704c7 {
		return "", nil
	} // ERROR_CANCELLED
	if hrFailed(hr) {
		return "", fmt.Errorf("show file dialog: HRESULT %x", hr)
	}
	var chosen *comObject
	if hrFailed(dlg.invoke(20, uintptr(unsafe.Pointer(&chosen)))) || chosen == nil {
		return "", errors.New("read selected file")
	}
	defer chosen.release()
	var path *uint16
	if hrFailed(chosen.invoke(5, 0x80058000, uintptr(unsafe.Pointer(&path)))) || path == nil {
		return "", errors.New("read selected path")
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}

func encodeNativeScreenshot(path string, data []byte, contentType string) error {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	switch contentType {
	case "public.jpeg":
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: 94})
	case "public.tiff":
		err = tiff.Encode(f, img, &tiff.Options{Compression: tiff.Deflate, Predictor: true})
	default:
		err = errors.New("unknown export format")
	}
	return errors.Join(err, f.Close())
}

func openScreenshotAction(handle nativeHandle, path string, share bool, _ ui.Rect) {
	var err error
	if share {
		err = shareScreenshot(handle, path)
	} else {
		err = mygo.Shell.OpenPath(path)
	}
	app.previews.finishScreenshotSystemAction(&app, err == nil, err != nil)
}
