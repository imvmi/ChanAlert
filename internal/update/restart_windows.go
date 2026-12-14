package update

import (
	"fmt"
	"os"
	"os/exec"
)

// Restart 在 Windows 上没有 exec：以相同参数启动新进程后退出当前进程，进程号会变。
// 调用前应先关闭监听端口和数据库；成功时不返回。
func Restart() error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("重启失败：%w", err)
	}
	os.Exit(0)
	return nil
}

// SamePID 报告 Restart 是否保留进程号。
const SamePID = false
