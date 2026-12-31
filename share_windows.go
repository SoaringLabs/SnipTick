package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// Windows.ApplicationModel.DataTransfer, via the desktop interop interface.
// Keep the source stream local until a share target requests its data.
var (
	runtimeAPI       = windows.NewLazySystemDLL("combase.dll")
	createString     = runtimeAPI.NewProc("WindowsCreateString")
	deleteString     = runtimeAPI.NewProc("WindowsDeleteString")
	getFactory       = runtimeAPI.NewProc("RoGetActivationFactory")
	createFileStream = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateStreamOnFileEx")
	streamOverStream = windows.NewLazySystemDLL("shcore.dll").NewProc("CreateRandomAccessStreamOverStream")
	iidShareInterop  = guid("3a3dcd6c-3eab-43dc-bcde-45671ce800c8")
	iidShareManager  = guid("a5caee9b-8708-49d1-8d36-67d25a8da00c")
	iidStreamRef     = guid("857309dc-3fbf-4e7d-986f-ef3b1a07a964")
	iidStream        = guid("905a0fe1-bc53-11df-8c49-001e4fc686da")
	iidUnknown       = guid("00000000-0000-0000-c000-000000000046")
	iidAgile         = guid("94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90")
	// TypedEventHandler<DataTransferManager, DataRequestedEventArgs>.
	iidRequested   = guid("ec6f9cc8-46d0-5e0e-b4d2-7d7773ae37a0")
	shareVT        = [4]uintptr{windows.NewCallback(shareQuery), windows.NewCallback(shareAddRef), windows.NewCallback(shareRelease), windows.NewCallback(shareRequested)}
	shareCallbacks sync.Map
	currentShare   *shareBinding
	errShare       = errors.New("Windows share sheet unavailable")
)

func hstring(s string) uintptr {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0
	}
	var h uintptr
	hr, _, _ := createString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	if hrFailed(hr) {
		return 0
	}
	return h
}

func activationFactory(class string, iid *windows.GUID) *comObject {
	name := hstring(class)
	if name == 0 {
		return nil
	}
	defer deleteString.Call(name)
	var obj *comObject
	hr, _, _ := getFactory.Call(name, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	if hrFailed(hr) {
		return nil
	}
	return obj
}

type shareBinding struct {
	manager *comObject
	token   int64
}

func (b *shareBinding) close() {
	if b == nil || b.manager == nil {
		return
	}
	b.manager.invoke(7, uintptr(b.token))
	b.manager.release()
	b.manager = nil
	if currentShare == b {
		currentShare = nil
	}
}

// The ABI object contains no Go references. Windows can retain it after
// ShowShareUIForWindow returns, even when the preview window is dismissed.
type shareDelegate struct {
	vt   uintptr
	refs atomic.Int32
}
type shareState struct {
	pin  runtime.Pinner
	path string
}

func shareQuery(d *shareDelegate, iid *windows.GUID, out **shareDelegate) uintptr {
	*out = nil
	if *iid != iidUnknown && *iid != iidAgile && *iid != iidRequested {
		return 0x80004002
	}
	*out = d
	shareAddRef(d)
	return 0
}
func shareAddRef(d *shareDelegate) uintptr { return uintptr(d.refs.Add(1)) }
func shareRelease(d *shareDelegate) uintptr {
	n := d.refs.Add(-1)
	if n == 0 {
		if entry, ok := shareCallbacks.LoadAndDelete(d); ok {
			entry.(*shareState).pin.Unpin()
		}
	}
	return uintptr(n)
}

func shareScreenshot(owner uintptr, path string) error {
	if streamOverStream.Find() != nil || createFileStream.Find() != nil {
		return errShare
	}
	factory := activationFactory("Windows.ApplicationModel.DataTransfer.DataTransferManager", &iidShareInterop)
	if factory == nil {
		return errShare
	}
	defer factory.release()
	currentShare.close()
	b := &shareBinding{}
	if hrFailed(factory.invoke(3, owner, uintptr(unsafe.Pointer(&iidShareManager)), uintptr(unsafe.Pointer(&b.manager)))) || b.manager == nil {
		return errShare
	}
	d := &shareDelegate{vt: uintptr(unsafe.Pointer(&shareVT[0]))}
	d.refs.Store(1)
	s := &shareState{path: path}
	s.pin.Pin(d)
	shareCallbacks.Store(d, s)
	defer shareRelease(d)
	if hrFailed(b.manager.invoke(6, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&b.token)))) {
		b.manager.release()
		return errShare
	}
	currentShare = b
	if hrFailed(factory.invoke(4, owner)) {
		b.close()
		return errShare
	}
	time.AfterFunc(2*time.Minute, func() { mygo.RunOnMain(b.close) })
	return nil
}

func shareRequested(d *shareDelegate, _ uintptr, event *comObject) uintptr {
	entry, ok := shareCallbacks.Load(d)
	if !ok {
		return 0x80004005
	}
	path := entry.(*shareState).path
	var request, data, properties *comObject
	if hrFailed(event.invoke(6, uintptr(unsafe.Pointer(&request)))) || request == nil {
		return 0x80004005
	}
	defer request.release()
	if hrFailed(request.invoke(6, uintptr(unsafe.Pointer(&data)))) || data == nil {
		return 0x80004005
	}
	defer data.release()
	if hrFailed(data.invoke(7, uintptr(unsafe.Pointer(&properties)))) || properties == nil {
		return 0x80004005
	}
	defer properties.release()
	title := hstring(filepath.Base(path))
	defer deleteString.Call(title)
	if hrFailed(properties.invoke(7, title)) {
		return 0x80004005
	}
	var file, stream, ref *comObject
	hr, _, _ := createFileStream.Call(uintptr(unsafe.Pointer(wstr(path))), 0x40, 0, 0, 0, uintptr(unsafe.Pointer(&file)))
	if hrFailed(hr) || file == nil {
		return 0x80004005
	}
	defer file.release()
	hr, _, _ = streamOverStream.Call(uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(&iidStream)), uintptr(unsafe.Pointer(&stream)))
	if hrFailed(hr) || stream == nil {
		return 0x80004005
	}
	defer stream.release()
	factory := activationFactory("Windows.Storage.Streams.RandomAccessStreamReference", &iidStreamRef)
	if factory == nil {
		return 0x80004005
	}
	defer factory.release()
	if hrFailed(factory.invoke(8, uintptr(unsafe.Pointer(stream)), uintptr(unsafe.Pointer(&ref)))) || ref == nil {
		return 0x80004005
	}
	defer ref.release()
	return data.invoke(21, uintptr(unsafe.Pointer(ref))) // IDataPackage::SetBitmap
}
