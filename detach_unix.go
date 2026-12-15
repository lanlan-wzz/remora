//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func detach(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

const connectionRefused = syscall.ECONNREFUSED
