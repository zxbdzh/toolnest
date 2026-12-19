package ui

import (
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

func savedSettings(actions *testActions) []app.Settings {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	return append([]app.Settings(nil), actions.saved...)
}

func waitForSaved(t *testing.T, actions *testActions, count int) []app.Settings {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if saved := savedSettings(actions); len(saved) >= count {
			return saved
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("保存设置提交不足 %d 次", count)
	return nil
}
func TestDesktopHintSavesImmediately(t *testing.T) {
	actions := fixture()
	actions.state.Settings.DesktopSwitch = true

	actions.state.Settings.DesktopSwitchHint = true
	controller := New(actions)
	tester := native.NewTester(controller.render, 1180, 780)
	controller.page = "desktop"
	tester.SetSize(1180, 780)
	if err := tester.Click("显示顶部提示"); err != nil {
		t.Fatal(err)
	}
	saved := waitForSaved(t, actions, 1)
	if saved[0].DesktopSwitchHint || !saved[0].DesktopSwitch {
		t.Fatalf("关闭提示应只改提示，工具保持开启：%+v", saved[0])
	}
}

func TestDesktopSwitchAsksAboutStartupBeforeSaving(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("桌面切换"); err != nil {
		t.Fatal(err)
	}
	if controller.page != "desktop" || !tester.HasText("未启用") {
		t.Fatal("侧栏入口没有打开桌面切换页，或页面没有显示未启用状态")
	}
	if err := tester.Click("启用桌面切换"); err != nil {
		t.Fatal(err)
	}
	if controller.modal != "desktop-startup" || len(savedSettings(actions)) != 0 {
		t.Fatal("未开自启时开启工具应先询问，且在选择前不保存")
	}
	if err := tester.Click("暂不"); err != nil {
		t.Fatal(err)
	}
	saved := waitForSaved(t, actions, 1)
	if !saved[0].DesktopSwitch || saved[0].LaunchAtLogin {
		t.Fatalf("暂不后应只开启工具：%+v", saved[0])
	}
}

func TestDesktopSwitchSavesImmediatelyAndCanEnableStartup(t *testing.T) {
	withStartup := fixture()
	withStartup.state.Settings.LaunchAtLogin = true
	controller := New(withStartup)
	tester := native.NewTester(controller.render, 1180, 780)
	controller.page = "desktop"
	tester.SetSize(1180, 780)
	if err := tester.Click("启用桌面切换"); err != nil {
		t.Fatal(err)
	}
	saved := waitForSaved(t, withStartup, 1)
	if controller.modal != "" || !saved[0].DesktopSwitch {
		t.Fatal("已开自启时不应再询问，应直接保存工具开关")
	}

	withoutStartup := fixture()
	controller = New(withoutStartup)
	tester = native.NewTester(controller.render, 1180, 780)
	controller.page = "desktop"
	tester.SetSize(1180, 780)
	if err := tester.Click("启用桌面切换"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("同时开启自启"); err != nil {
		t.Fatal(err)
	}
	saved = waitForSaved(t, withoutStartup, 1)
	if !saved[0].DesktopSwitch || !saved[0].LaunchAtLogin || !saved[0].StartInTray {
		t.Fatalf("确认后应同时开启工具、开机自启并隐藏到托盘：%+v", saved[0])
	}
}
