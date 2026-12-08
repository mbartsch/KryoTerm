//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

type unixPTY struct {
	master *os.File
	cancel context.CancelFunc
}

func (pty *unixPTY) Write(data []byte) (int, error) {
	return pty.master.Write(data)
}

func (pty *unixPTY) Close() error {
	pty.cancel()
	return nil
}

func (pty *unixPTY) Resize(rows, cols uint16) error {
	if rows == 0 || cols == 0 {
		return fmt.Errorf("terminal size must be positive")
	}
	size := [4]uint16{rows, cols, 0, 0}
	return ptyIoctl(pty.master, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
}

func openPTYWithEnv(ctx context.Context, program string, args, env []string, dir string, output io.Writer) (io.WriteCloser, func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, errPTYUnavailable
	}
	if err != nil {
		return nil, nil, err
	}
	slavePath, err := ptySlavePath(master)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	slave, err := os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	defer slave.Close()

	ctx, cancel := context.WithCancel(ctx)
	pty := &unixPTY{master: master, cancel: cancel}
	if err := pty.Resize(defaultPTYRows, defaultPTYCols); err != nil {
		cancel()
		_ = master.Close()
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		cancel()
		_ = master.Close()
		return nil, nil, err
	}

	stop := context.AfterFunc(ctx, func() { _ = master.Close() })
	waited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		// A background process may still hold the slave after the shell exits.
		// Give pending output time to drain without keeping the tab open indefinitely.
		if err := master.SetReadDeadline(time.Now().Add(400 * time.Millisecond)); err != nil {
			_ = master.Close()
		}
		waited <- err
	}()
	done := make(chan error, 1)
	go func() {
		defer cancel()
		defer stop()
		defer master.Close()
		_, readErr := io.Copy(output, master)
		if readErr != nil && !errors.Is(readErr, syscall.EIO) &&
			!errors.Is(readErr, os.ErrDeadlineExceeded) && !errors.Is(readErr, os.ErrClosed) {
			done <- readErr
			return
		}
		processErr := <-waited
		if ctx.Err() != nil {
			processErr = nil
		}
		done <- processErr
	}()
	return pty, func() error { return <-done }, nil
}

func ptyIoctl(file *os.File, operation uintptr, argument unsafe.Pointer) error {
	raw, err := file.SyscallConn()
	if err != nil {
		return err
	}
	var result syscall.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, result = syscall.Syscall(syscall.SYS_IOCTL, fd, operation, uintptr(argument))
	}); err != nil {
		return err
	}
	if result != 0 {
		return result
	}
	return nil
}
