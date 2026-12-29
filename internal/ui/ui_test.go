package ui

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

type testActions struct {
	mu            sync.Mutex
	state         app.View
	previewCalls  []app.Preview
	restored      []app.Preview
	copied        []string
	saved         []app.Settings
	closed        []string
	backups       int
	restarts      int
	updateRetries int
	exitCancels   int
	dlCancels     int
}

func (actions *testActions) View() app.View {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	return actions.state
}
func (actions *testActions) Refresh() {}
func (actions *testActions) Backup() {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	actions.backups++
}
func (actions *testActions) PreviewRestore(id string, user, system bool) (app.Preview, error) {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	preview := app.Preview{Token: "verified-preview", SnapshotID: id, User: user, System: system}
	actions.previewCalls = append(actions.previewCalls, preview)
	return preview, nil
}
func (actions *testActions) Restore(preview app.Preview) {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	actions.restored = append(actions.restored, preview)
}
func (actions *testActions) DeleteSnapshots([]string) {}
func (actions *testActions) SaveSettings(settings app.Settings) {
	actions.mu.Lock()
	defer actions.mu.Unlock()
	actions.saved = append(actions.saved, settings)
}
func (actions *testActions) CompleteOnboarding(app.Settings, bool) {}
func (actions *testActions) ImportLegacy()                         {}
func (actions *testActions) MoveSnapshots(string)                  {}
func (actions *testActions) DisableLegacy(string)                  {}
func (actions *testActions) UndoLegacy(string)                     {}
func (actions *testActions) CancelDownload()                       { actions.dlCancels++ }
func (actions *testActions) OpenUpdateSource()                     {}
func (actions *testActions) CheckUpdate()                          {}
func (actions *testActions) DownloadUpdate()                       {}
func (actions *testActions) RestoreBrowsers()                      { actions.state.Browser.Hidden = 0 }
func (actions *testActions) RestartUpdate()                        { actions.restarts++ }
func (actions *testActions) RetryUpdate()                          { actions.updateRetries++ }
func (actions *testActions) CancelExit()                           { actions.exitCancels++; actions.state.PendingExit = "" }
func (actions *testActions) DismissUpdate(version string) {
	actions.state.Update.DismissedVersion = actions.state.Update.State + ":" + version
}
func (actions *testActions) TestProxy(app.Settings)           {}
func (actions *testActions) Copy(text string)                 { actions.copied = append(actions.copied, text) }
func (actions *testActions) ChooseDirectory() (string, error) { return "", nil }
func (actions *testActions) OpenDataDirectory()               {}
func (actions *testActions) RequestClose(behavior string, remember bool) {
	actions.closed = append(actions.closed, behavior)
}
func (actions *testActions) Quit() {}

func fixture() *testActions {
	return &testActions{state: app.View{
		Version: "test", TrayAvailable: true,
		Settings:  app.Settings{Theme: "system", TextSize: "standard", ProxyMode: "system", CloseBehavior: "ask", OnboardingDone: true, ScheduleMode: "interval", IntervalHours: 6},
		User:      app.Scope{Exists: true, Type: "REG_EXPAND_SZ", Text: "C:\\One;;C:\\One", Entries: []app.Entry{{Index: 1, Text: "C:\\One"}, {Index: 2, Text: ""}, {Index: 3, Text: "C:\\One"}}},
		System:    app.Scope{Exists: true, Type: "REG_SZ", Text: "C:\\Windows", Entries: []app.Entry{{Index: 1, Text: "C:\\Windows"}}},
		Snapshots: []app.Snapshot{{ID: "snapshot-1", CreatedAt: "2026-11-12 12:00", Source: "手动", Summary: "测试快照", User: app.Scope{Exists: true, Type: "REG_SZ", Text: "C:\\Old", Entries: []app.Entry{{Index: 1, Text: "C:\\Old"}}}}},
	}}
}

func TestFilterPreservesOriginalEntries(t *testing.T) {
	entries := fixture().state.User.Entries
	got := filterEntries(entries, "one")
	want := []app.Entry{entries[0], entries[2]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered = %#v, want %#v", got, want)
	}
	if len(filterEntries(entries, "")) != 3 {
		t.Fatal("empty or duplicate entries were removed")
	}
}

func TestDiffRetainsOrderDuplicatesAndEmpty(t *testing.T) {
	before := app.Scope{Exists: true, Type: "REG_SZ", Entries: []app.Entry{{Index: 1, Text: "A"}, {Index: 2, Text: ""}, {Index: 3, Text: "A"}}}
	after := before
	after.Entries = []app.Entry{{Index: 1, Text: "A"}, {Index: 2, Text: "A"}, {Index: 3, Text: ""}}
	changes := displayChanges(before, after, "用户")
	if len(changes) != 2 || changes[0].Before != "（空条目）" || changes[0].After != "A" {
		t.Fatalf("changes = %#v", changes)
	}
}

func TestDiffMarksMissingPositionsNotPlaceholderText(t *testing.T) {
	short := app.Scope{Entries: []app.Entry{{Text: "（无此项）"}}}
	long := app.Scope{Entries: []app.Entry{{Text: "A"}, {Text: ""}, {Text: "A"}}}
	for _, tc := range []struct {
		from, to app.Scope
		want     rune
	}{{short, long, '+'}, {long, short, '−'}} {
		rows := scopeRows(tc.from, tc.to, "用户")
		if len(rows) != 3 || rows[0].mark != '△' || rows[1].mark != tc.want || rows[2].mark != tc.want {
			t.Errorf("应按位置存在性区分修改和增减，保留空项和重复项：%+v", rows)
		}
	}
}

func TestRestorePreviewNamesEmptyEntriesWithoutChangingPaths(t *testing.T) {
	changes := []app.Change{
		{Kind: "条目数量", Before: " × 0", After: " × 1"},
		{Kind: "条目数量", Before: " × 2 × 1", After: " × 2 × 0"},
		{Kind: "顺序／原始条目", Before: " × 0", After: "A;;B"},
	}
	rows := previewRows(changes)
	if len(rows) != 3 || rows[0].before != "（空条目） × 0" || rows[0].after != "（空条目） × 1" || rows[0].mark != markAdded {
		t.Fatalf("空条目的名称或数量丢失：%+v", rows)
	}
	if rows[1].before != " × 2 × 1" || rows[1].mark != markRemoved || rows[2].before != " × 0" || changes[0].After != " × 1" {
		t.Fatalf("不能改写含乘号的真实路径、原值或业务预览：%+v", rows)
	}
}

func TestDiffReportsInvisibleRawByteChanges(t *testing.T) {
	before := app.Scope{Exists: true, Type: "REG_SZ", Text: "A", RawDigest: "before", RawSize: 2}
	after := before
	after.RawDigest = "after"
	after.RawSize = 4
	changes := displayChanges(before, after, "用户")
	if samePath(before, after) {
		t.Fatal("原始字节不同时列表不能显示与当前相同")
	}
	if len(changes) != 1 || changes[0].Kind != "原始字节" {
		t.Fatal(changes)
	}
}

func TestNativeLayoutsAndTabs(t *testing.T) {
	for _, width := range []int{1180, 780, 620} {
		controller := New(fixture())
		tester := native.NewTester(controller.render, width, 780)
		if !tester.HasText("PATH 保护") {
			t.Fatalf("missing PATH at width %v", width)
		}
		for _, label := range []string{"快照", "自动备份", "PATH 保护", "应用设置"} {
			if err := tester.Click(label); err != nil {
				t.Fatalf("width %v click %s: %v", width, label, err)
			}
		}
		if !tester.HasText("通用") {
			t.Fatal("settings not rendered")
		}
	}
}

// 整页滚动下的三件事：自绘表头在表格上方并随表格横向移动、工具栏随滚动收窄、搜索框与表头贴在胶囊下沿。
func TestScrolledPageKeepsTableHeaderAndToolbarInStep(t *testing.T) {
	// 条目多一些，页面才滚得到让表头贴上胶囊的位置。
	actions := fixture()
	for index := 4; index <= 12; index++ {
		actions.state.User.Entries = append(actions.state.User.Entries, app.Entry{Index: index, Text: "C:\\Program Files\\ToolNest\\Long\\Path\\Entry"})
	}
	controller := New(actions)
	controller.synchronize()
	controller.page, controller.tab = "path", 0
	tester := native.NewTester(controller.render, 900, 300)
	tester.Frame()
	search, _ := tester.Find("用户 PATH搜索")
	head, _ := tester.Find("路径 · 只读")
	row, _ := tester.Find("01")
	if search.Y+search.H > head.Y || head.Y+head.H > row.Y {
		t.Fatalf("search %.0f..%.0f, header %.0f..%.0f, row %.0f..%.0f: not stacked", search.Y, search.Y+search.H, head.Y, head.Y+head.H, row.Y, row.Y+row.H)
	}
	restGap := head.Y - search.Y
	scopeSwitch, _ := tester.Find("用户 PATH")
	restScope := search.Y - scopeSwitch.Y
	tester.Scroll(300, 250, 40, 0)
	tester.Frame()
	movedHead, _ := tester.Find("路径 · 只读")
	movedRow, _ := tester.Find("01")
	if head.X-movedHead.X != 40 || movedRow.W != 0 {
		t.Fatalf("header %v and index %v did not follow the table sideways", movedHead, movedRow)
	}
	tester.Scroll(300, 150, 0, 1000)
	tester.Frame()
	if controller.pageScroll().Y <= 0 || toolbarHeight(controller.pageScroll().Y) != toolbarCompact {
		t.Fatalf("page scroll %.0f did not compact the toolbar", controller.pageScroll().Y)
	}
	pin := controller.pinTop()
	scope, _ := tester.Find("用户 PATH")
	search, _ = tester.Find("用户 PATH搜索")
	stuck, _ := tester.Find("路径 · 只读")
	// 范围切换、搜索框、表头是一整块固定带：带顶贴着胶囊下沿，块内间距不变。
	if math.Abs(float64(scope.Y-pin)) > 0.5 || math.Abs(float64(search.Y-scope.Y-restScope)) > 0.5 || math.Abs(float64(stuck.Y-search.Y-restGap)) > 0.5 {
		t.Fatalf("scope switch at %.1f, search at %.1f and header at %.1f, want %.1f, %.1f and %.1f", scope.Y, search.Y, stuck.Y, pin, pin+restScope, pin+restScope+restGap)
	}
	if err := tester.Click("复制选中"); err != nil {
		t.Fatalf("button in the scrolled page: %v", err)
	}
}
func TestCopyUsesFullUnchangedPath(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.page = "path"
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("用户 PATH复制完整值"); err != nil {
		t.Fatal(err)
	}
	if len(actions.copied) != 1 || actions.copied[0] != actions.state.User.Text {
		t.Fatalf("copy = %#v", actions.copied)
	}
}

func TestDraftSurvivesBackgroundRefreshAndCancel(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.draft.ProxyURL = "http://127.0.0.1:7890"
	actions.state.Status = "备份完成"
	controller.synchronize()
	if controller.draft.ProxyURL == "" {
		t.Fatal("poll erased unsaved draft")
	}
	if actions.state.Settings.ProxyURL != "" {
		t.Fatal("draft changed persisted settings")
	}
	controller.page = "settings"
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("取消修改"); err != nil {
		t.Fatal(err)
	}
	if controller.draft != actions.state.Settings {
		t.Fatal("cancel did not reset draft")
	}
	if len(actions.saved) != 0 {
		t.Fatal("cancel submitted settings")
	}
}

func TestRestoreDefaultsAndCancelWriteNothing(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.beginRestore("snapshot-1")
	deadline := time.Now().Add(time.Second)
	for !controller.previewReady && time.Now().Before(deadline) {
		controller.synchronize()
		time.Sleep(time.Millisecond)
	}
	if !controller.previewReady {
		t.Fatal("preview did not complete")
	}
	if !controller.preview.User || controller.preview.System {
		t.Fatalf("default preview = %#v", controller.preview)
	}
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("取消恢复"); err != nil {
		t.Fatal(err)
	}
	actions.mu.Lock()
	defer actions.mu.Unlock()
	if len(actions.restored) != 0 {
		t.Fatal("cancel invoked restore")
	}
}

func TestCancelledPreviewCannotReopenOrAuthorize(t *testing.T) {
	controller := New(fixture())
	controller.synchronize()
	controller.beginRestore("snapshot-1")
	controller.dismissModal()
	controller.synchronize()
	if controller.modalOpen || controller.previewReady {
		t.Fatal("cancelled preview became active")
	}
}

func TestCloseCancelDoesNotPersistChoice(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.RequestClose()
	controller.rememberClose = true
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("取消关闭"); err != nil {
		t.Fatal(err)
	}
	if len(actions.closed) != 0 || actions.state.Settings.CloseBehavior != "ask" {
		t.Fatal("cancel closed or persisted preference")
	}
}

func TestProxyValidationDoesNotLeakCredentials(t *testing.T) {
	settings := fixture().state.Settings
	settings.ProxyMode, settings.ProxyURL = "custom", "http://secret:password@127.0.0.1:7890"
	err := validateDraft(settings)
	if err == nil || strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsafe validation error: %v", err)
	}
	settings.ProxyURL = "socks5://127.0.0.1:7890"
	if err := validateDraft(settings); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsAcknowledgementClearsSubmittedPassword(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.draft.ProxyMode = "custom"
	controller.draft.ProxyURL = "http://127.0.0.1:7890"
	controller.draft.ProxyUsername = "test-user"
	controller.draft.ProxyPassword = "test-only-secret"
	submitted := controller.draft
	controller.submitted = &submitted
	actions.state.Settings = persistedSettings(submitted)
	actions.state.SettingsRevision++
	actions.state.Error = "系统托盘暂不可用"
	controller.synchronize()
	if controller.submitted != nil || controller.draft.ProxyPassword != "" || controller.draft != controller.base {
		t.Fatal("acknowledgement kept password or left a saved draft dirty")
	}
}

func TestFailedSaveKeepsDraftAndDoesNotAcknowledgeUnchangedPublicFields(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.draft.ProxyPassword = "test-only-secret"
	submitted := controller.draft
	controller.submitted = &submitted
	actions.state.Error = "系统凭据写入失败"
	controller.synchronize()
	if controller.submitted == nil || controller.draft.ProxyPassword == "" {
		t.Fatal("failed save was treated as successful")
	}
}

func TestDirectoryRefreshKeepsEditableDraftButDoesNotRestoreOldLocation(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.draft.Theme = "dark"
	actions.state.Settings.SnapshotDir = "F:\\snapshots-after-move"
	controller.synchronize()
	if controller.draft.Theme != "dark" || controller.draft.SnapshotDir != actions.state.Settings.SnapshotDir {
		t.Fatal("directory refresh erased draft or retained old path")
	}
}

func TestScopeSearchRemainsIndependentWhenResizing(t *testing.T) {
	controller := New(fixture())
	controller.page = "path"
	controller.panes[0].query, controller.panes[1].query = "One", "Windows"
	tester := native.NewTester(controller.render, 1180, 780)
	tester.SetSize(620, 520)
	if err := tester.Click("系统 PATH"); err != nil {
		t.Fatal(err)
	}
	tester.SetSize(1180, 780)
	if controller.panes[0].query != "One" || controller.panes[1].query != "Windows" {
		t.Fatal("resizing merged or cleared scope searches")
	}
}

func TestPlanAcknowledgementKeepsUnrelatedDraft(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.draft.Theme = "dark"
	controller.draft.IntervalHours = 12
	submitted := actions.state.Settings
	copySchedule(&submitted, controller.draft)
	controller.submitted, controller.submittedSchedule = &submitted, true
	actions.state.Settings = submitted
	actions.state.SettingsRevision++
	controller.synchronize()
	if controller.draft.Theme != "dark" || controller.base.Theme != "system" || !sameSchedule(controller.draft, controller.base) {
		t.Fatal("saving plan overwrote unrelated draft or did not acknowledge schedule")
	}
}

func longRestorePreview(controller *Controller) {
	controller.openModal("restore")
	controller.snapshotID, controller.restoreUser, controller.previewReady = "snapshot-1", true, true
	for i := 1; i <= 24; i++ {
		controller.preview.Changes = append(controller.preview.Changes, app.Change{
			Scope: "user", Kind: "条目数量", Before: fmt.Sprintf("路径%d × 0", i), After: fmt.Sprintf("路径%d × 1", i),
		})
	}
	controller.preview.Changes[1] = app.Change{Scope: "user", Kind: "条目数量", Before: " × 0", After: " × 1"}
}

func TestLongRestorePreviewScrollsWithoutCoveringActions(t *testing.T) {
	actions := fixture()
	actions.state.Settings.TextSize = "comfortable"
	controller := New(actions)
	longRestorePreview(controller)
	tester := native.NewTester(controller.render, 620, 520)
	tester.Advance(600 * time.Millisecond)
	first, ok := tester.Find("路径1 × 0")
	if !ok || first.H < 15 {
		t.Fatalf("无法阅读首条变更：%+v", first)
	}
	tester.Scroll(first.X+5, first.Y+8, 0, 1600)
	tester.Frame()
	last, visible := tester.Find("路径24 × 0")
	cancel, ok := tester.Find("取消恢复")
	if !visible || last.H < 15 || !ok || last.Y+last.H > cancel.Y || cancel.Y+cancel.H > 504 {
		t.Fatalf("无法滚到末条或操作被遮挡：末条=%+v 取消=%+v", last, cancel)
	}
	if err := tester.Click("取消恢复"); err != nil || controller.modalOpen || len(actions.restored) != 0 {
		t.Fatalf("长预览不能安全取消：%v", err)
	}
}

func TestRestoreConfirmSubmitsOnlyVerifiedUserScope(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.synchronize()
	controller.beginRestore("snapshot-1")
	deadline := time.Now().Add(time.Second)
	for !controller.previewReady && time.Now().Before(deadline) {
		controller.synchronize()
		time.Sleep(time.Millisecond)
	}
	if !controller.previewReady {
		t.Fatal("preview did not complete")
	}
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("确认恢复所选范围"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		actions.mu.Lock()
		if len(actions.restored) > 0 {
			preview := actions.restored[0]
			actions.mu.Unlock()
			if preview.Token != "verified-preview" || !preview.User || preview.System {
				t.Fatalf("restored = %#v", preview)
			}
			return
		}
		actions.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	t.Fatal("confirmation did not submit restore")
}

func TestNarrowSnapshotDetailAndDefaultDeleteSelection(t *testing.T) {
	controller := New(fixture())
	controller.page = "path"
	controller.tab = 1
	tester := native.NewTester(controller.render, 620, 520)
	if len(controller.selectedSnapshots()) != 0 {
		t.Fatal("snapshot delete selection was not empty by default")
	}
	if err := tester.Click("查看快照 snapshot-1"); err != nil {
		t.Fatal(err)
	}
	if !controller.snapshotDetailOpen || !tester.HasText("恢复快照…") {
		t.Fatal("narrow snapshot detail was not displayed")
	}
	if err := tester.Click("返回快照列表"); err != nil {
		t.Fatal(err)
	}
	if controller.snapshotDetailOpen {
		t.Fatal("back did not restore list")
	}
}

func TestSnapshotDeleteSelectionUsesAccessibleCheckbox(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.page = "path"
	controller.tab = 1
	tester := native.NewTester(controller.render, 1180, 780)
	if err := tester.Click("选择多份"); err != nil {
		t.Fatal(err)
	}
	if _, exists := tester.AccessByRole(native.RoleCheckBox, "选择快照 snapshot-1"); !exists {
		t.Fatal("snapshot delete checkbox is missing from the accessibility tree")
	}
	if err := tester.Click("选择快照 snapshot-1"); err != nil {
		t.Fatal(err)
	}
	if len(controller.selectedSnapshots()) != 1 || controller.selectedSnapshots()[0] != "snapshot-1" {
		t.Fatalf("delete checkbox did not select the snapshot: %#v", controller.selectedSnapshots())
	}
	if !tester.HasText("删除选中 (1)") {
		t.Fatal("delete button did not report selected count")
	}
	if err := tester.Click("删除选中 (1)"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("删除 1 份快照？") {
		t.Fatal("delete confirmation was not opened")
	}
	if err := tester.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if len(controller.selectedSnapshots()) != 1 {
		t.Fatal("cancel unexpectedly cleared delete selection")
	}
}

func TestNativeRenderThemesAndScale(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1.25, 1.5, 2} {
			controller := New(fixture())
			controller.page = "path"
			tester := native.NewTester(controller.render, 780, 600)
			tester.SetDark(dark)
			tester.SetScale(scale)
			for _, label := range []string{"刷新 PATH", "立即备份", "应用设置"} {
				bounds, exists := tester.Find(label)
				if !exists || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 780.5 || bounds.Y+bounds.H > 600.5 {
					t.Fatalf("dark %v scale %v %q bounds %#v", dark, scale, label, bounds)
				}
			}
		}
	}
}

func TestNarrowDialogsKeepCriticalActionsVisible(t *testing.T) {
	for _, scenario := range []struct{ kind, action string }{
		{"restore", "确认恢复所选范围"}, {"onboarding", "开始使用"}, {"close", "确认关闭"}, {"import", "确认导入"},
	} {
		controller := New(fixture())
		controller.synchronize()
		controller.onboarding = controller.view.Settings
		controller.restoreUser = true
		controller.preview = app.Preview{Token: "verified-preview", SnapshotID: "snapshot-1", User: true}
		controller.openModal(scenario.kind)
		controller.previewReady = true
		tester := native.NewTester(controller.render, 620, 520)
		bounds, exists := tester.Find(scenario.action)
		if !exists || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 620.5 || bounds.Y+bounds.H > 520.5 {
			t.Fatalf("dialog %s action %q bounds %#v", scenario.kind, scenario.action, bounds)
		}
	}
}

func TestNativeRenderReview(t *testing.T) {
	directory := os.Getenv("TOOLNEST_UI_REVIEW_DIR")
	if directory == "" {
		t.Skip("set TOOLNEST_UI_REVIEW_DIR to export native headless review images")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for _, screen := range []struct {
		name          string
		width, height int
		dark          bool
		page          string
		tab           int
		settings      int
	}{
		{"home-light", 1180, 780, false, "home", 0, 0},
		{"home-dark", 1180, 780, true, "home", 0, 0},
		{"home-narrow", 620, 520, false, "home", 0, 0},
		{"current-light", 1180, 780, false, "path", 0, 0},
		{"current-dark", 1180, 780, true, "path", 0, 0},
		{"current-narrow", 620, 520, false, "path", 0, 0},
		{"current-scrolled", 620, 520, true, "path", 0, 0},
		{"settings-light", 1180, 780, false, "settings", 0, 1},
		{"settings-dark", 1180, 780, true, "settings", 0, 1},
		{"settings-narrow", 620, 520, false, "settings", 0, 1},
		{"settings-wide", 2048, 1114, true, "settings", 0, 1},
		{"advanced-light", 1180, 780, false, "settings", 0, 4},
		{"advanced-narrow", 620, 520, true, "settings", 0, 4},
		{"storage-light", 1180, 780, false, "settings", 0, 3},
		{"storage-narrow", 620, 520, true, "settings", 0, 3},
		{"proxy-dark", 1180, 780, true, "settings", 0, 2},
		{"proxy-light", 1180, 780, false, "settings", 0, 2},
		{"proxy-narrow", 620, 520, false, "settings", 0, 2},
		{"updates-light", 1180, 780, false, "updates", 0, 0},
		{"updates-dark", 1180, 780, true, "updates", 0, 0},
		{"updates-wide", 2048, 1114, false, "updates", 0, 0},
		{"updates-narrow", 620, 520, false, "updates", 0, 0},
		{"updates-download", 620, 520, true, "updates", 0, 0},
		{"updates-verify", 620, 520, false, "updates", 0, 0},
		{"updates-error", 620, 520, false, "updates", 0, 0},
		{"updates-blocked", 620, 520, true, "updates", 0, 0},
		{"updates-detail", 620, 520, true, "updates", 0, 0},
		{"updates-notes", 620, 520, false, "updates", 0, 0},
		{"updates-restart", 620, 520, false, "updates", 0, 0},
		{"updates-retry", 620, 520, true, "updates", 0, 0},
		{"snapshots-dark", 1180, 780, true, "path", 1, 0},
		{"snapshots-light", 1180, 780, false, "path", 1, 0},
		{"snapshots-no-match", 1180, 780, true, "path", 1, 0},
		{"snapshots-scrolled", 1180, 540, false, "path", 1, 0},
		{"snapshots-selected", 1180, 780, false, "path", 1, 0},
		{"snapshots-select", 1180, 780, false, "path", 1, 0},
		{"snapshot-comparison", 1180, 780, false, "path", 1, 0},
		{"snapshot-comparison-narrow", 620, 520, false, "path", 1, 0},
		{"snapshot-comparison-wide", 2048, 1114, false, "path", 1, 0},
		{"restore-narrow", 620, 520, false, "path", 1, 0},
		{"current-wide", 2048, 1114, false, "path", 0, 0},
		{"schedule", 1180, 780, false, "path", 2, 0},
		{"schedule-interval", 1180, 780, false, "path", 2, 0},
		{"schedule-dark", 1180, 780, true, "path", 2, 0},
		{"schedule-narrow", 620, 520, false, "path", 2, 0},
		{"records-light", 1180, 780, false, "path", 3, 0},
		{"records-dark", 1180, 780, true, "path", 3, 0},
		{"records-narrow", 620, 520, false, "path", 3, 0},
		{"records-detail", 620, 520, false, "path", 3, 0},
		{"records-scrolled", 980, 560, false, "path", 3, 0},
		{"records-dark-scrolled", 980, 560, true, "path", 3, 0},
		{"desktop-light", 1180, 780, false, "desktop", 0, 0},
		{"desktop-dark", 1180, 780, true, "desktop", 0, 0},
		{"desktop-narrow", 620, 520, false, "desktop", 0, 0},
		{"home-error", 1180, 780, false, "home", 0, 0},
		{"home-result", 1180, 780, false, "home", 0, 0},
		{"home-result-tray", 620, 520, false, "home", 0, 0},
		{"home-result-tray-update", 620, 520, true, "home", 0, 0},
	} {
		actions := fixture()
		if screen.page == "settings" {
			if screen.width == 620 {
				actions.state.Settings.TextSize = "comfortable"
			}
			if screen.settings == 3 {
				actions.state.Settings.SnapshotDir = `D:\Backups\ToolNest\PATH\snapshots`
				actions.state.LegacyCount = 3
				actions.state.LegacyEntries = []app.LegacyEntry{{ID: "startup", Kind: "旧版自启", Description: "登录时启动 ToolNest", Owned: true}}
			}
		}
		if screen.page == "updates" {
			actions.state.Version = "0.1.0"
			actions.state.Settings.AutoCheck = true
			if screen.width == 620 {
				actions.state.Settings.TextSize = "comfortable"
			}
			u := app.Update{State: "available", Current: "0.1.0", Available: "0.2.0", LastCheck: "2026-11-15 08:40", SourceURL: "https://example.invalid/releases"}
			switch screen.name {
			case "updates-light":
				u.State, u.Available = "latest", ""
			case "updates-wide", "updates-narrow", "updates-restart":
				u.State, u.PreparedAt = "ready", "2026-11-15 08:42"
			case "updates-download":
				u.State, u.NetworkPhase = "downloading", "downloading"
				u.Progress, u.Downloaded, u.Total, u.BytesPerSecond = 0.6, 18<<20, 30<<20, 2<<20
			case "updates-verify":
				u.State, u.NetworkPhase = "verifying", "verifying"
			case "updates-error":
				u.State, u.ErrorCode, u.Error = "failed", "proxy", "代理连接或认证失败，请检查地址、账号和密码。"
			case "updates-notes":
				u.Notes = "- 重新整理应用设置。\n- 更新进度和操作集中显示。"
			case "updates-blocked", "updates-detail", "updates-retry":
				u.State, u.RolledBack, u.Error = "blocked", true, "此版本曾启动失败，已停止自动尝试。确认后才能再次下载重试。"
				u.Details = "上一次启动未能完成，已恢复原版本。"
			}
			actions.state.Update = u
		}
		if strings.HasPrefix(screen.name, "schedule-") {
			actions.state.Settings.ScheduleEnabled = true
			actions.state.Settings.IntervalHours = 168
			if screen.name == "schedule-narrow" {
				actions.state.Settings.TextSize = "comfortable"
				actions.state.Settings.ScheduleMode = "daily"
				actions.state.Settings.DailyHour, actions.state.Settings.DailyMinute = 23, 59
			}
			actions.state.NextRun, actions.state.LastPlanResult = "下次检查 11-16 23:59", "unchanged"
		}
		if screen.page == "desktop" {
			actions.state.Settings.DesktopSwitch = true
			actions.state.Settings.DesktopSwitchHint = true
			actions.state.DesktopSwitchLoop = screen.name != "desktop-narrow"
			if screen.name == "desktop-narrow" {
				actions.state.Settings.TextSize = "comfortable"
			}
		}
		// 预览图补齐几条只读合成数据，展示列表密度；测试夹具不接触用户真实 PATH。
		actions.state.Snapshots = append(actions.state.Snapshots,
			app.Snapshot{ID: "snapshot-2", CreatedAt: "2026-11-14 09:30", Source: "automatic", Summary: "用户 1 项 · 系统 1 项",
				User:   app.Scope{Exists: true, Type: "REG_EXPAND_SZ", Text: "C:\\Saved", Entries: []app.Entry{{Index: 1, Text: "C:\\Saved"}}},
				System: app.Scope{Exists: true, Type: "REG_SZ", Text: "C:\\Windows", Entries: []app.Entry{{Index: 1, Text: "C:\\Windows"}}}},
			app.Snapshot{ID: "snapshot-3", CreatedAt: "2026-11-13 18:20", Source: "before-restore", Summary: "用户 3 项 · 系统 1 项",
				User: actions.state.User, System: actions.state.System},
		)
		scrolled := strings.HasSuffix(screen.name, "-scrolled")
		if scrolled && screen.tab == 0 {
			for index := 4; index <= 24; index++ {
				actions.state.User.Entries = append(actions.state.User.Entries, app.Entry{Index: index, Text: fmt.Sprintf(`C:\Program Files\ToolNest\bin%02d`, index)})
			}
		}
		if scrolled && screen.tab == 1 {
			for day := 11; day > 0; day-- {
				snapshot := actions.state.Snapshots[0]
				snapshot.CreatedAt = fmt.Sprintf("2026-11-%02d 12:00", day)
				snapshot.ID = fmt.Sprintf("snapshot-day-%02d", day)
				actions.state.Snapshots = append(actions.state.Snapshots, snapshot)
			}
		}
		actions.state.Records = []app.Record{
			{At: "2026-11-15 08:42", Operation: "手动备份", Outcome: "success", Message: "快照已保存"},
			{At: "2026-11-14 09:30", Operation: "自动备份", Outcome: "success", Message: "已自动保存快照"},
			{At: "2026-11-13 18:20", Operation: "恢复 PATH", Outcome: "success", Message: "用户 PATH 已恢复"},
		}
		// 快照详情底部的执行记录必须有关联 ID，才能作为真实信息而不是夹具占位文案出现。
		actions.state.Records[1].SnapshotID = "snapshot-2"
		if screen.tab == 3 {
			actions.state.Records = []app.Record{
				{At: "2026-11-15 08:42", Operation: "手动备份", Trigger: "manual", Outcome: "success", Message: "快照已保存"},
				{At: "2026-11-14 09:30", Operation: "自动备份", Trigger: "schedule", Outcome: "skipped", Message: "环境无变化，未创建新快照"},
				{At: "2026-11-13 18:20", Operation: "恢复 PATH", Trigger: "manual", Outcome: "partial", Message: "系统 PATH 写入失败"},
				{At: "2026-11-12 12:00", Operation: "删除快照", Trigger: "manual", Outcome: "failed", Message: "快照文件被占用"},
				{At: "2026-11-11 16:08", Operation: "自动备份", Trigger: "automatic", Outcome: "unchanged"},
			}
			if screen.name == "records-detail" {
				actions.state.Settings.TextSize = "comfortable"
				actions.state.Records[2].Result = longRestoreResult()
			}
			if scrolled {
				actions.state.Settings.TextSize = "comfortable"
				for i := 0; i < 2; i++ {
					actions.state.Records = append(actions.state.Records, actions.state.Records...)
				}
			}
		}
		// 分别检查错误提示、正常结果卡和托盘不可用时的紧凑回执。
		if screen.name == "home-error" {
			actions.state.Error = "读取 PATH 失败：注册表不可访问"
		}
		if strings.HasPrefix(screen.name, "home-result-tray") {
			actions.state.Settings.TextSize = "comfortable"
			actions.state.Error = "系统托盘暂不可用"
		}
		if screen.name == "home-result-tray-update" {
			actions.state.Update = app.Update{State: "ready", Available: "0.1.8"}
		}
		if strings.HasPrefix(screen.name, "home-result") {
			actions.state.Result = app.OperationResult{ID: "result-1", Operation: "创建快照", Outcome: "success", Title: "快照已保存", Message: "已创建快照 snapshot-2", SnapshotID: "snapshot-2"}
		}
		// 三页交付截图展示安静的常态；操作反馈仅在状态栏提供入口，不在预览夹具里预置回执。
		controller := New(actions)
		controller.page, controller.tab, controller.settingsSection = screen.page, screen.tab, screen.settings
		if screen.name == "restore-narrow" {
			actions.state.Settings.TextSize = "comfortable"
			longRestorePreview(controller)
		}
		if screen.name == "snapshots-selected" {
			controller.snapshotID = "snapshot-2"
		}
		if screen.name == "snapshots-no-match" {
			controller.snapshotQuery = "snapshot-404"
		}
		if screen.name == "snapshots-select" {
			controller.multiSelect, controller.checked["snapshot-2"] = true, true
		}
		if strings.HasPrefix(screen.name, "snapshot-comparison") {
			controller.snapshotDetailOpen = true
			if screen.width == 620 {
				actions.state.Settings.TextSize = "comfortable"
			}
			controller.snapshotTab = 2
		}
		if screen.settings == 2 {
			controller.synchronize()
			controller.draft.ProxyMode, controller.draft.ProxyURL = "custom", "http://127.0.0.1:7890"
		}
		// 预览按系统默认显示真实玻璃；减少透明度回退由材质像素回归覆盖。
		// 深色预览从第一帧就以深色启动，避免截到浅深切换时的起始帧。
		tester := native.NewTesterWith(controller.render, screen.width, screen.height,
			native.TesterOptions{Dark: screen.dark, Preferences: native.Preferences{TextScale: 1}})
		trigger := map[string]string{
			"updates-detail": "更新错误详情", "updates-notes": "版本说明", "updates-restart": "重启更新…",
			"updates-retry":  "重新尝试此版本…",
			"records-detail": "查看记录 2026-11-13 18:20 恢复 PATH",
		}[screen.name]
		if trigger != "" {
			if err := tester.Click(trigger); err != nil {
				t.Fatalf("%s: %v", screen.name, err)
			}
			tester.Advance(600 * time.Millisecond)
		}
		if scrolled {
			tester.Scroll(500, 320, 0, 140)
			tester.Frame()
			if controller.pageScroll().Y < toolbarScrollSpan {
				t.Fatalf("%s 未滚到工具栏收窄位置", screen.name)
			}
		}
		if scrolled && screen.tab == 3 {
			search, ok := tester.Find("搜索执行记录")
			header, found := tester.Find("说明")
			if !ok || !found || search.Y != controller.pinTop() || header.Y < search.Y+search.H {
				t.Fatalf("活动记录滚动时未固定搜索框和表头：%v, %v", search, header)
			}
		}
		filename := filepath.Join(directory, screen.name+".png")
		file, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		encodeErr := png.Encode(file, tester.Image())
		closeErr := file.Close()
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		t.Log(filename)
	}
}

// 即使 Windows 不提供系统材质或关闭透明效果，应用完整合成的像素也不能出现透明黑洞。
func TestSystemMaterialFallbackKeepsOpaqueSurfaces(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		vibrancy    bool
		preferences native.Preferences
	}{
		{"no-system-material", false, native.Preferences{}},
		{"reduce-transparency", true, native.Preferences{ReduceTransparency: true}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			controller := New(fixture())
			tester := native.NewTesterWith(controller.render, 1180, 780,
				native.TesterOptions{Preferences: scenario.preferences})
			tester.SetVibrancy(scenario.vibrancy)
			if !tester.HasText("备份状态") || !tester.HasText("当前 PATH") {
				t.Fatal("opaque fallback lost the home page content")
			}
			image := tester.Image()
			for _, point := range []struct {
				name string
				x, y int
			}{
				{"sidebar", 100, 300}, {"topbar", 400, 20}, {"content", 600, 400},
			} {
				_, _, _, alpha := image.At(point.x, point.y).RGBA()
				if alpha < 0xff00 {
					t.Fatalf("%s fallback left %s transparent", scenario.name, point.name)
				}
			}
		})
	}
}

func TestSettingsCategoriesPreserveDraftAndKeepSaveVisible(t *testing.T) {
	for _, width := range []int{620, 900, 1180} {
		for _, dark := range []bool{false, true} {
			controller := New(fixture())
			controller.ShowSettings()
			tester := native.NewTester(controller.render, width, 780)
			tester.SetDark(dark)
			if err := tester.Click("高级"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("配置代理"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("自定义"); err != nil {
				t.Fatal(err)
			}
			address, exists := tester.AccessByRole(native.RoleTextField, "代理地址")
			if !exists || address.Disabled {
				t.Fatal("custom proxy address is not editable")
			}
			tester.ClickAt(address.Bounds.X+address.Bounds.W/2, address.Bounds.Y+address.Bounds.H/2)
			tester.Type("http://127.0.0.1:7890")
			tester.SetSize(width, 520)
			for _, label := range []string{"返回高级设置", "管理存储", "关于与更新", "应用设置", "高级", "配置代理"} {
				if err := tester.Click(label); err != nil {
					t.Fatalf("width %d category %s: %v", width, label, err)
				}
				for _, action := range []string{"保存设置", "取消修改"} {
					bounds, exists := tester.Find(action)
					if !exists || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(width)+0.5 || bounds.Y+bounds.H > 520.5 {
						t.Fatalf("width %d dark %v action %s not visible: %#v", width, dark, action, bounds)
					}
				}
			}
			if controller.draft.ProxyURL != "http://127.0.0.1:7890" || controller.view.Settings.ProxyMode != "system" {
				t.Fatalf("width %d draft mode %q address %q persisted mode %q", width, controller.draft.ProxyMode, controller.draft.ProxyURL, controller.view.Settings.ProxyMode)
			}
		}
	}
}

func TestUpdateActionsFollowPreparationAndStillRequireConfirmation(t *testing.T) {
	for _, scenario := range []struct {
		state, available  string
		download, restart bool
	}{
		{"unchecked", "", false, false},
		{"available", "0.1.1", true, false},
		{"downloading", "0.1.1", false, false},
		{"verifying", "0.1.1", false, false},
		{"ready", "0.1.1", false, true},
		{"waiting-safe-switch", "0.1.1", false, true},
		{"applying", "0.1.1", false, false},
		{"pending-startup-confirmation", "0.1.1", false, false},
	} {
		actions := fixture()
		actions.state.Update = app.Update{State: scenario.state, Available: scenario.available}
		controller := New(actions)
		controller.ShowUpdates()
		tester := native.NewTester(controller.render, 1180, 780)
		_, download := tester.AccessByRole(native.RoleButton, "下载更新")
		_, restart := tester.AccessByRole(native.RoleButton, "重启更新…")
		if download != scenario.download || restart != scenario.restart {
			t.Fatalf("update %s exposes the wrong operation", scenario.state)
		}
		if scenario.restart {
			if err := tester.Click("重启更新…"); err != nil {
				t.Fatal(err)
			}
			if controller.modal != "restart" || !controller.modalOpen {
				t.Fatal("restart action bypassed confirmation")
			}
		}
	}
}
