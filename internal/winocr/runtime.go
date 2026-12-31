// Package winocr is the offline PP-OCRv4 backend for the isolated Windows
// OCR worker. It also builds on macOS for native CPU and image parity tests.
// No model, runtime, or screen data is fetched or uploaded by this package.
package winocr

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	detectorFile   = "ch_PP-OCRv4_det_infer.onnx"
	recognizerFile = "ch_PP-OCRv4_rec_infer.onnx"
	detectorSHA    = "d2a7720d45a54257208b1e13e36a8479894cb74155a5efe29462512d42f49da9"
	recognizerSHA  = "48fc40f24f6d2a207a2b1091d3437eb3cc3eb6b676dc3ef9c37384005483683b"
)

// Only the public CPU C API is required. The ordinals are offsetof(OrtApi,
// field)/sizeof(void*) in onnxruntime_c_api.h v1.22.0 (ORT_API_VERSION 22).
// Using the versioned function table avoids a platform compiler/CRT dependency
// in the main application. All model pointers belong to the worker process.
type ort struct {
	message                                                                                                               func(uintptr) string
	createEnv                                                                                                             func(int32, string, *uintptr) uintptr
	createSession                                                                                                         func(uintptr, unsafe.Pointer, uintptr, *uintptr) uintptr
	run                                                                                                                   func(uintptr, uintptr, **byte, *uintptr, uintptr, **byte, uintptr, *uintptr) uintptr
	options, allocator                                                                                                    func(*uintptr) uintptr
	disableArena, disableMemPattern                                                                                       func(uintptr) uintptr
	optimization, intra, inter                                                                                            func(uintptr, int32) uintptr
	inputName, outputName                                                                                                 func(uintptr, uintptr, uintptr, **byte) uintptr
	tensor                                                                                                                func(uintptr, *float32, uintptr, *int64, uintptr, int32, *uintptr) uintptr
	data                                                                                                                  func(uintptr, **float32) uintptr
	element                                                                                                               func(uintptr, *int32) uintptr
	dimensionCount, shape, metadata                                                                                       func(uintptr, *uintptr) uintptr
	dimensions                                                                                                            func(uintptr, *int64, uintptr) uintptr
	cpuInfo                                                                                                               func(int32, int32, *uintptr) uintptr
	free                                                                                                                  func(uintptr, *byte) uintptr
	releaseEnv, releaseStatus, releaseMemory, releaseSession, releaseValue, releaseShape, releaseOptions, releaseMetadata func(uintptr)
	lookup                                                                                                                func(uintptr, uintptr, string, **byte) uintptr
	config                                                                                                                func(uintptr, string, string) uintptr
}
type model struct {
	session       uintptr
	input, output *byte
}
type Engine struct {
	api                  ort
	env, alloc, memory   uintptr
	detector, recognizer model
	chars                []string
}

func verifyAsset(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != want {
		return fmt.Errorf("offline OCR asset mismatch: %s", filepath.Base(path))
	}
	return nil
}
func (a *ort) bind(symbol uintptr) error {
	var base func() *[2]uintptr
	purego.RegisterFunc(&base, symbol)
	entry := base()
	if entry == nil || entry[0] == 0 {
		return errors.New("invalid ONNX Runtime interface")
	}
	var get func(uint32) *[131]uintptr
	purego.RegisterFunc(&get, entry[0])
	v := get(22)
	if v == nil {
		return errors.New("ONNX Runtime API 22 unavailable")
	}
	for idx, ptr := range map[int]any{
		2: &a.message, 3: &a.createEnv, 7: &a.createSession, 9: &a.run, 10: &a.options,
		17: &a.disableMemPattern, 19: &a.disableArena, 23: &a.optimization, 24: &a.intra, 25: &a.inter,
		36: &a.inputName, 37: &a.outputName, 49: &a.tensor, 51: &a.data, 60: &a.element, 61: &a.dimensionCount,
		62: &a.dimensions, 65: &a.shape, 69: &a.cpuInfo, 76: &a.free, 78: &a.allocator,
		92: &a.releaseEnv, 93: &a.releaseStatus, 94: &a.releaseMemory, 95: &a.releaseSession, 96: &a.releaseValue,
		99: &a.releaseShape, 100: &a.releaseOptions, 111: &a.metadata, 116: &a.lookup, 118: &a.releaseMetadata, 130: &a.config,
	} {
		if v[idx] == 0 {
			return fmt.Errorf("missing ORT interface member %d", idx)
		}
		purego.RegisterFunc(ptr, v[idx])
	}
	return nil
}
func (a *ort) check(status uintptr) error {
	if status == 0 {
		return nil
	}
	defer a.releaseStatus(status)
	return errors.New(a.message(status))
}

func Open(dir string) (*Engine, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for file, sum := range map[string]string{detectorFile: detectorSHA, recognizerFile: recognizerSHA} {
		if err = verifyAsset(filepath.Join(abs, file), sum); err != nil {
			return nil, err
		}
	}
	symbol, err := loadRuntime(abs)
	if err != nil {
		return nil, err
	}
	e := &Engine{}
	if err = e.api.bind(symbol); err != nil {
		return nil, err
	}
	if err = e.init(abs); err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}
func (e *Engine) init(dir string) error {
	a := &e.api
	if err := a.check(a.createEnv(3, "SnipTick", &e.env)); err != nil {
		return err
	}
	if err := a.check(a.allocator(&e.alloc)); err != nil {
		return err
	}
	if err := a.check(a.cpuInfo(1, 0, &e.memory)); err != nil {
		return err
	}
	var opts uintptr
	if err := a.check(a.options(&opts)); err != nil {
		return err
	}
	defer a.releaseOptions(opts)
	// Keep an idle worker quiet on battery and bound simultaneous CPU work.
	for _, status := range []uintptr{
		a.intra(opts, int32(min(3, max(1, runtime.NumCPU()/2)))), a.inter(opts, 1),
		a.optimization(opts, 99), a.disableMemPattern(opts), a.disableArena(opts),
		a.config(opts, "session.intra_op.allow_spinning", "0"),
		a.config(opts, "session.inter_op.allow_spinning", "0"),
	} {
		if err := a.check(status); err != nil {
			return err
		}
	}
	load := func(m *model, name string) error {
		path, err := modelPath(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := a.check(a.createSession(e.env, path, opts, &m.session)); err != nil {
			return err
		}
		if err := a.check(a.inputName(m.session, 0, e.alloc, &m.input)); err != nil {
			return err
		}
		return a.check(a.outputName(m.session, 0, e.alloc, &m.output))
	}
	if err := load(&e.detector, detectorFile); err != nil {
		return err
	}
	if err := load(&e.recognizer, recognizerFile); err != nil {
		return err
	}
	var metadata uintptr
	if err := a.check(a.metadata(e.recognizer.session, &metadata)); err != nil {
		return err
	}
	defer a.releaseMetadata(metadata)
	var raw *byte
	if err := a.check(a.lookup(metadata, e.alloc, "character", &raw)); err != nil {
		return err
	}
	if raw == nil {
		return errors.New("OCR alphabet missing")
	}
	defer a.free(e.alloc, raw)
	n := 0
	for n < 1<<20 && *(*byte)(unsafe.Add(unsafe.Pointer(raw), n)) != 0 {
		n++
	}
	if n <= 0 || n >= 1<<20 {
		return errors.New("invalid OCR alphabet")
	}
	words := strings.Split(strings.TrimSuffix(string(unsafe.Slice(raw, n)), "\n"), "\n")
	e.chars = append([]string{""}, words...)
	e.chars = append(e.chars, " ")
	return nil
}
func (e *Engine) Close() {
	a := &e.api
	for _, m := range []*model{&e.detector, &e.recognizer} {
		if m.input != nil {
			a.free(e.alloc, m.input)
		}
		if m.output != nil {
			a.free(e.alloc, m.output)
		}
		if m.session != 0 {
			a.releaseSession(m.session)
		}
		*m = model{}
	}
	if e.memory != 0 {
		a.releaseMemory(e.memory)
		e.memory = 0
	}
	if e.env != 0 {
		a.releaseEnv(e.env)
		e.env = 0
	}
}

// run lends the output tensor only for the duration of consume. In particular
// it never makes a Go copy of the recognizer's full softmax distribution.
func (e *Engine) run(m *model, values []float32, dims [4]int64, consume func([]int64, []float32) error) error {
	a := &e.api
	if m.session == 0 || len(values) == 0 {
		return errors.New("closed OCR session or empty tensor")
	}
	var input, output, shape uintptr
	var pin runtime.Pinner
	pin.Pin(&values[0])
	defer pin.Unpin()
	if err := a.check(a.tensor(e.memory, &values[0], uintptr(len(values))*4, &dims[0], 4, 1, &input)); err != nil {
		return err
	}
	defer a.releaseValue(input)
	if err := a.check(a.run(m.session, 0, &m.input, &input, 1, &m.output, 1, &output)); err != nil {
		return err
	}
	defer a.releaseValue(output)
	if err := a.check(a.shape(output, &shape)); err != nil {
		return err
	}
	defer a.releaseShape(shape)
	var kind int32
	if err := a.check(a.element(shape, &kind)); err != nil {
		return err
	}
	var rank uintptr
	if err := a.check(a.dimensionCount(shape, &rank)); err != nil {
		return err
	}
	if rank == 0 || rank > 8 || kind != 1 {
		return errors.New("unexpected OCR tensor layout")
	}
	out := make([]int64, rank)
	if err := a.check(a.dimensions(shape, &out[0], rank)); err != nil {
		return err
	}
	n := int64(1)
	for _, v := range out {
		if v <= 0 || v > (64<<20)/n {
			return errors.New("oversized OCR output")
		}
		n *= v
	}
	var raw *float32
	if err := a.check(a.data(output, &raw)); err != nil {
		return err
	}
	if raw == nil {
		return errors.New("missing OCR output")
	}
	return consume(out, unsafe.Slice(raw, n))
}
