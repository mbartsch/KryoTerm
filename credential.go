package main

import (
	"errors"
	"fmt"
	"log"
	"unicode/utf8"
)

// Credentials saved before the app was renamed to KryoTerm use the old service
// name. getCredential moves each one to the new name the first time it reads it.
const (
	credentialService       = "kryoterm"
	legacyCredentialService = "termdeck"
)

var errCredentialNotFound = errors.New("saved credential not found")

func validCredentialID(id string) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	for _, character := range id {
		if !(character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' || character == '_' || character == '-' || character == '.') {
			return false
		}
	}
	return true
}

func getCredential(id string) (string, error) {
	if !validCredentialID(id) {
		return "", errors.New("invalid credential ID")
	}
	value, err := readNativeCredential(credentialService, id)
	if !errors.Is(err, errCredentialNotFound) {
		return value, err
	}
	return moveLegacyCredential(id)
}

func moveLegacyCredential(id string) (string, error) {
	value, err := readNativeCredential(legacyCredentialService, id)
	if errors.Is(err, errCredentialNotFound) {
		// Another process, such as an askpass helper, may have just moved it.
		return readNativeCredential(credentialService, id)
	}
	if err != nil || value == "" {
		return value, err
	}
	// A save or removal elsewhere may have happened since the first read.
	if current, err := readNativeCredential(credentialService, id); !errors.Is(err, errCredentialNotFound) {
		return current, err
	}
	if err := writeNativeCredential(credentialService, id, value); err != nil {
		return "", fmt.Errorf("move saved credential to KryoTerm: %w", err)
	}
	// The new entry now shadows the old one, and setCredential clears it later.
	if err := writeNativeCredential(legacyCredentialService, id, ""); err != nil {
		log.Printf("remove credential %s under the old name: %v", id, err)
	}
	return value, nil
}

// An empty value removes the credential. Nothing is written to app data.
func setCredential(id, value string) error {
	if !validCredentialID(id) {
		return errors.New("invalid credential ID")
	}
	if !utf8.ValidString(value) {
		return errors.New("credential must be valid UTF-8")
	}
	if err := writeNativeCredential(credentialService, id, value); err != nil {
		return err
	}
	// The old entry is superseded. After a removal it must go too, or it would
	// come back. After a save the new entry shadows it, so failure only logs.
	if err := writeNativeCredential(legacyCredentialService, id, ""); err != nil {
		if value == "" {
			return fmt.Errorf("remove saved credential under the old name: %w", err)
		}
		log.Printf("remove credential %s under the old name: %v", id, err)
	}
	return nil
}
