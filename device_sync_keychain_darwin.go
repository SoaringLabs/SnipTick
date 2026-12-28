//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static CFMutableDictionaryRef snpSyncKeyQuery(const char *service, const char *account) {
	CFMutableDictionaryRef query = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef id = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(query, kSecAttrService, svc);
	CFDictionarySetValue(query, kSecAttrAccount, id);
	CFRelease(svc);
	CFRelease(id);
	return query;
}

static OSStatus snpSyncKeySet(const char *service, const char *account, const void *key, size_t count) {
	CFMutableDictionaryRef query = snpSyncKeyQuery(service, account);
	CFDataRef data = CFDataCreate(NULL, key, count);
	CFDictionarySetValue(query, kSecValueData, data);
	OSStatus status = SecItemAdd(query, NULL);
	if (status == errSecDuplicateItem) {
		CFDictionaryRemoveValue(query, kSecValueData);
		const void *keys[] = {kSecValueData};
		const void *values[] = {data};
		CFDictionaryRef update = CFDictionaryCreate(NULL, keys, values, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		status = SecItemUpdate(query, update);
		CFRelease(update);
	}
	CFRelease(data);
	CFRelease(query);
	return status;
}

static OSStatus snpSyncKeyGet(const char *service, const char *account, void **key, size_t *count) {
	CFMutableDictionaryRef query = snpSyncKeyQuery(service, account);
	CFDictionarySetValue(query, kSecReturnData, kCFBooleanTrue);
	CFTypeRef result = NULL;
	OSStatus status = SecItemCopyMatching(query, &result);
	CFRelease(query);
	if (status == errSecSuccess) {
		CFDataRef data = (CFDataRef)result;
		*count = CFDataGetLength(data);
		*key = malloc(*count);
		if (*key == NULL) status = errSecAllocate;
		else memcpy(*key, CFDataGetBytePtr(data), *count);
		CFRelease(result);
	}
	return status;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

const deviceSyncIdentityKeyAccount = "identity-ed25519-v1"

type keychainDeviceIdentityStore struct{}

func (keychainDeviceIdentityStore) LoadSeed() ([]byte, error) {
	service := C.CString(appBundleID + ".sync")
	account := C.CString(deviceSyncIdentityKeyAccount)
	defer C.free(unsafe.Pointer(service))
	defer C.free(unsafe.Pointer(account))

	var data unsafe.Pointer
	var size C.size_t
	status := C.snpSyncKeyGet(service, account, &data, &size)
	if status == C.errSecItemNotFound {
		return nil, errSyncIdentityNotFound
	}
	if status != C.errSecSuccess {
		return nil, fmt.Errorf("load sync identity from Keychain: OSStatus %d", int(status))
	}
	defer C.free(data)
	return C.GoBytes(data, C.int(size)), nil
}

func (keychainDeviceIdentityStore) SaveSeed(seed []byte) error {
	service := C.CString(appBundleID + ".sync")
	account := C.CString(deviceSyncIdentityKeyAccount)
	defer C.free(unsafe.Pointer(service))
	defer C.free(unsafe.Pointer(account))

	raw := C.CBytes(seed)
	defer C.free(raw)
	status := C.snpSyncKeySet(service, account, raw, C.size_t(len(seed)))
	if status != C.errSecSuccess {
		return fmt.Errorf("save sync identity to Keychain: OSStatus %d", int(status))
	}
	return nil
}
