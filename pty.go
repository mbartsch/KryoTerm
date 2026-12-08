package main

import (
	"context"
	"errors"
	"io"
	"os"
)

var errPTYUnavailable = errors.New("pseudoterminal support is unavailable")

const (
	defaultPTYRows = 24
	defaultPTYCols = 80
)

func openPTY(ctx context.Context, program string, args []string, output io.Writer) (io.WriteCloser, func() error, error) {
	dir, _ := os.UserHomeDir()
	env := append(os.Environ(), "TERM=xterm-256color")
	return openPTYWithEnv(ctx, program, args, env, dir, output)
}
