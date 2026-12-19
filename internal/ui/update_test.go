package ui

import (
	"testing"

	native "github.com/egoist/mygo/ui"
	"toolnest/internal/app"
)

func TestUpdateNoticeDefersWithoutRestartAndKeepsSettingsEntry(t *testing.T) {
	actions := fixture()
	actions.state.Update = app.Update{State: "ready", Current: "0.1.0", Available: "0.1.1", Notes: "# ToolNest 0.1.1\n- 更新操作更清楚。"}
	controller := New(actions)
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("查看更新"); err != nil {
		t.Fatal(err)
	}
	if controller.pageTitle() != "关于与更新" || tester.HasText("通用") || tester.HasText("查看更新") {
		t.Fatal("更新通知应打开独立页面，不再显示设置页签或重复提示")
	}
	if err := tester.Click("下次打开时更新"); err != nil {
		t.Fatal(err)
	}
	if actions.restarts != 0 || actions.state.Update.DismissedVersion != "ready:0.1.1" {
		t.Fatal("deferring restarted or failed to remember the notice")
	}
	tester = native.NewTester(New(actions).render, 1180, 780)
	if _, found := tester.AccessByRole(native.RoleButton, "查看更新"); found {
		t.Fatal("same ready notice returned after reopening the view")
	}
	controller = New(actions)
	controller.ShowUpdates()
	tester = native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("重启更新…"); err != nil {
		t.Fatal(err)
	}
	if actions.restarts != 0 {
		t.Fatal("opening confirmation restarted the application")
	}
	if err := tester.Click("重启更新"); err != nil {
		t.Fatal(err)
	}
	if actions.restarts != 1 {
		t.Fatal("explicit confirmation did not submit restart")
	}
}

func TestUnsavedSettingsBlockRestartAcrossPages(t *testing.T) {
	actions := fixture()
	actions.state.Update = app.Update{State: "ready", Available: "0.1.1"}
	controller := New(actions)
	controller.ShowSettings()
	tester := native.NewTester(controller.render, 620, 520)
	for _, label := range []string{"大", "关于与更新", "重启更新…"} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	confirm, ok := tester.AccessByRole(native.RoleButton, "重启更新")
	if !ok || !confirm.Disabled || !tester.HasText("还有未保存的设置") {
		t.Fatal("跨页草稿未保存时应说明原因并阻止重启")
	}
	if err := tester.Click("稍后更新"); err != nil || actions.restarts != 0 || controller.draft.TextSize != "comfortable" {
		t.Fatalf("暂不重启应保留字号修改：%v", err)
	}
}

func TestUpdateRetryRequiresExplicitConfirmation(t *testing.T) {
	actions := fixture()
	actions.state.Update = app.Update{State: "blocked", Available: "0.1.1", Error: "新版启动失败", ErrorCode: "blocked"}
	controller := New(actions)
	controller.ShowUpdates()
	actions.state.Settings.TextSize = "comfortable"
	tester := native.NewTester(controller.render, 620, 520)
	if _, found := tester.AccessByRole(native.RoleButton, "下载更新"); found {
		t.Fatal("ordinary download could bypass failed-version confirmation")
	}
	if err := tester.Click("重新尝试此版本…"); err != nil {
		t.Fatal(err)
	}
	if actions.updateRetries != 0 {
		t.Fatal("opening the retry dialog authorized the failed version")
	}
	if err := tester.Click("确认重新下载"); err != nil {
		t.Fatal(err)
	}
	if actions.updateRetries != 1 || actions.restarts != 0 {
		t.Fatal("retry did not download independently of restart")
	}
}

func TestWaitingExitHasAccessibleCancellation(t *testing.T) {
	actions := fixture()
	actions.state.PendingExit, actions.state.Busy = "restart", "恢复 PATH"
	tester := native.NewTester(New(actions).render, 620, 520)
	control, found := tester.AccessByRole(native.RoleButton, "取消等待")
	if !found || control.Disabled || control.Bounds.Y+control.Bounds.H > 520 {
		t.Fatal("pending restart cannot be cancelled at the minimum window size")
	}
	if err := tester.Click("取消等待"); err != nil {
		t.Fatal(err)
	}
	if actions.exitCancels != 1 || actions.restarts != 0 {
		t.Fatal("waiting cancellation triggered a restart")
	}
}

func TestUpdateActionsPrecedePreferencesAtMinimumSize(t *testing.T) {
	for _, scenario := range []struct{ state, action string }{
		{"unchecked", "检查更新"},
		{"available", "下载更新"},
		{"checking", "取消检查"},
		{"downloading", "取消下载"},
		{"verifying", "取消准备"},
		{"ready", "重启更新…"},
		{"blocked", "重新尝试此版本…"},
	} {
		actions := fixture()
		actions.state.Settings.TextSize = "comfortable"
		if scenario.state != "unchecked" {
			actions.state.Update = app.Update{State: scenario.state, Available: "0.2.0"}
		}
		controller := New(actions)
		controller.ShowUpdates()
		tester := native.NewTester(controller.render, 620, 520)
		button, ok := tester.AccessByRole(native.RoleButton, scenario.action)
		pref, found := tester.AccessByRole(native.RoleSwitch, "自动检查更新")
		b := button.Bounds
		if !ok || !found || button.Disabled || b.Y < toolbarRest+toolbarMargin || b.Y+b.H > min(pref.Bounds.Y, 520) || b.X+b.W > 620 {
			t.Fatalf("%s 应在首屏、自动检查之前：%+v，开关 %+v", scenario.action, b, pref.Bounds)
		}
		if scenario.state == "downloading" {
			bar, visible := tester.Find("更新下载进度")
			if !visible || bar.Y < b.Y+b.H || bar.Y+bar.H > pref.Bounds.Y {
				t.Fatalf("下载进度应紧跟操作：%+v", bar)
			}
		}
		if scenario.state == "checking" || scenario.state == "downloading" || scenario.state == "verifying" {
			if err := tester.Click(scenario.action); err != nil || actions.dlCancels != 1 {
				t.Fatalf("%s 未送达：%v", scenario.action, err)
			}
		}
	}
}

func TestUpdateRecheckKeepsPreparedVersionAndDisablesRestart(t *testing.T) {
	actions := fixture()
	actions.state.Update = app.Update{State: "ready", Available: "0.2.0", NetworkPhase: "checking"}
	controller := New(actions)
	controller.ShowUpdates()
	tester := native.NewTester(controller.render, 620, 520)
	restart, ok := tester.AccessByRole(native.RoleButton, "重启更新…")
	if !ok || !restart.Disabled || !tester.HasText("更新已就绪") || !tester.HasText("正在检查更新…") {
		t.Fatal("复查时应保留已就绪版本、显示检查进度并暂时禁止重启")
	}
	if err := tester.Click("取消检查"); err != nil || actions.dlCancels != 1 || actions.restarts != 0 {
		t.Fatalf("应仅取消检查：%v", err)
	}
}

func TestUpdateErrorsOfferRelevantRecovery(t *testing.T) {
	for _, scenario := range []struct {
		code  string
		proxy bool
	}{{"http-404", false}, {"http-503", false}, {"signature", false}, {"proxy", true}, {"network", true}} {
		actions := fixture()
		actions.state.Update = app.Update{State: "failed", Error: "更新失败", ErrorCode: scenario.code}
		controller := New(actions)
		controller.ShowUpdates()
		tester := native.NewTester(controller.render, 1180, 780)
		_, found := tester.AccessByRole(native.RoleButton, "修改公共代理")
		if found != scenario.proxy {
			t.Fatalf("wrong recovery action for %s", scenario.code)
		}
		if found {
			if err := tester.Click("修改公共代理"); err != nil {
				t.Fatal(err)
			}
			if controller.pageTitle() != "应用设置" || !tester.HasText("代理模式") {
				t.Fatal("更新失败后没有打开网络设置")
			}
		}
	}
}
