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

func TestDesktopShowsLiveStatusAndReasonOnNarrowScreen(t *testing.T) {
	actions := fixture()
	actions.state.Settings.TextSize = "comfortable"
	actions.state.Settings.DesktopSwitch = true
	controller := New(actions)
	controller.page = "desktop"
	tester := native.NewTesterWith(controller.render, 620, 520, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: true}})
	if !tester.HasText("状态") || !tester.HasText("循环不可用") || !tester.HasText("首尾时会停住") {
		t.Fatal("循环不可用时应说明当前仍能切换到相邻桌面")
	}
	actions.state.DesktopSwitchError = "无法启动桌面切换，请关闭其他鼠标工具后再试。"
	tester.Frame()
	if !tester.HasText("启动失败") || !tester.HasText(actions.state.DesktopSwitchError) || tester.HasText("循环不可用") {
		t.Fatal("启动失败应优先显示原因")
	}
	actions.state.DesktopSwitchError, actions.state.DesktopSwitchLoop = "", true
	tester.Frame()
	if !tester.HasText("运行中") || tester.HasText("启动失败") || !tester.HasText("顶部 8 像素") {
		t.Fatal("恢复运行后应清除故障提示并保留使用说明")
	}
	last, ok := tester.Find("关闭其他鼠标工具的同类规则，避免重复切换。")
	if !ok || last.Y+last.H > 520 || len(savedSettings(actions)) > 0 {
		t.Fatal("大字号下应能读到最后一条说明，状态更新不能触发保存")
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
