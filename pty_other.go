//go:build !windows && !linux && !darwin

package main

import (
	"context"
	"io"
)

func openPTYWithEnv(context.Context, string, []string, []string, string, io.Writer) (io.WriteCloser, func() error, error) {
	return nil, nil, errPTYUnavailable
}
