package ui

import (
	"strings"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

func TestKeyboardNavigationKeepsDraftAndRespectsModal(t *testing.T) {
	controller := New(fixture())
	tester := native.NewTester(controller.render, 1180, 780)
	controller.draft.ProxyURL = "http://127.0.0.1:7890"
	for index := range 6 {
		tester.Key(native.Cmd, native.Key1+native.Key(index))
		if index == 0 && controller.page != "home" || index > 0 && index < 5 && (controller.page != "path" || controller.tab != index-1) || index == 5 && controller.page != "desktop" {
			t.Fatalf("shortcut %d did not navigate", index+1)
		}
	}
	tester.Key(native.Cmd, native.KeyComma)
	if controller.page != "settings" || controller.draft.ProxyURL == "" {
		t.Fatal("settings shortcut discarded the draft")
	}
	controller.openModal("close")
	tester.SetSize(1180, 780)
	tester.Key(native.Cmd, native.Key2)
	if controller.page != "settings" || controller.modal != "close" {
		t.Fatal("navigation bypassed a modal confirmation")
	}
}

func TestSettingsUseProgressiveDisclosure(t *testing.T) {
	controller := New(fixture())
	controller.ShowSettings()
	tester := native.NewTester(controller.render, 620, 520)
	for _, advanced := range []string{"代理模式", "快照目录", "导入旧版快照…"} {
		if tester.HasText(advanced) {
			t.Fatalf("advanced setting %q leaked into general settings", advanced)
		}
	}
	if _, exists := tester.AccessByRole(native.RoleRadio, "更新"); exists {
		t.Fatal("更新已有独立入口，不能再出现在设置分类里")
	}
	if _, found := tester.Find("保存设置"); found {
		t.Fatal("unchanged settings should not ask to save")
	}
	if err := tester.Click("高级"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("管理存储"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("快照目录") || tester.HasText("导入旧版快照…") {
		t.Fatal("storage must show the directory and omit inapplicable legacy controls")
	}
}

func TestStorageUsesCurrentDirectoryAndConfirmsImport(t *testing.T) {
	actions := fixture()
	actions.state.Settings.TextSize = "comfortable"
	actions.state.Settings.SnapshotDir = `D:\Backups\ToolNest\PATH\snapshots`
	actions.state.LegacyCount = 3
	controller := New(actions)
	controller.ShowSettings()
	tester := native.NewTester(controller.render, 620, 520)
	for _, label := range []string{"高级", "管理存储", "复制快照目录", "导入旧版快照…"} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	if len(actions.copied) != 1 || actions.copied[0] != actions.state.Settings.SnapshotDir {
		t.Fatal("复制的不是当前快照目录")
	}
	if !tester.HasText("导入旧版快照？") || !controller.modalOpen || len(savedSettings(actions)) != 0 {
		t.Fatal("导入旧快照应先确认，不提交设置")
	}
}

func TestStartupOptionsShareTheSettingsDraft(t *testing.T) {
	actions := fixture()
	actions.state.Settings.TextSize = "comfortable"
	controller := New(actions)
	controller.ShowSettings()
	tester := native.NewTester(controller.render, 620, 520)
	const hidden = "自启直接进入托盘"
	if toggle, ok := tester.AccessByRole(native.RoleSwitch, hidden); !ok || !toggle.Disabled {
		t.Fatal("未开启自启时，通用页应显示但禁用自启隐藏开关")
	}
	// 行标题与开关同名，按角色点开关本身。
	startup, ok := tester.AccessByRole(native.RoleSwitch, "开机自启")
	if !ok || startup.Disabled {
		t.Fatal("开机自启开关不可用")
	}
	tester.ClickAt(startup.Bounds.X+startup.Bounds.W/2, startup.Bounds.Y+startup.Bounds.H/2)
	if toggle, ok := tester.AccessByRole(native.RoleSwitch, hidden); !ok || toggle.Disabled || !toggle.Checked {
		t.Fatalf("开启自启时应默认隐藏到托盘，并允许单独修改：自启=%v 隐藏=%v 禁用=%v 选中=%v", controller.draft.LaunchAtLogin, controller.draft.StartInTray, toggle.Disabled, toggle.Checked)
	}
	for _, label := range []string{hidden, "关于与更新", "自动检查更新", "应用设置"} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	if !controller.draft.LaunchAtLogin || controller.draft.StartInTray || !controller.draft.AutoCheck || len(savedSettings(actions)) != 0 {
		t.Fatal("跨页修改应保留在同一草稿中，不能提前写入")
	}
	if err := tester.Click("取消修改"); err != nil {
		t.Fatal(err)
	}
	if controller.draft != actions.state.Settings {
		t.Fatal("取消修改应同时还原启动和更新偏好")
	}
}

func TestScheduleOffDoesNotRequireFrequencySetup(t *testing.T) {
	controller := New(fixture())
	controller.page, controller.tab = "path", 2
	tester := native.NewTester(controller.render, 620, 520)
	if tester.HasText("备份间隔") || tester.HasText("计划模式") {
		t.Fatal("disabled scheduling exposes unnecessary setup")
	}
	if err := tester.Click("启用自动备份"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("备份间隔") || !tester.HasText("保存计划") || controller.view.Settings.ScheduleEnabled {
		t.Fatal("schedule draft was not disclosed or was applied without saving")
	}
	if err := tester.Click("取消修改"); err != nil {
		t.Fatal(err)
	}
	if controller.draft.ScheduleEnabled || tester.HasText("备份间隔") {
		t.Fatal("cancelling did not restore the saved disabled state")
	}
}

func TestScheduleEditorKeepsSavedPlanUntilSave(t *testing.T) {
	actions := fixture()
	actions.state.Settings.ScheduleEnabled = true
	actions.state.Settings.TextSize = "comfortable"
	actions.state.Settings.IntervalHours = 168
	actions.state.NextRun, actions.state.LastPlanResult = "下次检查 11-16 09:30", "unchanged"
	controller := New(actions)
	controller.page, controller.tab = "path", 2
	tester := native.NewTester(controller.render, 620, 520)
	if err := tester.Click("每天定时"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"本地时间", "保存计划", "下次运行", "11-16 09:30", "每 168 小时", "无变化"} {
		if !tester.HasText(text) {
			t.Fatalf("切换到每日计划草稿后缺少 %q", text)
		}
	}
	if err := tester.Click("执行记录 查看"); err != nil {
		t.Fatal(err)
	}
	if controller.tab != 3 || controller.draft.ScheduleMode != "daily" || controller.view.Settings.ScheduleMode != "interval" {
		t.Fatal("查看记录应保留草稿，不应提前应用")
	}
}

func TestOnboardingDoesNotExposeSettingsBeforeFirstUse(t *testing.T) {
	actions := fixture()
	actions.state.Settings.OnboardingDone = false
	controller := New(actions)
	tester := native.NewTester(controller.render, 620, 520)
	if !tester.HasText("开始使用") || !tester.HasText("先看看") {
		t.Fatal("first run lacks an immediate way to start")
	}
	for _, label := range []string{"计划模式", "备份间隔", "引导开机自启", "引导进入托盘"} {
		if _, exists := tester.Find(label); exists {
			t.Fatalf("first run requires unnecessary configuration: %s", label)
		}
	}
}

func TestSearchMatchesDisplayedDatesAndChineseSources(t *testing.T) {
	actions := fixture()
	timestamp := time.Date(2026, 11, 14, 18, 30, 0, 0, time.Local)
	actions.state.Snapshots[0].CreatedAt = timestamp.Format(time.RFC3339)
	actions.state.Snapshots[0].Source = "before-restore"
	actions.state.Records = []app.Record{{At: timestamp.Format(time.RFC3339), Trigger: "automatic", Outcome: "success", Message: "检查完成"}}
	controller := New(actions)
	controller.page, controller.tab = "path", 1
	tester := native.NewTester(controller.render, 1180, 780)
	for _, query := range []string{"2026-11-14 18:30", "恢复前保护"} {
		controller.snapshotQuery = query
		tester.SetSize(1180, 780)
		if !tester.HasText("2026-11-14 18:30") {
			t.Fatalf("displayed snapshot text is not searchable: %s", query)
		}
	}
	controller.tab = 3
	for _, query := range []string{"2026-11-14 18:30", "自动", "成功"} {
		controller.recordQuery = query
		tester.SetSize(1180, 780)
		if !tester.HasText("检查完成") {
			t.Fatalf("displayed record text is not searchable: %s", query)
		}
	}
	if actions.state.Snapshots[0].CreatedAt != timestamp.Format(time.RFC3339) {
		t.Fatal("display formatting changed the original snapshot timestamp")
	}
}

func TestRecordDetailsSurviveResizeAndFiltering(t *testing.T) {
	actions := fixture()
	// 记录只精确到秒，同秒的两次操作不能共用一个详情气泡。
	const at = "2026-11-14 09:30:00"
	actions.state.Records = []app.Record{
		{At: at, Operation: "自动备份", Trigger: "schedule", Outcome: "skipped", Message: "未到备份时间"},
		{At: at, Operation: "恢复 PATH", Trigger: "manual", Outcome: "partial", Message: "系统 PATH 写入失败", Result: &app.OperationResult{Title: "已恢复用户 PATH"}},
		{At: "2026-11-15 08:00", Operation: "自动备份", Trigger: "automatic", Outcome: "unchanged"},
	}
	controller := New(actions)
	controller.page, controller.tab = "path", 3
	tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: true}})
	for _, width := range []int{1180, 620} {
		tester.SetSize(width, 520)
		if tester.HasText("说明") != (width == 1180) || !tester.HasText("未到备份时间") || !tester.HasText("已跳过") || !tester.HasText("定时") || !tester.HasText("PATH 无变化，未创建新快照") {
			t.Fatalf("%d: 列表样式或记录文本不正确", width)
		}
		label := "查看记录 " + at + " 恢复 PATH"
		button, ok := tester.Find(label)
		if !ok || button.X+button.W > float32(width) || width == 620 && button.W < 380 {
			t.Fatalf("%d: 详情入口超出视口或窄窗未整行可点：%v", width, button)
		}
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		if !tester.HasText("已恢复用户 PATH") || tester.HasText("关闭详情") {
			t.Fatalf("%d: 打开了错误的同秒记录", width)
		}
		tester.Key(0, native.KeyEscape)
	}
	if err := tester.Click("搜索执行记录"); err != nil {
		t.Fatal(err)
	}
	tester.Type("已跳过")
	tester.Frame()
	if tester.HasText("系统 PATH 写入失败") || !tester.HasText("未到备份时间") {
		t.Fatal("窄窗应按本地化结果筛选")
	}
	if err := tester.Click("查看记录 " + at + " 自动备份"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("关闭详情") || !strings.Contains(controller.textDetail, "触发：定时") || !strings.Contains(controller.textDetail, "结果：已跳过") {
		t.Fatal("普通记录详情未显示中文触发和结果")
	}
}
