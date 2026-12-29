package toolnest

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"toolnest/internal/platform/lifecycle"
)

// 只从本进程去掉管理权限，不依赖 Explorer 是否已提权，也不切换账户或更改 UAC。
func standardToken() (windows.Token, error) {
	var source windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &source); err != nil {
		return 0, err
	}
	defer source.Close()
	admin, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return 0, err
	}
	medium, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return 0, err
	}
	// 禁用管理员组和额外特权，使用 Windows 的普通用户过滤规则。
	const disableMaxPrivilege, luaToken = 0x1, 0x4
	deny := windows.SIDAndAttributes{Sid: admin}
	var limited windows.Token
	create := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	ok, _, err := create.Call(uintptr(source), disableMaxPrivilege|luaToken, 1, uintptr(unsafe.Pointer(&deny)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&limited)))
	if ok == 0 {
		return 0, fmt.Errorf("限制权限: %w", err)
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(limited, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		limited.Close()
		return 0, fmt.Errorf("设置普通完整性级别: %w", err)
	}
	if err := lifecycle.CheckStandardToken(limited); err != nil {
		limited.Close()
		return 0, err
	}
	return limited, nil
}

func restartStandard(flags options) error {
	args := []string{"--toolnest-standard-restart"}
	if flags.autostart {
		args = append(args, lifecycle.AutostartArgument)
	}
	args = append(args, flags.runtimeArguments()...)
	child, err := startStandard(args, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(child)
	// CreateProcessAsUser 返回成功时 DLL 可能尚未装载，不能把立即崩溃当成启动成功。
	if state, err := windows.WaitForSingleObject(child, 750); err != nil {
		return err
	} else if state == windows.WAIT_OBJECT_0 {
		var code uint32
		if err := windows.GetExitCodeProcess(child, &code); err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("普通进程初始化失败 (0x%08X)", code)
		}
	}
	return nil
}

// 固定启动自身，不经过 shell、不继承管理员句柄；子进程仍走权限和单实例检查。
func startStandard(args []string, desktop *uint16) (windows.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	app, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return 0, err
	}
	token, err := standardToken()
	if err != nil {
		return 0, err
	}
	defer token.Close()
	var info windows.ProcessInformation
	var startup windows.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Desktop = desktop
	if err := windows.CreateProcessAsUser(token, app, line, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &startup, &info); err != nil {
		return 0, fmt.Errorf("启动普通进程: %w", err)
	}
	windows.CloseHandle(info.Thread)
	return info.Process, nil
}
