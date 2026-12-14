//go:build !windows

package update

import (
	"fmt"
	"os"
	"syscall"
)

// Restart 用 exec 把当前进程替换成（已更新的）程序文件，参数和环境变量不变，进程号不变。
// 调用前应先关闭监听端口和数据库；成功时不返回。
func Restart() error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	if err := syscall.Exec(exe, os.Args, os.Environ()); err != nil {
		return fmt.Errorf("重启失败：%w", err)
	}
	return nil
}

// SamePID 报告 Restart 是否保留进程号。
const SamePID = true
