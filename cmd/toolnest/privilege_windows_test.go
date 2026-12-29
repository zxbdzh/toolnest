package toolnest

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"toolnest/internal/platform/lifecycle"
)

// 服务会话和普通桌面都要验证真实受限令牌，不能只靠重启标记判断降权成功。
func TestStandardToken(t *testing.T) {
	limited, err := standardToken()
	if err != nil {
		t.Fatal(err)
	}
	defer limited.Close()
	parent, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	child, err := limited.GetTokenUser()
	if err != nil || !parent.User.Sid.Equals(child.User.Sid) || limited.IsElevated() {
		t.Fatal("restricted token must keep the account without elevation", err)
	}
	groups, err := limited.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups.AllGroups() {
		if group.Sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) && group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 {
			t.Fatal("administrator group still grants access")
		}
	}
}

// 真正启动同一测试程序的无窗口子进程，确认权限和账户，不打开用户界面。
func TestStandardProcess(t *testing.T) {
	// 会话 0 是 Windows 服务隔离区，不是用户登录桌面。禁止在其中启动桌面程序。
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		t.Fatal(err)
	}
	if session == 0 {
		t.Skip("session 0 has no interactive user desktop; token checks run in TestStandardToken")
	}
	if want := os.Getenv("TOOLNEST_TEST_STANDARD_SID"); want != "" {
		account, err := lifecycle.CurrentAccount()
		if err != nil || account.SID != want || lifecycle.RequireUnelevated() != nil {
			t.Fatal("child identity or rights changed")
		}
		return
	}
	account, err := lifecycle.CurrentAccount()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLNEST_TEST_STANDARD_SID", account.SID)
	// 高权限测试宿主的默认桌面可能不允许普通进程初始化。给本次测试单独创建
	// 仅当前账户可访问的非输入桌面，绝不修改登录桌面的权限或切换桌面。
	user32 := windows.NewLazySystemDLL("user32.dll")
	name := fmt.Sprintf("ToolNest.Standard.%d", os.Getpid())
	security, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + account.SID + ")S:(ML;;NW;;;ME)")
	if err != nil {
		t.Fatal(err)
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: security}
	desktopName, _ := windows.UTF16PtrFromString(name)
	desktop, _, callErr := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(desktopName)), 0, 0, 0, 0xC7, uintptr(unsafe.Pointer(&sa)))
	runtime.KeepAlive(security)
	if desktop == 0 {
		t.Fatal("create test desktop", callErr)
	}
	defer user32.NewProc("CloseDesktop").Call(desktop)
	target, _ := windows.UTF16PtrFromString("WinSta0\\" + name)
	child, err := startStandard([]string{"-test.run=^TestStandardProcess$"}, target)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if state, err := windows.WaitForSingleObject(child, 15000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatal(state, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(child, &code); err != nil || code != 0 {
		t.Fatal("child", code, err)
	}
}

func TestElevatedDoubleClick(t *testing.T) {
	for _, flags := range []options{{}, {autostart: true}} {
		args := []string{"--toolnest-standard-restart"}
		if flags.autostart {
			args = append(args, lifecycle.AutostartArgument)
		}
		child, err := parseOptions(args, os.Stderr)
		if err != nil || !child.standardRestart || child.autostart != flags.autostart {
			t.Fatal("restart arguments", err)
		}
		calls := 0
		handedOff, err := startupPrivilege(flags, lifecycle.ErrElevated, func() error { calls++; return nil })
		if err != nil || !handedOff || calls != 1 {
			t.Fatalf("double click rejected instead of restarting once without admin rights: %v (attempts=%d)", err, calls)
		}
	}
}

func TestPrivilegeGuardBoundaries(t *testing.T) {
	unexpected := func() error { t.Fatal("unexpected restart"); return nil }
	for _, flags := range []options{{standardRestart: true}, {diagnostics: true}, {helperFile: "request"}, {confirmToken: "confirmation"}, {testRoot: "test"}} {
		if done, err := startupPrivilege(flags, lifecycle.ErrElevated, unexpected); done || err == nil {
			t.Fatal("unsafe mode entered UI")
		}
	}
	for _, guard := range []error{nil, errors.New("query failed")} {
		if done, err := startupPrivilege(options{}, guard, unexpected); done || err != guard {
			t.Fatal("unexpected startup decision")
		}
	}
	failure := errors.New("unable to lower privileges")
	if done, err := startupPrivilege(options{}, lifecycle.ErrElevated, func() error { return failure }); done || !errors.Is(err, failure) {
		t.Fatal("restart failed open")
	}
}
