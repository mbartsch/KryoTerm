package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAskpassFromGUIExecutable checks that the executable built for the GUI
// subsystem, as released, still answers OpenSSH's askpass prompts on its
// redirected standard output.
func TestAskpassFromGUIExecutable(t *testing.T) {
	if os.Getenv("KYROTERM_TEST_CREDENTIALS") != "1" {
		t.Skip("set KYROTERM_TEST_CREDENTIALS=1 to test with a temporary synthetic keychain entry")
	}
	exe := filepath.Join(t.TempDir(), "kyroterm-askpass.exe")
	build := exec.Command("go", "build", "-ldflags=-H=windowsgui", "-o", exe, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	id := "test-" + NewRecordID()
	if err := setCredential(id, "s3cret"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setCredential(id, "") })
	cmd := exec.Command(exe, "user@example.test's password:")
	cmd.Env = append(os.Environ(), "KYROTERM_ASKPASS_HOST="+id, "KYROTERM_ASKPASS_DESTINATION=user@example.test")
	output, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(output)) != "s3cret" {
		t.Fatalf("askpass answered %q, %v", output, err)
	}
	cmd = exec.Command(exe, "other@example.test's password:")
	cmd.Env = append(os.Environ(), "KYROTERM_ASKPASS_HOST="+id, "KYROTERM_ASKPASS_DESTINATION=user@example.test")
	if output, err := cmd.Output(); err == nil || len(output) != 0 {
		t.Fatalf("askpass answered another user's prompt: %q, %v", output, err)
	}
}
