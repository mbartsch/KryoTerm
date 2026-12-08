package main

import "testing"

func TestDetachedCopyDoesNotDetachAgain(t *testing.T) {
	t.Setenv(detachedEnv, "1")
	if detach(nil) {
		t.Fatal("the detached copy started another")
	}
}
