//go:build unix

package resource

import (
	"os/exec"
	"syscall"
)

// setProcessGroup 让 soffice 独占一个进程组。
//
// soffice 是个外壳脚本，真正的 soffice.bin 是它的子进程；只杀父进程会留下
// 一个继续吃几百 MB 的孤儿，所以超时必须整组杀。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup 杀掉整个进程组。
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
