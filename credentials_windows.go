package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Native generic credentials use local persistence. In particular a sync
// identity must not roam to a second PC logged into the same domain account.
type credential struct {
	Flags, Type             uint32
	Target, Comment         *uint16
	LastWritten             windows.Filetime
	Size                    uint32
	Data                    *byte
	Persist, AttributeCount uint32
	Attributes              uintptr
	Alias, User             *uint16
}

var (
	advapi     = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi.NewProc("CredReadW")
	credWrite  = advapi.NewProc("CredWriteW")
	credDelete = advapi.NewProc("CredDeleteW")
	credFree   = advapi.NewProc("CredFree")
)

const identityKey = "/sync/identity-ed25519-v1"

func putCredential(key string, secret []byte) error {
	if len(secret) == 0 || len(secret) > 2560 {
		return errAIKey
	}
	name, err := windows.UTF16PtrFromString(appBundleID + key)
	if err != nil {
		return err
	}
	user, _ := windows.UTF16PtrFromString(appDisplayName())
	value := credential{Type: 1, Target: name, User: user, Persist: 2, Data: &secret[0], Size: uint32(len(secret))}
	r, _, err := credWrite.Call(uintptr(unsafe.Pointer(&value)), 0)
	runtime.KeepAlive(secret)
	if r == 0 {
		return err
	}
	return nil
}

func getCredential(key string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(appBundleID + key)
	if err != nil {
		return nil, err
	}
	var value *credential
	r, _, err := credRead.Call(uintptr(unsafe.Pointer(name)), 1, 0, uintptr(unsafe.Pointer(&value)))
	if r == 0 {
		return nil, err
	}
	defer credFree.Call(uintptr(unsafe.Pointer(value)))
	if value.Size == 0 || value.Data == nil || value.Size > 2560 {
		return nil, errors.New("invalid credential size")
	}
	return append([]byte(nil), unsafe.Slice(value.Data, value.Size)...), nil
}

func saveAIKey(id, key string) error {
	if err := putCredential("/ai/"+id, []byte(key)); err != nil {
		return errAIKey
	}
	return nil
}
func loadAIKey(id string) (string, error) {
	data, err := getCredential("/ai/" + id)
	if err != nil {
		return "", errAIKey
	}
	return string(data), nil
}
func deleteAIKey(id string) error {
	name, err := windows.UTF16PtrFromString(appBundleID + "/ai/" + id)
	if err != nil {
		return errAIKey
	}
	r, _, err := credDelete.Call(uintptr(unsafe.Pointer(name)), 1, 0)
	if r == 0 && !errors.Is(err, syscall.Errno(1168)) {
		return errAIKey
	}
	return nil
}

type nativeIdentityStore struct{}

func (nativeIdentityStore) LoadSeed() ([]byte, error) {
	seed, err := getCredential(identityKey)
	if errors.Is(err, windows.ERROR_NOT_FOUND) {
		return nil, errSyncIdentityNotFound
	}
	return seed, err
}
func (nativeIdentityStore) SaveSeed(seed []byte) error { return putCredential(identityKey, seed) }
