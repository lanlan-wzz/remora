package remora

import (
	"os/exec"
	"syscall"
)

func detach(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x00000008} // DETACHED_PROCESS
}

// connectex returns the Winsock error WSAECONNREFUSED.
const connectionRefused = syscall.Errno(10061)
