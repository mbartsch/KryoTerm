//go:build (!windows && !linux && !darwin) || (darwin && !cgo)

package main

import "fmt"

func readTermiusLocalKey() ([]byte, error) {
	return nil, fmt.Errorf("%w (macOS requires a build with cgo)", errTermiusKeyUnavailable)
}
