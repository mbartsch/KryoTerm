package main

import "testing"

func TestKeepNonWebLink(t *testing.T) {
	for link, kept := range map[string]bool{
		"https://example.com/a?b=c":            false,
		"http://localhost:8080":                false,
		"HTTPS://Example.com":                  false,
		"file:///C:/Windows/System32/calc.exe": true,
		"ms-settings:privacy":                  true,
		"javascript:alert(1)":                  true,
		"ssh://box.test":                       true,
		"https:no-host":                        true,
		"./README.md":                          true,
		"/etc/passwd":                          true,
	} {
		if got := keepNonWebLink(link); got != kept {
			t.Errorf("keepNonWebLink(%q) = %v, want %v", link, got, kept)
		}
	}
}
