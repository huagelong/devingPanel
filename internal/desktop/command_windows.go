package desktop

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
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

var (
	kernel32DLL             = syscall.NewLazyDLL("kernel32.dll")
	procMultiByteToWideChar = kernel32DLL.NewProc("MultiByteToWideChar")
	procGetOEMCP            = kernel32DLL.NewProc("GetOEMCP")
	oemCodePageOnce         sync.Once
	cachedOEMCodePage       uint32
)

func readRegistryCodePage(name string) uint32 {
	keyPath, err := syscall.UTF16PtrFromString(`SYSTEM\CurrentControlSet\Control\Nls\CodePage`)
	if err != nil {
		return 0
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, keyPath, 0, syscall.KEY_READ, &key); err != nil {
		return 0
	}
	defer syscall.RegCloseKey(key)

	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	var typ, size uint32
	if err := syscall.RegQueryValueEx(key, valueName, nil, &typ, nil, &size); err != nil || size < 2 {
		return 0
	}
	buf := make([]uint16, (size+1)/2)
	if err := syscall.RegQueryValueEx(key, valueName, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return 0
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return 0
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(syscall.UTF16ToString(buf)), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(parsed)
}

func windowsOEMCodePage() uint32 {
	oemCodePageOnce.Do(func() {
		const (
			cpOEMCP = 1
			cpUTF8  = 65001
		)
		if cp, _, _ := procGetOEMCP.Call(); cp != 0 && cp != cpUTF8 {
			cachedOEMCodePage = uint32(cp)
			return
		}
		for _, name := range []string{"OEMCP", "ACP"} {
			if cp := readRegistryCodePage(name); cp != 0 && cp != cpUTF8 {
				cachedOEMCodePage = cp
				return
			}
		}
		cachedOEMCodePage = cpOEMCP
	})
	return cachedOEMCodePage
}

func decodeCodePage(cp uint32, data []byte) []byte {
	if len(data) == 0 || utf8.Valid(data) {
		return data
	}
	n, _, _ := procMultiByteToWideChar.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, 0)
	if n == 0 {
		return data
	}
	buf := make([]uint16, n)
	written, _, _ := procMultiByteToWideChar.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&buf[0])), n)
	if written == 0 {
		return data
	}
	return []byte(string(utf16.Decode(buf[:written])))
}

func decodeBuildOutput(data []byte) []byte {
	return decodeCodePage(windowsOEMCodePage(), data)
}
