package main

import (
	"errors"
	"os"
	"testing"
)

func TestCredentialRejectsInvalidInput(t *testing.T) {
	for _, id := range []string{"", "folder/path", "user@example.com", "with spaces", "\x00"} {
		if _, err := getCredential(id); err == nil {
			t.Errorf("accepted invalid credential ID %q", id)
		}
	}
	if err := setCredential("credential-test", "\xff"); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestNativeCredentialRoundTrip(t *testing.T) {
	if os.Getenv("KRYOTERM_TEST_CREDENTIALS") != "1" {
		t.Skip("set KRYOTERM_TEST_CREDENTIALS=1 to test with a temporary synthetic keychain entry")
	}
	id := "test-" + NewRecordID()
	t.Cleanup(func() {
		if err := setCredential(id, ""); err != nil {
			t.Errorf("remove temporary credential: %v", err)
		}
	})
	if _, err := getCredential(id); !errors.Is(err, errCredentialNotFound) {
		t.Fatalf("read nonexistent credential: %v", err)
	}
	for _, fixture := range []string{"test-λ-🔐", "replacement with a newline\n"} {
		if err := setCredential(id, fixture); err != nil {
			t.Fatalf("save test credential: %v", err)
		}
		if actual, err := getCredential(id); err != nil || actual != fixture {
			t.Fatalf("test credential round trip failed: %v", err)
		}
	}
	if err := setCredential(id, ""); err != nil {
		t.Fatalf("delete test credential: %v", err)
	}
	if _, err := getCredential(id); !errors.Is(err, errCredentialNotFound) {
		t.Fatalf("read removed credential: %v", err)
	}
}

func TestCredentialMovesFromLegacyService(t *testing.T) {
	if os.Getenv("KRYOTERM_TEST_CREDENTIALS") != "1" {
		t.Skip("set KRYOTERM_TEST_CREDENTIALS=1 to test with a temporary synthetic keychain entry")
	}
	id := "test-" + NewRecordID()
	t.Cleanup(func() {
		writeNativeCredential(legacyCredentialService, id, "")
		if err := setCredential(id, ""); err != nil {
			t.Errorf("remove temporary credential: %v", err)
		}
	})
	if err := writeNativeCredential(legacyCredentialService, id, "legacy-secret"); err != nil {
		t.Fatalf("save legacy credential: %v", err)
	}
	if value, err := getCredential(id); err != nil || value != "legacy-secret" {
		t.Fatalf("read legacy credential: %q, %v", value, err)
	}
	if value, err := readNativeCredential(credentialService, id); err != nil || value != "legacy-secret" {
		t.Fatalf("credential not moved to the new service: %q, %v", value, err)
	}
	if _, err := readNativeCredential(legacyCredentialService, id); !errors.Is(err, errCredentialNotFound) {
		t.Fatalf("legacy credential not removed: %v", err)
	}
	// A legacy entry left beside a newer one must not return after a removal.
	if err := writeNativeCredential(legacyCredentialService, id, "stale"); err != nil {
		t.Fatalf("save stale legacy credential: %v", err)
	}
	if err := setCredential(id, ""); err != nil {
		t.Fatalf("remove credential: %v", err)
	}
	if _, err := getCredential(id); !errors.Is(err, errCredentialNotFound) {
		t.Fatalf("removed credential came back: %v", err)
	}
}
