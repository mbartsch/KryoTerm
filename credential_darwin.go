//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static OSStatus kryoterm_read(const char *service, const char *account, UInt32 *size, void **secret) {
    SecKeychainRef keychain = NULL;
    OSStatus status = SecKeychainCopyDomainDefault(kSecPreferencesDomainUser, &keychain);
    if (status != errSecSuccess) {
        return status;
    }
    status = SecKeychainFindGenericPassword(keychain, strlen(service), service, strlen(account), account, size, secret, NULL);
    CFRelease(keychain);
    return status;
}

static OSStatus kryoterm_write(const char *service, const char *account, UInt32 size, const void *secret) {
    SecKeychainRef keychain = NULL;
    SecKeychainItemRef item = NULL;
    OSStatus status = SecKeychainCopyDomainDefault(kSecPreferencesDomainUser, &keychain);
    if (status != errSecSuccess) {
        return status;
    }
    status = SecKeychainFindGenericPassword(keychain, strlen(service), service, strlen(account), account, NULL, NULL, &item);
    if (status == errSecItemNotFound && size > 0) {
        status = SecKeychainAddGenericPassword(keychain, strlen(service), service, strlen(account), account, size, secret, NULL);
    } else if (status == errSecSuccess) {
        if (size == 0) {
            status = SecKeychainItemDelete(item);
        } else {
            status = SecKeychainItemModifyAttributesAndData(item, NULL, size, secret);
        }
        CFRelease(item);
    }
    CFRelease(keychain);
    return status;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
	"unsafe"
)

func readNativeCredential(service, id string) (string, error) {
	serviceName := C.CString(service)
	defer C.free(unsafe.Pointer(serviceName))
	account := C.CString(id)
	defer C.free(unsafe.Pointer(account))
	var size C.UInt32
	var secret unsafe.Pointer
	switch status := C.kryoterm_read(serviceName, account, &size, &secret); status {
	case C.errSecItemNotFound:
		return "", errCredentialNotFound
	case C.errSecSuccess:
		if secret == nil {
			return "", nil
		}
		defer C.SecKeychainItemFreeContent(nil, secret)
		raw := unsafe.Slice((*byte)(secret), int(size))
		defer clear(raw)
		if !utf8.Valid(raw) {
			return "", errors.New("macOS Keychain credential contains invalid UTF-8")
		}
		return string(raw), nil
	default:
		return "", fmt.Errorf("read macOS Keychain credential (status %d)", status)
	}
}

func writeNativeCredential(service, id, value string) error {
	if uint64(len(value)) > math.MaxUint32 {
		return errors.New("credential is too long for macOS Keychain")
	}
	serviceName := C.CString(service)
	defer C.free(unsafe.Pointer(serviceName))
	account := C.CString(id)
	defer C.free(unsafe.Pointer(account))
	raw := []byte(value)
	defer clear(raw)
	status := C.kryoterm_write(serviceName, account, C.UInt32(len(raw)), unsafe.Pointer(unsafe.SliceData(raw)))
	if status == C.errSecSuccess || (value == "" && status == C.errSecItemNotFound) {
		return nil
	}
	return fmt.Errorf("write macOS Keychain credential (status %d)", status)
}
