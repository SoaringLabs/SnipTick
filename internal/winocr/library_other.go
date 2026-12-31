//go:build !windows

package winocr

import (
	"errors"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

func loadRuntime(dir string) (uintptr, error) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return 0, errors.New("run OCR integration tests on Windows or Apple silicon")
	}
	path := filepath.Join(dir, "libonnxruntime.dylib")
	if err := verifyAsset(path, "6c2f8af5def6e533f17383a4f07dc4eabbd4807d242a478b69f62fcfbe3c1dd3"); err != nil {
		return 0, err
	}
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, err
	}
	return purego.Dlsym(h, "OrtGetApiBase")
}
func modelPath(s string) (unsafe.Pointer, error) { return unsafe.Pointer(&[]byte(s + "\x00")[0]), nil }
