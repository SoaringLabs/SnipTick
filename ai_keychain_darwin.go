//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static CFMutableDictionaryRef snpAIKeyQuery(const char *service, const char *account) {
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

static OSStatus snpAIKeySet(const char *service, const char *account, const void *key, size_t count) {
	CFMutableDictionaryRef query = snpAIKeyQuery(service, account);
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

static OSStatus snpAIKeyGet(const char *service, const char *account, void **key, size_t *count) {
	CFMutableDictionaryRef query = snpAIKeyQuery(service, account);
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

static OSStatus snpAIKeyDelete(const char *service, const char *account) {
	CFMutableDictionaryRef query = snpAIKeyQuery(service, account);
	OSStatus status = SecItemDelete(query);
	CFRelease(query);
	return status == errSecItemNotFound ? errSecSuccess : status;
}
*/
import "C"

import "unsafe"

func withAIKeyID(id string, use func(*C.char, *C.char) C.OSStatus) error {
	service, account := C.CString(appBundleID+".ai"), C.CString(id)
	defer C.free(unsafe.Pointer(service))
	defer C.free(unsafe.Pointer(account))
	if use(service, account) != C.errSecSuccess {
		return errAIKey
	}
	return nil
}

func saveAIKey(id, key string) error {
	return withAIKeyID(id, func(service, account *C.char) C.OSStatus {
		data := C.CBytes([]byte(key))
		defer C.free(data)
		return C.snpAIKeySet(service, account, data, C.size_t(len(key)))
	})
}

func loadAIKey(id string) (string, error) {
	var data unsafe.Pointer
	var size C.size_t
	err := withAIKeyID(id, func(service, account *C.char) C.OSStatus {
		return C.snpAIKeyGet(service, account, &data, &size)
	})
	if err != nil {
		return "", err
	}
	defer C.free(data)
	return C.GoStringN((*C.char)(data), C.int(size)), nil
}

func deleteAIKey(id string) error {
	return withAIKeyID(id, func(service, account *C.char) C.OSStatus { return C.snpAIKeyDelete(service, account) })
}
