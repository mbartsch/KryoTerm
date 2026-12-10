package main

import (
	"strings"
	"testing"
)

// TestSessionOutputTrim checks that the output buffer keeps the newest
// output and its offset once it passes the limit.
func TestSessionOutputTrim(t *testing.T) {
	s := &session{}
	chunk := strings.Repeat("x", 4096)
	total := 0
	for total <= 3*outputLimit {
		s.Write([]byte(chunk))
		total += len(chunk)
	}
	s.Write([]byte("end"))
	total += 3
	if len(s.output) > 2*outputLimit || s.offset+int64(len(s.output)) != int64(total) || !strings.HasSuffix(string(s.output), "end") {
		t.Fatalf("len %d offset %d total %d", len(s.output), s.offset, total)
	}
}
