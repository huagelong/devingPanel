package desktop

import (
	"context"
	"os/exec"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

func configureBackgroundCommand(command *exec.Cmd) {
	// 图形程序执行外部命令时不分配控制台。
	const createNoWindow = 0x08000000
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

func buildShell(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	configureBackgroundCommand(cmd)
	// cmd /s 去掉最外层引号。保留命令内的引号和 && 等批处理语法。
	cmd.SysProcAttr.CmdLine = `cmd.exe /d /s /c "` + command + `"`
	return cmd
}

var procMultiByteToWideChar = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

func decodeBuildOutput(data []byte) []byte {
	if len(data) == 0 || utf8.Valid(data) {
		return data
	}
	const cpOEMCP = 1
	n, _, _ := procMultiByteToWideChar.Call(cpOEMCP, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, 0)
	if n == 0 {
		return data
	}
	buf := make([]uint16, n)
	written, _, _ := procMultiByteToWideChar.Call(cpOEMCP, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&buf[0])), n)
	if written == 0 {
		return data
	}
	return []byte(string(utf16.Decode(buf[:written])))
}
