package ui

import (
	"math"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

func TestHomeUsesLiveStateWithoutDemoData(t *testing.T) {
	actions := fixture()
	actions.state.Snapshots = append(actions.state.Snapshots, app.Snapshot{ID: "damaged", CreatedAt: "2099-01-01", Error: "损坏快照"})
	controller := New(actions)
	tester := native.NewTester(controller.render, 1180, 780)
	for _, expected := range []string{"备份状态", "可用快照", "用户 PATH", "系统 PATH", "自动备份", "尚未开启", "当前 PATH"} {
		if !tester.HasText(expected) {
			t.Fatalf("missing actual state %q", expected)
		}
	}
	for _, fabricated := range []string{"21 条路径", "20:00", "Demo", "2099-01-01"} {
		if tester.HasText(fabricated) {
			t.Fatalf("unexpected demo or corrupt snapshot state %q", fabricated)
		}
	}
}

func TestHomeRecentSnapshotOpensActualDetail(t *testing.T) {
	for _, width := range []int{620, 1180} {
		actions := fixture()
		actions.state.Snapshots = append(actions.state.Snapshots, app.Snapshot{ID: "broken", CreatedAt: "2099-01-01", Error: "损坏"})
		controller := New(actions)
		controller.snapshotQuery, controller.multiSelect = "旧筛选", true
		controller.checked["broken"] = true
		tester := native.NewTester(controller.render, width, 520)
		if err := tester.Click("可用快照 1 份 · 最近 2026-11-12 12:00"); err != nil {
			t.Fatal(err)
		}
		if controller.snapshotID != "snapshot-1" || !tester.HasText("恢复快照…") || len(actions.previewCalls) != 0 {
			t.Fatal("概览应只打开最新可读快照详情，不发起恢复")
		}
		if width == 620 {
			if err := tester.Click("返回快照列表"); err != nil {
				t.Fatal(err)
			}
		}
		if !tester.HasText("选择多份") || !tester.HasText("查看快照 snapshot-1") || len(controller.selectedSnapshots()) != 0 {
			t.Fatal("从概览查看快照不应沿用旧的筛选和删除选择")
		}
	}
}

func TestHomeOpensRequestedPathScope(t *testing.T) {
	controller := New(fixture())
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("系统 PATH 1 项"); err != nil {
		t.Fatal(err)
	}
	if controller.page != "path" || controller.tab != 0 || controller.pathScope != 1 || !tester.HasText("系统 PATH搜索") {
		t.Fatal("overview did not open the system PATH")
	}
	if err := tester.Click("概览"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("用户 PATH 3 项"); err != nil {
		t.Fatal(err)
	}
	if controller.page != "path" || controller.pathScope != 0 || !tester.HasText("用户 PATH搜索") {
		t.Fatal("overview did not open the user PATH")
	}
}

func TestHomeBackupSubmitsExistingAction(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("立即备份"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		actions.mu.Lock()
		called := actions.backups
		actions.mu.Unlock()
		if called == 1 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("home backup did not submit exactly one real action")
}

func TestHomePreservesPathSearchAndSettingsDraftAcrossNavigation(t *testing.T) {
	controller := New(fixture())
	controller.panes[0].query = "One"
	controller.synchronize()
	controller.draft.ProxyURL = "http://127.0.0.1:7890"
	tester := native.NewTester(controller.render, 1180, 780)
	for _, label := range []string{"用户 PATH 3 项", "概览", "应用设置", "概览", "自动备份 尚未开启", "概览"} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("navigate %q: %v", label, err)
		}
	}
	if controller.panes[0].query != "One" || controller.draft.ProxyURL != "http://127.0.0.1:7890" {
		t.Fatal("home navigation erased unrelated local state")
	}
}

func TestHomeStateSummaries(t *testing.T) {
	count, snapshot := validSnapshotSummary([]app.Snapshot{
		{ID: "old", CreatedAt: "2026-11-11 18:00"},
		{ID: "broken", CreatedAt: "2099-01-01", Error: "unreadable"},
		{ID: "new", CreatedAt: "2026-11-13 09:00"},
	})
	if count != 2 || snapshot.ID != "new" {
		t.Fatalf("snapshot summary = %d %#v", count, snapshot)
	}
	view := app.View{Settings: app.Settings{ScheduleEnabled: true, ScheduleMode: "daily", DailyHour: 9, DailyMinute: 30}, NextRun: "2026-11-14 09:30"}
	status, detail := scheduleSummary(view)
	if status != view.NextRun || detail != "每天 09:30 · 本地时间" {
		t.Fatalf("schedule = %q %q", status, detail)
	}
	view.Settings.ScheduleEnabled = false
	status, _ = scheduleSummary(view)
	if status != "尚未开启" {
		t.Fatal("disabled schedule claimed a pending run")
	}
}

func TestHomeNavigationFitsThemesAndDPI(t *testing.T) {
	for _, dimensions := range [][2]int{{620, 520}, {780, 600}, {1180, 780}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			for _, scale := range []float32{1, 1.25, 1.5, 2} {
				controller := New(fixture())
				tester := native.NewTester(controller.render, dimensions[0], dimensions[1])
				tester.SetDark(dark)
				tester.SetScale(scale)
				for _, label := range []string{"概览", "PATH 保护", "快照", "自动备份", "活动记录", "应用设置", "立即备份", "用户 PATH 3 项", "自动备份 尚未开启"} {
					bounds, exists := tester.Find(label)
					if !exists || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(dimensions[0])+0.5 || bounds.Y+bounds.H > float32(dimensions[1])+0.5 {
						t.Fatalf("size=%v dark=%v scale=%v control=%q bounds=%#v", dimensions, dark, scale, label, bounds)
					}
				}
			}
		}
	}
}

func TestNeutralPaletteUsesReadableText(t *testing.T) {
	light := refinedTheme(native.LightTheme())
	dark := refinedTheme(native.DarkTheme())
	if light.Accent != native.Hex("#2a6bf2") || dark.Accent != native.Hex("#6fa3ff") {
		t.Fatal("primary actions must use the clear blue accent")
	}
	for _, theme := range []*native.Theme{&light, &dark} {
		luminance := func(color native.Color) float64 {
			linear := func(channel uint8) float64 {
				value := float64(channel) / 255
				if value <= 0.04045 {
					return value / 12.92
				}
				return math.Pow((value+0.055)/1.055, 2.4)
			}
			return 0.2126*linear(color.R) + 0.7152*linear(color.G) + 0.0722*linear(color.B)
		}
		foreground, background := luminance(theme.TextMuted), luminance(contentColor(theme))
		contrast := (max(foreground, background) + 0.05) / (min(foreground, background) + 0.05)
		if contrast < 4.5 {
			t.Fatalf("muted text contrast %.2f is below 4.5", contrast)
		}
	}
	if dark.AccentText != native.Hex("#0b1220") || panelColor(&dark) != native.Hex("#1a1f28") {
		t.Fatal("dark theme lost legible primary buttons or opaque panels")
	}
	if light.Font != misansFamily || light.FontSize != 13.5 {
		t.Fatal("embedded MiSans typography lost its standard size scale")
	}
	compact := refinedTheme(native.LightTheme(), app.Settings{TextSize: "compact"})
	comfortable := refinedTheme(native.LightTheme(), app.Settings{TextSize: "comfortable"})
	if compact.FontSize != 12.5 || comfortable.FontSize != 15 {
		t.Fatal("text size settings no longer map to three readable scales")
	}
}

// 通用设置只保留可修改项；快照列表下方仍用真实统计信息收口。
func TestDensePagesExposeRealStateAndDirectActions(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.ShowSettings()
	tester := native.NewTester(controller.render, 1180, 780)
	for _, label := range []string{"主题", "字号", "开机自启", "关闭窗口", "跟随系统", "小", "标准", "大"} {
		if !tester.HasText(label) {
			t.Fatalf("settings page missing preference control %q", label)
		}
	}
	for _, removed := range []string{"当前状态", "PATH 列表", "快照列表", "执行记录"} {
		if tester.HasText(removed) {
			t.Fatalf("settings page still shows duplicate dashboard entry %q", removed)
		}
	}
	controller.page, controller.tab = "path", 1
	tester = native.NewTester(controller.render, 1180, 780)
	for _, label := range []string{"查看快照 snapshot-1", "恢复快照…", "份可用"} {
		if !tester.HasText(label) {
			t.Fatalf("snapshot list lost its accessible row action %q", label)
		}
	}
}

// 快照表格按实际行数收口，三份快照仍要保留完整的行操作，统计信息合并到工具栏。
func TestSnapshotListKeepsEveryRowAndFillsRemainder(t *testing.T) {
	actions := fixture()
	actions.state.Snapshots = append(actions.state.Snapshots,
		app.Snapshot{ID: "snapshot-2", CreatedAt: "2026-11-14 09:30", Source: "automatic", Summary: "自动备份"},
		app.Snapshot{ID: "snapshot-3", CreatedAt: "2026-11-13 18:20", Source: "before-restore", User: actions.state.User, System: actions.state.System},
	)
	controller := New(actions)
	controller.page, controller.tab = "path", 1
	tester := native.NewTester(controller.render, 1180, 780)
	for _, label := range []string{"查看快照 snapshot-1", "查看快照 snapshot-2", "查看快照 snapshot-3", "3 份可用", "选择多份", "与当前相同", "有差异"} {
		if !tester.HasText(label) {
			t.Fatalf("snapshot list lost %q", label)
		}
	}
	actions.state.Problems = []app.Problem{{Code: "path-read", Title: "PATH 暂时无法读取"}}
	tester.Frame()
	if tester.HasText("与当前相同") || tester.HasText("有差异") || !tester.HasText("待刷新") {
		t.Fatal("PATH 读取失败时不能用上次读取的数据判断快照是否相同")
	}
}

func TestFilteredOutSnapshotCannotBeRestoredFromDetail(t *testing.T) {
	actions := fixture()
	actions.state.Snapshots = append(actions.state.Snapshots, app.Snapshot{ID: "other", CreatedAt: "2026-11-11 09:00"})
	controller := New(actions)
	controller.page, controller.tab = "path", 1
	tester := native.NewTester(controller.render, 1180, 780)
	controller.snapshotQuery = "other"
	tester.Frame()
	if !tester.HasText("查看快照 other") || tester.HasText("恢复快照…") {
		t.Fatal("搜索不能继续提供已被筛掉的快照的恢复按钮")
	}
	if err := tester.Click("查看快照 other"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("恢复快照…") || controller.snapshotID != "other" {
		t.Fatal("选中匹配行后应恢复详情入口")
	}
}

func TestSnapshotSearchAfterRemovalDistinguishesEmptyLibrary(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.page, controller.tab, controller.snapshotQuery = "path", 1, "snapshot-1"
	tester := native.NewTester(controller.render, 1180, 780)
	actions.state.Snapshots = []app.Snapshot{{ID: "snapshot-2", CreatedAt: "2026-11-15 09:00"}}
	tester.Frame()
	if !tester.HasText("暂无匹配快照") || !tester.HasText("清空搜索") || tester.HasText("创建还原点") || tester.HasText("恢复快照…") {
		t.Fatal("删除唯一匹配项后应引导清空搜索，而不是提示备份或恢复")
	}
	controller.snapshotQuery = ""
	tester.Frame()
	if !tester.HasText("查看快照 snapshot-2") {
		t.Fatal("清空搜索后应能找到其余快照")
	}
	actions.state.Snapshots = nil
	tester.Frame()
	if !tester.HasText("创建还原点") || tester.HasText("暂无匹配快照") {
		t.Fatal("没有任何快照时才应引导备份")
	}
	actions.state.Problems = []app.Problem{{Code: "snapshot-directory-missing", Action: "data", Title: "找不到快照目录"}}
	tester.Frame()
	if tester.HasText("创建还原点") || !tester.HasText("找不到快照目录") {
		t.Fatal("目录读取失败不能提示创建备份")
	}
}

func TestSnapshotHasExplicitAccessibleDetailAction(t *testing.T) {
	for _, width := range []int{620, 1180} {
		controller := New(fixture())
		controller.page, controller.tab = "path", 1
		tester := native.NewTester(controller.render, width, 780)
		if err := tester.Click("查看快照 snapshot-1"); err != nil {
			t.Fatal(err)
		}
		if controller.snapshotID != "snapshot-1" {
			t.Fatalf("explicit snapshot action did not open detail at width %d", width)
		}
		if width >= 900 && !tester.HasText("恢复快照…") {
			t.Fatalf("wide snapshot detail was not displayed at width %d", width)
		}
		if width < 900 {
			// 窄窗单击一行直接进入详情，返回按钮回到列表。
			if !controller.snapshotDetailOpen || !tester.HasText("恢复快照…") {
				t.Fatalf("narrow snapshot detail was not displayed at width %d", width)
			}
			if err := tester.Click("返回快照列表"); err != nil {
				t.Fatal(err)
			}
			if controller.snapshotDetailOpen {
				t.Fatalf("back did not return to the list at width %d", width)
			}
		}
	}
}

// 连续工作面避免层层卡片；所有分组共享同一套尺寸与字阶。
func TestSharedSurfaceAndTypographyStayConsistent(t *testing.T) {
	light := refinedTheme(native.LightTheme())
	dark := refinedTheme(native.DarkTheme())
	for _, theme := range []*native.Theme{&light, &dark} {
		content, panel := contentColor(theme), panelColor(theme)
		if content.A != 255 || panel.A != 255 {
			t.Fatal("window bottom and grouped rows must remain opaque")
		}
		// 分组行只比窗口底亮一档，差值保持在一条细边的量级内。
		if panel.R <= content.R || panel.R-content.R > 16 || panel.G <= content.G || panel.G-content.G > 16 || panel.B <= content.B || panel.B-content.B > 16 {
			t.Fatal("grouped rows must stay one step above the window bottom")
		}
	}
	if light.Spacing != 4 || light.Radius != controlRadius || controlHeight != 32 {
		t.Fatal("shared control metrics drifted apart")
	}
}
