//go:build !windows
// +build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// newCommand：Unix 下交给 sh -c 执行菜单里的命令串。
// 与 Windows 不同，Go 在 Unix 上不拼命令行，参数是逐个传给 execve 的，
// 不存在引号被二次转义的问题。
func newCommand(cmdStr string) *exec.Cmd {
	return exec.Command("sh", "-c", cmdStr)
}

// setDetach：Unix 让子进程独立进程组。
// 用 |= 合并而不是整体替换 SysProcAttr，保持与 Windows 实现相同的写法。
func setDetach(c *exec.Cmd) {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.Setpgid = true
}

// waitStdinReadable：Unix（Linux/macOS）下用 poll 检查 stdin 是否有数据（不消费）
func waitStdinReadable(timeout time.Duration) bool {
	fd := int(os.Stdin.Fd())
	pfd := unix.PollFd{Fd: int32(fd), Events: unix.POLLIN}
	n, err := unix.Poll([]unix.PollFd{pfd}, int(timeout.Milliseconds()))
	return err == nil && n > 0
}

// decodeConsoleOutput：Unix 下子进程输出就是当前 locale 的编码（通常已是 UTF-8），无需转换。
// 之所以仍然保留这个函数而不是在调用处判断平台，是为了让 exec.go 的调用逻辑保持单一形态。
func decodeConsoleOutput(b []byte) string {
	return string(b)
}
