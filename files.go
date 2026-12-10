package main

import (
	"io"
)

type sftpWire struct {
	io.Reader
	io.Writer
}
