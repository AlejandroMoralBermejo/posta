//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// startDetached lanza un proceso que sobrevive a la CLI.
func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
