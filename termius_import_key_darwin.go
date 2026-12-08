//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>

static OSStatus termius_read_key(UInt32 *size, void **secret) {
    SecKeychainRef keychain = NULL;
    OSStatus status = SecKeychainCopyDomainDefault(kSecPreferencesDomainUser, &keychain);
    if (status != errSecSuccess) {
        return status;
    }
    status = SecKeychainFindGenericPassword(keychain, 7, "Termius", 8, "localKey", size, secret, NULL);
    CFRelease(keychain);
    return status;
}
*/
import "C"

import (
	"slices"
	"unsafe"
)

func readTermiusLocalKey() ([]byte, error) {
	var size C.UInt32
	var secret unsafe.Pointer
	if status := C.termius_read_key(&size, &secret); status != C.errSecSuccess || secret == nil {
		return nil, errTermiusKeyUnavailable
	}
	defer C.SecKeychainItemFreeContent(nil, secret)
	if size == 0 || size > 1024 {
		return nil, errTermiusKeyUnavailable
	}
	raw := unsafe.Slice((*byte)(secret), int(size))
	defer clear(raw)
	return slices.Clone(raw), nil
}
