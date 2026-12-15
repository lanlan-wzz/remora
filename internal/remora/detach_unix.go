//go:build !windows

package remora

import (
	"os/exec"
	"syscall"
)

func detach(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

const connectionRefused = syscall.ECONNREFUSED
