package ui

import (
	"fmt"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

// 概览只回答两件事：现在能否恢复（备份状态），以及当前 PATH 长什么样。
// 单列分组行，宽窗两侧留白；最近快照和最近活动留在各自的页面里。
func (controller *Controller) homePage(context *native.Context) {
	native.Column(context.Key("home-content")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(20).Children(func() {
		controller.homeProtection(context)
		controller.currentPathsPreview(context)
	})
}

func (controller *Controller) homeProtection(context *native.Context) {
	theme := context.Theme()
	count, recent := validSnapshotSummary(controller.view.Snapshots)
	native.Column(context.Key("home-status")).FillWidth().Gap(6).Children(func() {
		sectionHeader(context, "备份状态", nil, "", nil)
		groupBox(context, "home-status-rows").Dividers(1, theme.Border).Children(func() {
			summary := "还没有备份"
			if count > 0 {
				summary = fmt.Sprintf("%d 份 · 最近 %s", count, displayTime(recent.CreatedAt))
			}
			statusRow(context, "home-snapshots", "可用快照", summary, func() { controller.openSnapshot(recent.ID) })
			statusRow(context, "home-user", "用户 PATH", fmt.Sprintf("%d 项", len(controller.view.User.Entries)), func() {
				controller.pathScope = 0
				controller.page, controller.tab = "path", 0
			})
			statusRow(context, "home-system", "系统 PATH", fmt.Sprintf("%d 项", len(controller.view.System.Entries)), func() {
				controller.pathScope = 1
				controller.page, controller.tab = "path", 0
			})
			status, frequency := scheduleSummary(controller.view)
			if controller.view.Settings.ScheduleEnabled {
				status += " · " + frequency
			}
			statusRow(context, "home-schedule", "自动备份", status, func() { controller.page, controller.tab = "path", 2 })
		})
		if damaged := len(controller.view.Snapshots) - count; damaged > 0 {
			native.Text(context, fmt.Sprintf("%d 份快照无法读取，可在「快照」中查看原因。", damaged)).FontSize(detailSize(context)).TextColor(theme.Warning).Padding(0, 2)
		}
		if count == 0 {
			native.Text(context, "先保存当前 PATH，之后可在这里比较和恢复。").FontSize(detailSize(context)).TextColor(theme.TextMuted).Padding(0, 2)
		}
	})
}

func (controller *Controller) currentPathsPreview(context *native.Context) {
	theme := context.Theme()
	native.Column(context.Key("current-paths-preview")).FillWidth().MinWidth(0).Gap(6).Children(func() {
		sectionHeader(context, "当前 PATH", nil, "查看完整列表", func() { controller.page, controller.tab = "path", 0 })
		rows := groupBox(context, "current-path-rows").Dividers(1, theme.Border)
		shown := 0
		for _, scope := range []struct {
			label string
			value app.Scope
		}{{"用户", controller.view.User}, {"系统", controller.view.System}} {
			for _, entry := range scope.value.Entries {
				if shown >= 5 {
					break
				}
				shown++
				label, value := scope.label, entryText(entry)
				rows.Children(func() {
					native.Row(context).MinHeight(38).Gap(9).AlignItems(native.Center).Padding(6, 14).Children(func() {
						native.Textf(context, "%s %02d", label, entry.Index).FontSize(detailSize(context)).TextColor(theme.TextMuted).Width(52)
						native.Text(context, value).Font("Cascadia Mono").FontSize(controlTextSize(context)).SingleLine().Grow(1).MinWidth(0).Tooltip(value)
					})
				})
			}
		}
		if shown == 0 {
			rows.Children(func() {
				native.Text(context, "没有可显示的 PATH 条目").FontSize(controlTextSize(context)).TextColor(theme.TextMuted).Padding(12, 14)
			})
		}
	})
}

func sectionHeader(context *native.Context, title string, icon *native.SVG, action string, onClick func()) {
	native.Row(context).Height(32).Gap(8).Margin(0, 0, 2, 0).AlignItems(native.Center).Children(func() {
		if icon != nil {
			native.Icon(context, icon).Width(16).Height(16).TextColor(context.Theme().TextMuted)
		}
		native.Text(context, title).FontSize(sectionSize(context)).FontWeight(500).Grow(1).MinWidth(0)
		if action != "" {
			if compactAction(context, action, controlOptions{label: action, icon: chevronRightIcon}).Clicked() {
				onClick()
			}
		}
	})
}

// statusRow 是分组里的一行：左边名称、右边取值；有 onClick 时整行可点并带箭头。
func statusRow(context *native.Context, key, label, value string, onClick func()) {
	theme := context.Theme()
	valueText := func() {
		swapText(context, key+"-value", value).FontSize(controlTextSize(context)).TextColor(theme.TextMuted).SingleLine()
	}
	if onClick == nil {
		native.Row(context.Key(key)).FillWidth().MinHeight(44).Padding(8, 14).Gap(12).AlignItems(native.Center).Children(func() {
			native.Text(context, label).FontSize(controlTextSize(context)).Grow(1).SingleLine()
			valueText()
		})
		return
	}
	button := native.ButtonBase(context.Key(key)).Label(label+" "+value).FillWidth().MinHeight(44).Padding(8, 14).Gap(12).
		AlignItems(native.Center).FocusRing(false).Transition(colorTransition(context))
	if button.Hovered() {
		button.Background(theme.SurfaceHover)
	}
	if button.Pressed() {
		button.Background(theme.SurfacePressed)
	}
	button.Children(func() {
		native.Text(context, label).FontSize(controlTextSize(context)).Grow(1).SingleLine()
		valueText()
		native.Icon(context, chevronRightIcon).Width(14).Height(14).TextColor(theme.TextMuted)
	})
	if button.Clicked() {
		onClick()
	}
}

func validSnapshotSummary(snapshots []app.Snapshot) (int, app.Snapshot) {
	count := 0
	var latest app.Snapshot
	for _, snapshot := range snapshots {
		if snapshot.Error != "" {
			continue
		}
		count++
		if snapshot.CreatedAt > latest.CreatedAt {
			latest = snapshot
		}
	}
	return count, latest
}

func scheduleSummary(view app.View) (string, string) {
	if !view.Settings.ScheduleEnabled {
		return "尚未开启", "可按需开启，环境有变化时自动保存"
	}
	frequency := fmt.Sprintf("每 %d 小时 · 仅变化时保存", view.Settings.IntervalHours)
	if view.Settings.ScheduleMode == "daily" {
		frequency = fmt.Sprintf("每天 %02d:%02d · 本地时间", view.Settings.DailyHour, view.Settings.DailyMinute)
	}
	if view.NextRun == "" {
		return "等待安排", frequency
	}
	return view.NextRun, frequency
}

var clockIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>`))
var arrowIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14m-6-6 6 6-6 6"/></svg>`))
