//go:build windows

package install

import "errors"

// RestartSelf is not supported by syscall.Exec on Windows. The replacement
// binary is already on disk; restarting the client service applies it.
func RestartSelf() error {
	return errors.New("Windows 客户端已安装更新，请重启客户端后生效")
}
