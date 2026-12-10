//go:build linux || darwin

package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Output that keeps coming after the shell exits, with short pauses, is all
// read: the 400 ms wait counts from the last output, not from the exit.
func TestPTYDrainsOutputAfterExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	capture := &ptyCapture{}
	script := `(trap '' HUP; for i in 1 2 3 4 5 6 7 8 9 10; do echo line$i; sleep 0.1; done; echo done-draining) & sleep 0.05; exit 0`
	_, wait, err := openPTY(ctx, "/bin/sh", []string{"-c", script}, capture)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capture.String(), "done-draining") {
		t.Fatalf("output was cut off: %q", capture.String())
	}
}
