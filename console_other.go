//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func attachParentConsole() {}

// hideConsoleWindow is needed only on Windows.
func hideConsoleWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }

// showFatalError leaves the message to the log on systems where a GUI
// executable keeps its terminal output.
func showFatalError(title, message string) {}

// startDetached starts cmd in a session of its own, so that closing the
// terminal sends it no hangup.
func startDetached(command func() *exec.Cmd) (*os.Process, error) {
	cmd := command()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err := cmd.Start()
	return cmd.Process, err
}
