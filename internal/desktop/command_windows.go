package desktop

import (
	"os/exec"
	"syscall"
)

func configureBackgroundCommand(command *exec.Cmd) {
	// 图形程序执行 Docker CLI 时不分配控制台。
	const createNoWindow = 0x08000000
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}
