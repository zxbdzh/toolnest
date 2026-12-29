// Package ui 实现 ToolNest 的 MyGo 原生界面，系统操作仅通过 app.Actions 提交。
package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

// Controller 的状态归 UI 线程所有；New 不启动窗口、托盘或后台业务服务。
type Controller struct {
	actions          app.Actions
	window           windowControls
	view             app.View
	events           chan func()
	pending          string
	localError       string
	page             string
	settingsSection  int
	tab              int
	pathScope        int
	split            float32
	snapshotSplit    float32
	panes            [2]pathPane
	pathLists        [2]native.ListState
	snapshotPanes    [2]pathPane
	snapshotLists    [2]native.ListState
	snapshotQuery    string
	snapshotList     native.ListState
	snapshotSelected int
	snapshotID       string
	snapshotTab      int
	// multiSelect 为真时快照行出现复选框；changesMode 0 是只看差异，1 是全部。
	multiSelect        bool
	changesMode        int
	snapshotDetailOpen bool
	checked            map[string]bool
	recordQuery        string
	recordList         native.ListState
	draft              app.Settings
	base               app.Settings
	initialized        bool
	submitted          *app.Settings
	submittedSchedule  bool
	submittedRevision  uint64
	modal              string
	modalOpen          bool
	modalError         string
	bubbleOpen         bool      // 信息气泡是否打开
	bubbleSite         string    // 打开气泡的触发点
	progressShown      float32   // 进度条当前显示值
	progressAt         time.Time // 进度条上一次推进的时间
	preview            app.Preview
	previewReady       bool
	previewGeneration  uint64
	restoreUser        bool
	restoreSystem      bool
	deleteIDs          []string
	moveTarget         string
	legacyID           string
	rememberClose      bool
	closeChoice        string
	onboarding         app.Settings
	onboardingShown    bool
	textTitle          string
	textDetail         string
	dismissedUpdate    string
	initialBackup      bool
	dismissedResult    string
	resultShown        app.OperationResult
	systemDark         bool
	pageScrolls        map[string]*native.ScrollState
	tableWidths        map[string]*float32
	input              inputPanel
	browserKey         string
	browserBase        string
}

// New 创建可嵌入主代理窗口的界面。actions.View 必须提供线程安全的只读副本。
func New(actions app.Actions) *Controller {
	return &Controller{
		actions: actions, events: make(chan func(), 16), page: "home",
		pageScrolls: make(map[string]*native.ScrollState),
		split:       50, snapshotSplit: 34, snapshotSelected: -1,
		panes:         [2]pathPane{{selected: -1}, {selected: -1}},
		snapshotPanes: [2]pathPane{{selected: -1}, {selected: -1}},
		checked:       make(map[string]bool), closeChoice: "tray", initialBackup: true,
	}
}

// tableWidth 返回某张表格所在分栏的宽度记录：上一帧量到的值让宽窗下的表格铺满分栏。
func (controller *Controller) tableWidth(key string) *float32 {
	if controller.tableWidths == nil {
		controller.tableWidths = make(map[string]*float32)
	}
	width, ok := controller.tableWidths[key]
	if !ok {
		width = new(float32)
		controller.tableWidths[key] = width
	}
	return width
}

// Content 返回纯 Go 绘制内容，不创建 WebView，不接管主程序的服务生命周期。
func (controller *Controller) Content() *native.Content { return native.View(controller.render) }

// WindowOptions 让主入口和独立 UI 共用窗口外观，避免出现两层标题栏。
func (controller *Controller) WindowOptions(title string) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: title, Width: 1180, Height: 780, MinWidth: 620, MinHeight: 520,
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true,
		Vibrancy: mygo.VibrancyAcrylic, Content: controller.Content(),
	}
}

// AttachWindow 接入关闭确认。主代理仍负责实现 RequestClose、托盘与安全退出。
func (controller *Controller) AttachWindow(window *mygo.Window) func() {
	controller.window = window
	return window.OnClose(func(event *mygo.CloseEvent) {
		event.PreventDefault()
		controller.RequestClose()
		window.Invalidate()
	})
}

// ShowSettings 应由主线程调用，例如托盘中的“打开设置”。
func (controller *Controller) ShowSettings() {
	controller.page, controller.settingsSection = "settings", 1
}

func (controller *Controller) ShowUpdates() {
	controller.page = "updates"
}

// RequestClose 应由主线程调用；取消弹窗不会提交记住选择。
func (controller *Controller) RequestClose() {
	controller.view = controller.actions.View()
	behavior := controller.view.Settings.CloseBehavior
	if behavior == "exit" || behavior == "quit" || (behavior == "tray" && controller.view.TrayAvailable) {
		controller.actions.RequestClose(behavior, false)
		return
	}
	controller.rememberClose = false
	controller.closeChoice = "tray"
	if !controller.view.TrayAvailable {
		controller.closeChoice = "exit"
	}
	controller.openModal("close")
}

// Run 供没有自行创建 MyGo 窗口的入口使用；已管理窗口的主程序使用 New/Content/AttachWindow。
func Run(actions app.Actions) error {
	if actions == nil {
		return fmt.Errorf("ToolNest UI: actions 不能为空")
	}
	controller := New(actions)
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(controller.WindowOptions("ToolNest"))
		controller.AttachWindow(window)
	})
	return mygo.App.Run()
}

func (controller *Controller) busy() bool {
	return controller.pending != "" || controller.view.Busy != ""
}

func (controller *Controller) launch(name string, action func()) {
	if controller.busy() {
		return
	}
	controller.launchBackground(name, action)
}

func (controller *Controller) launchBackground(name string, action func()) {
	if controller.pending != "" {
		return
	}
	controller.pending, controller.localError = name, ""
	// 不把系统对话框、预览读取或业务调用放进绘制栈；后台只投递结果，不改 UI 状态。
	go func() {
		action()
		controller.events <- func() { controller.pending = "" }
	}()
}

func (controller *Controller) synchronize() {
	for {
		select {
		case apply := <-controller.events:
			apply()
		default:
			goto drained
		}
	}
drained:
	controller.view = controller.actions.View()
	if !controller.initialized {
		controller.draft, controller.base = controller.view.Settings, controller.view.Settings
		controller.initialized = true
	}
	controller.draft.SnapshotDir, controller.base.SnapshotDir = controller.view.Settings.SnapshotDir, controller.view.Settings.SnapshotDir
	controller.draft.OnboardingDone, controller.base.OnboardingDone = controller.view.Settings.OnboardingDone, controller.view.Settings.OnboardingDone

	// 桌面切换开关立即生效，不属于设置草稿；已保存的值就是唯一状态。
	controller.draft.DesktopSwitch, controller.base.DesktopSwitch = controller.view.Settings.DesktopSwitch, controller.view.Settings.DesktopSwitch

	controller.draft.DesktopSwitchHint, controller.base.DesktopSwitchHint = controller.view.Settings.DesktopSwitchHint, controller.view.Settings.DesktopSwitchHint
	controller.draft.Browser, controller.base.Browser = controller.view.Settings.Browser, controller.view.Settings.Browser
	if key := controller.view.Settings.Browser.Hotkey; key != controller.browserBase {
		controller.browserKey, controller.browserBase = key, key
	}
	// 轮询不能冲掉未保存的草稿；仅无本地编辑或服务确认保存后才同步。
	// 保存回执必须来自新的成功修订；托盘等无关错误不能挡住回执，密码保存失败也不能被误认成功。
	if controller.submitted != nil && controller.pending == "" && controller.view.Busy == "" && controller.view.SettingsRevision > controller.submittedRevision && controller.view.Settings == persistedSettings(*controller.submitted) {
		if controller.submittedSchedule {
			copySchedule(&controller.draft, controller.view.Settings)
		} else if controller.draft == *controller.submitted {
			controller.draft = controller.view.Settings
		}
		controller.base = controller.view.Settings
		controller.submitted = nil
	}
	if controller.draft == controller.base && controller.submitted == nil {
		controller.draft, controller.base = controller.view.Settings, controller.view.Settings
	}
	if !controller.view.Settings.OnboardingDone && !controller.onboardingShown && controller.modal == "" {
		controller.onboardingShown = true
		controller.onboarding = controller.view.Settings
		controller.openModal("onboarding")
	}
}

func (controller *Controller) render(context *native.Context) {
	ensureMisans()
	controller.synchronize()
	controller.syncInputPanel()
	controller.shortcuts(context)
	context.After(250 * time.Millisecond)
	controller.systemDark = context.Theme().Dark
	context.SetTheme(controller.renderTheme())
	width, _ := context.Size()
	contentWidth := width - sidebarWidth(width)
	// 根背景由应用完整绘制，内部磨砂不再依赖系统是否允许透明窗口。
	ambientBackdrop(context)
	// 侧栏玻璃卡与工具栏胶囊悬浮在同一环境底上；正文直接放在窗口底上，不再盖整块工作面。
	native.Row(context.Key("shell")).Fill().Gap(0).AlignItems(native.Stretch).Children(func() {
		controller.sidebar(context, width)
		native.Column(context.Key("workspace")).Grow(1).MinWidth(0).MinHeight(0).Gap(0).Children(func() {
			controller.feedback(context)
			// 正文是整页滚动容器：内容滚到胶囊下面穿过，固定元素停在胶囊下沿。
			scroll, inset := controller.pageScroll(), contentInset(contentWidth)
			native.Scroll(context.Key("page-scroll-" + controller.scrollKey())).Grow(1).MinHeight(0).TrackScroll(scroll).Children(func() {
				native.Column(context.Key(controller.page)).FillWidth().Padding(controller.contentTop(), inset, contentBottom, inset).Gap(6).Children(func() {
					switch controller.page {
					case "home":
						controller.homePage(context)
					case "settings":
						controller.settingsPage(context)
					case "updates":
						controller.updatesPage(context)
					case "desktop":
						controller.desktopPage(context)
					case "browser":
						controller.browserPage(context)
					case "ime":
						controller.inputPage(context)
					default:
						switch controller.tab {
						case 0:
							controller.currentPage(context)
						case 1:
							controller.snapshotsPage(context, contentWidth)
						case 2:
							controller.schedulePage(context)
						case 3:
							controller.records(context, contentWidth-2*inset)
						}
					}
				})
			})
			controller.topbar(context, contentWidth, scroll.Y)
			controller.footer(context)
		})
	})
	controller.dialogs(context)
}

// scrollKey 按页面和页签分别记住滚动位置，切换时各回各的位置。
func (controller *Controller) scrollKey() string {
	switch controller.page {
	case "path":
		return fmt.Sprintf("path-%d", controller.tab)
	case "settings":
		// 分类编号先归一：键在首帧和次帧必须一致，否则滚动容器换节点会连同子元素的点击一起丢掉。
		controller.settingsSection = normalizeSettingsSection(controller.settingsSection)
		return fmt.Sprintf("settings-%d", controller.settingsSection)
	default:
		return controller.page
	}
}

func (controller *Controller) pageScroll() *native.ScrollState {
	key := controller.scrollKey()
	state := controller.pageScrolls[key]
	if state == nil {
		state = &native.ScrollState{}
		controller.pageScrolls[key] = state
	}
	return state
}

// pinTop 是固定元素距滚动容器顶边的距离：没有反馈条时让出工具栏胶囊。
func (controller *Controller) pinTop() float32 {
	if controller.feedbackKind() != "" {
		return 0
	}
	return toolbarMargin + toolbarHeight(controller.pageScroll().Y)
}

// contentTop 是正文起点的留白：反馈条已在胶囊下方占位，否则让出胶囊本身的高度。
func (controller *Controller) contentTop() float32 {
	if controller.feedbackKind() != "" {
		return 12
	}
	return toolbarMargin + toolbarRest + 12
}

// renderTheme 从当前视图生成主题；独立成函数便于字号档位回归直接断言。
func (controller *Controller) renderTheme() *native.Theme {
	// 显式浅色/深色优先；跟随系统时沿用绘制上下文的明暗。
	source := native.LightTheme()
	if controller.systemDark {
		source = native.DarkTheme()
	}
	if controller.view.Settings.Theme == "light" {
		source = native.LightTheme()
	} else if controller.view.Settings.Theme == "dark" {
		source = native.DarkTheme()
	}
	theme := refinedTheme(source, controller.view.Settings)
	return &theme
}

// pageTitle 是胶囊左侧的页面标题。
func (controller *Controller) pageTitle() string {
	switch controller.page {
	case "settings":
		return "应用设置"
	case "updates":
		return "关于与更新"
	case "home":
		return "概览"
	case "desktop":
		return "桌面切换"
	case "browser":
		return "浏览器显隐"
	case "ime":
		return "输入法同步"
	}
	return []string{"PATH 保护", "快照", "自动备份", "活动记录"}[min(max(controller.tab, 0), 3)]
}

func (controller *Controller) topbar(context *native.Context, width, scrollY float32) {
	theme := context.Theme()
	height := toolbarHeight(scrollY)
	if scrollY > 0 && controller.feedbackKind() == "" {
		// 先淡化滚过标题和胶囊圆角的正文，再画玻璃。反馈条占位时正文不会经过顶栏。
		alpha := min(scrollY/toolbarScrollSpan, 1) * 0.93
		if context.Preferences().ReduceTransparency {
			alpha = 1
		}
		native.Box(context.Key("toolbar-backdrop")).Absolute().Top(0).Left(toolbarMargin).Right(toolbarMargin).
			Height(toolbarMargin + height).PassThrough().Background(theme.Background.Alpha(alpha))
	}
	// 工具栏是悬浮玻璃胶囊：左侧页面标题，右侧该页主操作和窗口按钮，随页面滚动收窄。
	bar := glassSurface(native.Row(context.Key("topbar")).Absolute().Left(toolbarMargin).Top(toolbarMargin).Right(toolbarMargin).
		Height(height).Padding((height-controlHeight)/2, contentInset(width)).Gap(8).AlignItems(native.Center).DragWindow(), height/2)
	bar.Children(func() {
		native.Text(context, controller.pageTitle()).FontSize(pageTitleSize(context)).FontWeight(600).Grow(1).MinWidth(0).SingleLine().TextColor(theme.Text)
		refresh, backup := "刷新 PATH", "立即备份"
		if width < 580 {
			refresh, backup = "刷新", "备份"
		}
		// 每页一个主操作：PATH 保护是刷新，概览和快照是备份；其余页面只有窗口按钮。
		if controller.page == "home" || controller.page == "path" && controller.tab < 2 {
			refreshKind, backupKind := buttonQuiet, buttonPrimary
			if controller.page == "path" && controller.tab == 0 {
				refreshKind, backupKind = buttonPrimary, buttonQuiet
			}
			if controlButton(context, refreshKind, refresh, controlOptions{key: "refresh", label: "刷新 PATH", icon: refreshIcon, disabled: controller.busy()}).Clicked() {
				controller.launch("读取 PATH", controller.actions.Refresh)
			}
			if controlButton(context, backupKind, backup, controlOptions{key: "backup", label: "立即备份", icon: backupIcon, disabled: controller.busy()}).Clicked() {
				controller.launch("创建快照", controller.actions.Backup)
			}
		}
		controller.captionButtons(context)
	})
}

// 同时只展开一条反馈；被覆盖的结果与更新保留底栏入口，不挤占主工作区。
func (controller *Controller) feedbackKind() string {
	switch {
	case controller.view.PendingExit != "":
		return "exit"
	case controller.localError != "" || len(controller.view.Problems) > 0 || controller.view.Error != "":
		return "error"
	case controller.updateMessage() != "" && controller.page != "updates":
		return "update"
	default:
		return ""
	}
}

func (controller *Controller) feedback(context *native.Context) {
	switch controller.feedbackKind() {
	case "exit":
		controller.exitNotice(context)
	case "error":
		controller.statusbar(context)
	case "update":
		controller.updateNotice(context)
	}
}

// footer 是浮在正文下沿的玻璃底栏：有操作结果时是结果卡，否则只在有状态时出现一条细栏。
func (controller *Controller) footer(context *native.Context) {
	result := controller.view.Result
	present := result.ID != "" && result.ID != controller.dismissedResult
	// 结果卡只在没有错误、忙碌和新状态时展开；否则退回细栏，结果入口仍在。
	if present && controller.feedbackKind() != "error" && controller.statusText() == "" {
		controller.resultCard(context, result)
		return
	}
	controller.statusFooter(context, present)
}

// resultCard 是操作完成后的结果卡：对勾、标题和时间、范围统计，右侧是查看快照、结果详情和收起。
func (controller *Controller) resultCard(context *native.Context, result app.OperationResult) {
	theme := context.Theme()
	width, _ := context.Size()
	success := result.Outcome == "success"
	tint := theme.Accent
	if !success {
		tint = theme.Danger
	}
	glassSurface(native.Row(context.Key("footer")).FillWidth().MinHeight(60).
		Margin(0, 12, 12, 0).Padding(10, contentInset(width-sidebarWidth(width))).Gap(12).AlignItems(native.Center).Wrap(), 20).Children(func() {
		native.Row(context).Width(30).Height(30).Radius(15).AlignItems(native.Center).Justify(native.Center).Background(tint).Children(func() {
			if success {
				native.Icon(context, checkIcon).Width(16).Height(16).TextColor(theme.AccentText)
			} else {
				native.Text(context, "!").FontWeight(600).TextColor(theme.AccentText)
			}
		})
		native.Column(context).Grow(1).MinWidth(0).Gap(2).Children(func() {
			native.Row(context).Gap(8).AlignItems(native.Center).Children(func() {
				swapText(context, "footer-result", result.Title).FontSize(controlTextSize(context)).FontWeight(500).SingleLine().Role(native.RoleStatus).Tooltip(result.Message)
				if at := controller.resultTime(result); at != "" {
					native.Text(context, at).FontSize(detailSize(context)).TextColor(theme.TextMuted).SingleLine()
				}
			})
			native.Row(context).Gap(16).Children(func() {
				for _, stat := range controller.resultStats(result) {
					native.Text(context, stat).FontSize(detailSize(context)).TextColor(theme.TextMuted).SingleLine()
				}
			})
		})
		controller.resultActions(context, result)
	})
}

// resultTime 取这次操作完成的时间：优先用执行记录，其次用快照的创建时间。
func (controller *Controller) resultTime(result app.OperationResult) string {
	for _, record := range controller.view.Records {
		if record.Result != nil && record.Result.ID == result.ID {
			return clockTime(record.FinishedAt)
		}
	}
	for _, snapshot := range controller.view.Snapshots {
		if snapshot.ID == result.SnapshotID {
			return clockTime(snapshot.CreatedAt)
		}
	}
	return ""
}

// resultStats 是结果卡第二行的范围统计：恢复给各范围的实际结果，备份给两项的条目数。
func (controller *Controller) resultStats(result app.OperationResult) []string {
	var stats []string
	for _, scope := range result.Scopes {
		stats = append(stats, scope.Name+" "+scope.Status)
	}
	if len(stats) == 0 && result.SnapshotID != "" {
		for _, snapshot := range controller.view.Snapshots {
			if snapshot.ID == result.SnapshotID {
				stats = append(stats, fmt.Sprintf("用户 PATH %d 项", len(snapshot.User.Entries)), fmt.Sprintf("系统 PATH %d 项", len(snapshot.System.Entries)))
			}
		}
	}
	if len(stats) == 0 && result.Message != "" {
		stats = append(stats, result.Message)
	}
	return stats
}

// resultActions 是结果入口：查看本次快照、结果详情和收起；结果卡和细栏共用。
func (controller *Controller) resultActions(context *native.Context, result app.OperationResult) {
	if result.SnapshotID != "" && result.Outcome == "success" {
		label := "查看本次快照"
		if result.Operation == "恢复 PATH" {
			label = "查看恢复结果"
		}
		snapshotButton := secondaryButton(context, label, controlOptions{key: "footer-result-snapshot", icon: archiveIcon})
		clicked := snapshotButton.Clicked()
		if clicked && result.Operation != "恢复 PATH" {
			controller.openSnapshot(result.SnapshotID)
		}
		controller.infoBubble(context, snapshotButton, "footer-result-snapshot", clicked && result.Operation == "恢复 PATH", func() {
			controller.resultShown = result
			controller.openModal("operation-result")
		})
	}
	resultDetail := quietButton(context, "结果详情", controlOptions{icon: eyeIcon})
	controller.infoBubble(context, resultDetail, "footer-result", resultDetail.Clicked(), func() {
		controller.resultShown = result
		controller.openModal("operation-result")
	})
	if quietButton(context, "收起", controlOptions{label: "收起操作结果"}).Clicked() {
		controller.dismissedResult = result.ID
	}
}

// statusText 是细栏左侧的状态文字：忙碌优先，其次是业务状态；与结果回执重复的只留结果。
func (controller *Controller) statusText() string {
	status := controller.view.Busy
	if controller.pending != "" {
		status = controller.pending
	}
	if status != "" || controller.view.Status == "就绪" {
		return status
	}
	status = controller.view.Status
	previous := controller.view.Result
	if previous.ID != "" && (status == previous.Title || status == previous.Message || previous.Operation != "" && strings.HasPrefix(status, previous.Operation)) {
		return ""
	}
	return status
}

// statusFooter 没有结果卡时的细栏，只在有状态、错误、更新或未保存设置时出现。
func (controller *Controller) statusFooter(context *native.Context, result bool) {
	kind := controller.feedbackKind()
	update := kind != "update" && controller.updateMessage() != "" && controller.page != "updates"
	err := controller.view.Error
	if controller.localError != "" {
		err = controller.localError
	}
	hiddenError := kind != "error" && (err != "" || len(controller.view.Problems) > 0)
	draft := controller.draft != controller.base && controller.page != "settings" && controller.page != "updates" && !(controller.page == "path" && controller.tab == 2)
	status := controller.statusText()
	// 托盘等提示使结果卡收窄时，仍要保留标题；新状态和待处理的数据问题优先。
	if result && status == "" && controller.localError == "" && len(controller.view.Problems) == 0 {
		status = controller.view.Result.Title
	}
	if status == "" && !update && !result && !hiddenError && !draft {
		return
	}
	width, _ := context.Size()
	glassSurface(native.Row(context.Key("footer")).FillWidth().MinHeight(36).
		Margin(0, 12, 12, 0).Padding(4, contentInset(width-sidebarWidth(width))).Gap(6).Wrap(), 20).Children(func() {
		if status != "" {
			// 窄窗同时有更新和结果入口时让按钮换行，别把回执挤到只剩省略号。
			swapText(context, "footer-status", status).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).SingleLine().Grow(1).MinWidth(6 * detailSize(context)).Role(native.RoleStatus)
		} else {
			native.Spacer(context)
		}
		if hiddenError {
			detail := quietButton(context, "错误详情", controlOptions{icon: shieldIcon, textColor: context.Theme().Warning})
			controller.infoBubble(context, detail, "footer-error", detail.Clicked(), func() {
				if len(controller.view.Problems) > 0 {
					problem := controller.view.Problems[0]
					err = problem.Title + "\n" + problem.Message + "\n" + problem.Details
				}
				controller.showText("错误详情", err)
			})
		}
		if result {
			controller.resultActions(context, controller.view.Result)
		}
		if update {
			if quietButton(context, "查看更新", controlOptions{icon: updateIcon}).Clicked() {
				controller.ShowUpdates()
			}
		}
		if draft {
			if quietButton(context, "设置未保存", controlOptions{}).Clicked() {
				controller.ShowSettings()
			}
		}
	})
}

func (controller *Controller) statusbar(context *native.Context) {
	if controller.localError == "" && len(controller.view.Problems) > 0 {
		problem := controller.view.Problems[0]
		noticePanel(context, "actionable-problem").Children(func() {
			native.Column(context).MinWidth(0).Gap(4).Children(func() {
				swapText(context, "problem-title", problem.Title).FontSize(controlTextSize(context)).FontWeight(600).Role(native.RoleAlert)
				swapText(context, "problem-message", problem.Message).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).SingleLine().Tooltip(problem.Message)
			})
			native.Row(context).Gap(8).Wrap().Children(func() {
				label := "重新读取"
				if problem.Action == "data" {
					label = "检查数据目录"
				}
				if secondaryButton(context, label, controlOptions{key: "problem-action", height: 34, disabled: controller.busy()}).Clicked() {
					if problem.Action == "data" {
						controller.page, controller.settingsSection = "settings", 3
					} else {
						controller.launch("重新读取", controller.actions.Refresh)
					}
				}
				reason := secondaryButton(context, "查看原因", controlOptions{key: "problem-detail", icon: eyeIcon, height: 34})
				controller.infoBubble(context, reason, "problem-detail", reason.Clicked(), func() {
					controller.showText(problem.Title, problem.Message+"\n\n"+problem.Details)
				})
			})
		})
		return
	}
	err := controller.view.Error
	if controller.localError != "" {
		err = controller.localError
	}
	if err != "" {
		noticePanel(context, "error").Row().Gap(8).Children(func() {
			native.Text(context, "!").FontWeight(600).TextColor(context.Theme().Warning).Width(12)
			swapText(context, "error-summary", errorSummary(err)).Role(native.RoleAlert).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).SingleLine().Grow(1).MinWidth(0)
			detail := secondaryButton(context, "错误详情", controlOptions{key: "error-detail", icon: eyeIcon, height: 32})
			controller.infoBubble(context, detail, "error-detail", detail.Clicked(), func() {
				controller.showText("错误详情", err)
			})
		})
	}
}

func (controller *Controller) openModal(kind string) {
	controller.modal, controller.modalError = kind, ""
	if infoModal(kind) {
		// 信息类走触发按钮旁的气泡，不占居中弹窗。
		controller.bubbleOpen = true
		return
	}
	controller.modalOpen, controller.bubbleOpen = true, false
}

func (controller *Controller) showText(title, text string) {
	controller.textTitle, controller.textDetail = title, text
	controller.openModal("text")
}

var pathIcon = func() *native.SVG {
	icon, _ := native.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3m6 0h4"/></svg>`))
	return icon
}()
