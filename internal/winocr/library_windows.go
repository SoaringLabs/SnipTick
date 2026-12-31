package winocr

import (
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func loadRuntime(dir string) (uintptr, error) {
	path := filepath.Join(dir, "onnxruntime.dll")
	hash := "579b636403983254346a5c1d80bd28f1519cd1e284cd204f8d4ff41f8d711559"
	if runtime.GOARCH == "arm64" {
		hash = "79281671a386ed1baab9dbdbb09fe55f99577011472e9526cf9d0b468bb6bcc7"
	}
	if err := verifyAsset(path, hash); err != nil {
		return 0, err
	}
	// Never search PATH or the working directory for an OCR dependency.
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32|windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR)
	if err != nil {
		return 0, err
	}
	return windows.GetProcAddress(h, "OrtGetApiBase")
}
func modelPath(s string) (unsafe.Pointer, error) {
	v, err := windows.UTF16PtrFromString(s)
	return unsafe.Pointer(v), err
}
