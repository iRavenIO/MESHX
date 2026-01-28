//go:build darwin

package do

import (
	"context"
	"errors"
	"fmt"
	"sync"

	/*
		#cgo CFLAGS: -x objective-c
		#cgo LDFLAGS: -framework Security -framework Foundation -framework CoreFoundation

		#import <Security/Security.h>
		#import <Foundation/Foundation.h>
		#import <CoreFoundation/CoreFoundation.h>

		typedef struct {
			char *value;
			int   length;
			char *err;
		} result_t;

		static result_t keychain_get(const char *service, const char *account) {
			result_t r = {NULL, 0, NULL};
			CFStringRef svc = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
			CFStringRef acc = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
			CFMutableDictionaryRef query = CFDictionaryCreateMutable(kCFAllocatorDefault, 0, NULL, NULL);
			CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
			CFDictionarySetValue(query, kSecAttrService, svc);
			CFDictionarySetValue(query, kSecAttrAccount, acc);
			CFDictionarySetValue(query, kSecReturnData, kCFBooleanTrue);

			CFDataRef data = NULL;
			OSStatus status = SecItemCopyMatching(query, (CFTypeRef *)&data);
			CFRelease(query);
			CFRelease(svc);
			CFRelease(acc);

			if (status == errSecItemNotFound) {
				// Not found is a normal case, return empty.
				return r;
			}
			if (status != errSecSuccess) {
				r.err = strdup("keychain read failed");
				return r;
			}

			CFIndex len = CFDataGetLength(data);
			r.value = (char *)malloc(len + 1);
			memcpy(r.value, CFDataGetBytePtr(data), len);
			r.value[len] = '\0';
			r.length = (int)len;
			CFRelease(data);
			return r;
		}

		static result_t keychain_set(const char *service, const char *account, const char *value) {
			result_t r = {NULL, 0, NULL};
			CFStringRef svc = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
			CFStringRef acc = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
			CFDataRef val = CFDataCreate(kCFAllocatorDefault, (UInt8 *)value, strlen(value));

			CFMutableDictionaryRef query = CFDictionaryCreateMutable(kCFAllocatorDefault, 0, NULL, NULL);
			CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
			CFDictionarySetValue(query, kSecAttrService, svc);
			CFDictionarySetValue(query, kSecAttrAccount, acc);

			// Try update first.
			CFMutableDictionaryRef update = CFDictionaryCreateMutable(kCFAllocatorDefault, 0, NULL, NULL);
			CFDictionarySetValue(update, kSecValueData, val);

			OSStatus status = SecItemUpdate(query, update);
			if (status == errSecItemNotFound) {
				// Item does not exist; add it.
				CFDictionarySetValue(query, kSecValueData, val);
				status = SecItemAdd(query, NULL);
			}
			CFRelease(query);
			CFRelease(update);
			CFRelease(svc);
			CFRelease(acc);
			CFRelease(val);

			if (status != errSecSuccess) {
				r.err = strdup("keychain write failed");
			}
			return r;
		}

		static result_t keychain_delete(const char *service, const char *account) {
			result_t r = {NULL, 0, NULL};
			CFStringRef svc = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
			CFStringRef acc = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);

			CFMutableDictionaryRef query = CFDictionaryCreateMutable(kCFAllocatorDefault, 0, NULL, NULL);
			CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
			CFDictionarySetValue(query, kSecAttrService, svc);
			CFDictionarySetValue(query, kSecAttrAccount, acc);

			OSStatus status = SecItemDelete(query);
			CFRelease(query);
			CFRelease(svc);
			CFRelease(acc);

			if (status != errSecSuccess && status != errSecItemNotFound) {
				r.err = strdup("keychain delete failed");
			}
			return r;
		}

		static void free_result(result_t *r) {
			if (r->value) free(r->value);
			if (r->err) free(r->err);
		}
	*/
	"C"
	"unsafe"
)

const keychainService = "meshx-manager"

// KeychainStore implements SecureStore using macOS Keychain Services.
// Thread-safe; all operations serialize through a mutex because the
// Security framework is not fully concurrent-safe from Go goroutines.
type KeychainStore struct {
	mu      sync.Mutex
	service string
}

// NewKeychainStore returns a KeychainStore bound to the meshx-manager
// keychain service namespace.
func NewKeychainStore() *KeychainStore {
	return &KeychainStore{service: keychainService}
}

func (ks *KeychainStore) GetSecret(_ context.Context, key string) (string, error) {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	cSvc := C.CString(ks.service)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cSvc))
	defer C.free(unsafe.Pointer(cKey))

	res := C.keychain_get(cSvc, cKey)
	defer C.free_result(&res)

	if res.err != nil {
		return "", errors.New(C.GoString(res.err))
	}
	if res.value == nil {
		return "", nil // key not found → empty, no error
	}
	return C.GoString(res.value), nil
}

func (ks *KeychainStore) SetSecret(_ context.Context, key, value string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	cSvc := C.CString(ks.service)
	cKey := C.CString(key)
	cVal := C.CString(value)
	defer C.free(unsafe.Pointer(cSvc))
	defer C.free(unsafe.Pointer(cKey))
	defer C.free(unsafe.Pointer(cVal))

	res := C.keychain_set(cSvc, cKey, cVal)
	defer C.free_result(&res)

	if res.err != nil {
		return fmt.Errorf("keychain set %s: %s", key, C.GoString(res.err))
	}
	return nil
}

func (ks *KeychainStore) DeleteSecret(_ context.Context, key string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	cSvc := C.CString(ks.service)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cSvc))
	defer C.free(unsafe.Pointer(cKey))

	res := C.keychain_delete(cSvc, cKey)
	defer C.free_result(&res)

	if res.err != nil {
		return fmt.Errorf("keychain delete %s: %s", key, C.GoString(res.err))
	}
	return nil
}
