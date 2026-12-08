//go:build !windows && !darwin && (!linux || (!386 && !amd64 && !arm && !arm64 && !loong64 && !riscv64))

package main

import (
	"fmt"
	"io"
	"runtime"
)

func openSerialPort(serialConfig) (io.ReadWriteCloser, error) {
	return nil, fmt.Errorf("serial sessions are unavailable on %s/%s", runtime.GOOS, runtime.GOARCH)
}

func serialDevices() []string {
	return []string{}
}
