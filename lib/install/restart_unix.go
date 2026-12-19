//go:build !windows

package install

import (
	"os"
	"syscall"
)

// RestartSelf replaces the current process image with the executable on disk.
// On Linux this lets an updated NPC binary take over its existing process
// (including PID 1 inside a Docker container) without an external supervisor.
func RestartSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append([]string{exe}, os.Args[1:]...)
	return syscall.Exec(exe, argv, os.Environ())
}
