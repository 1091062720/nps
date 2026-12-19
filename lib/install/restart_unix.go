//go:build !windows

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// RestartSelf replaces the current process image with the executable on disk.
// On Linux this lets an updated NPC binary take over its existing process
// (including PID 1 inside a Docker container) without an external supervisor.
func RestartSelf() error {
	// Do not use os.Executable() here: after the running binary was renamed to
	// "<name>.old", /proc/self/exe still resolves to the old inode. argv[0] is
	// the path where the newly installed executable now lives.
	exe := os.Args[0]
	if !strings.ContainsRune(exe, os.PathSeparator) {
		if found, err := exec.LookPath(exe); err == nil {
			exe = found
		}
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	argv := append([]string{exe}, os.Args[1:]...)
	return syscall.Exec(exe, argv, os.Environ())
}
