//go:build unix

package main

import (
	"os"
	"os/exec"
)

func moveNew(src, dst string) error { return os.Link(src, dst) }
func prepare(cmd *exec.Cmd)         {}
