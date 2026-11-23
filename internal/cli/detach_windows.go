package cli

import (
	"os/exec"
	"syscall"
)

// startDetached lanza un proceso que sobrevive a la CLI, sin ventana.
func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
		HideWindow:    true,
	}
	return cmd.Start()
}
