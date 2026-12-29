package toolnest

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/windows"

	"toolnest/internal/platform/lifecycle"
)

// 真正启动同一测试程序的无窗口子进程，确认权限和账户，不打开用户界面。
func TestStandardProcess(t *testing.T) {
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
	child, err := startStandard([]string{"-test.run=^TestStandardProcess$"})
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
