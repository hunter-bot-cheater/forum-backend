//go:build !unix

package resource

import "os/exec"

// setProcessGroup 在非 Unix 系统上是空实现。
//
// 转换只在 Linux 服务器上启用（config 里配了 soffice 才会走到），
// 本机开发时这段代码根本不会执行，保留它是为了让包能在这两种平台上都编译。
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup 退化成只结束主进程。
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
