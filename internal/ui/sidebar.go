package ui

import (
	"time"

	native "github.com/egoist/mygo/ui"
)

func sidebarWidth(width float32) float32 {
	if width < 900 {
		return 160
	}
	return 208
}

// navEntry 是侧栏的一个入口：page 是页面，tab 是 PATH 工具内的页签。
type navEntry struct {
	label, page string
	tab         int
	icon        *native.SVG
}

const navItemHeight = float32(34)

func (controller *Controller) sidebar(context *native.Context, width float32) {
	theme := context.Theme()
	// 一块只包实际入口的玻璃卡：按工具分组，选中底在分组之间连续滑移。
	card := glassSurface(native.Column(context.Key("sidebar")).Width(sidebarWidth(width)-24).
		Margin(12).Gap(2).Padding(8).AlignSelf(native.Start), 22)
	// 最小高度下收紧分组间距，保留全部导航按钮的点击高度。
	_, height := context.Size()
	compact := height < 570
	if compact {
		card.Gap(0)
	}
	card.Children(func() {
		native.Row(context).Height(40).Gap(9).Padding(0, 8).Margin(0, 0, 6, 0).DragWindow().Children(func() {
			native.Row(context).Width(28).Height(28).Radius(8).AlignItems(native.Center).Justify(native.Center).
				Background(theme.Accent).Children(func() {
				native.Icon(context, nestIcon).Width(17).Height(17).TextColor(theme.AccentText)
			})
			native.Text(context, "ToolNest").FontSize(pageTitleSize(context)).FontWeight(600)
		})
		if controller.view.Isolated {
			native.Text(context, "隔离测试 · 合成数据").FontSize(detailSize(context)).TextColor(theme.Warning).Padding(0, 8, 2, 8).SingleLine()
		}
		var items []native.Element
		active := -1
		add := func(item navEntry) {
			selected := controller.page == item.page && (item.page != "path" || controller.tab == item.tab)
			button := navigationItem(context, item.label, item.icon, selected)
			items = append(items, button)
			if selected {
				active = len(items) - 1
			}
			if button.Clicked() {
				controller.page, controller.tab = item.page, item.tab
			}
		}
		sectionLabel(context, "PATH 工具")
		for _, item := range []navEntry{
			{"概览", "home", 0, homeIcon},
			{"PATH 保护", "path", 0, shieldIcon},
			{"快照", "path", 1, archiveIcon},
			{"自动备份", "path", 2, backupIcon},
			{"活动记录", "path", 3, recordsIcon},
		} {
			add(item)
		}
		sectionLabel(context, "桌面工具")
		add(navEntry{"桌面切换", "desktop", 0, desktopIcon})
		add(navEntry{"输入法同步", "ime", 0, imeIcon})
		add(navEntry{"浏览器显隐", "browser", 0, browserIcon})
		native.Row(context).Height(1).Margin(6, 8).Background(theme.Border)
		settings := navigationItem(context, "应用设置", settingsIcon, controller.page == "settings").Tooltip("应用设置 · Ctrl+,")
		items = append(items, settings)
		if settings.Clicked() {
			controller.ShowSettings()
		}
		if controller.page == "settings" {
			active = len(items) - 1
		}
		add(navEntry{"关于与更新", "updates", 0, updateIcon})
		if !compact {
			native.Text(context, "v"+controller.view.Version).FontSize(detailSize(context)).TextColor(theme.TextMuted).Padding(6, 10, 2, 10).SingleLine()
		}
		// 一个连续滑移并按速度拉长的选中底承接页面切换：矩形取当前项的实际布局，子按钮只处理命中与文本。
		card.Draw(func(painter *native.Painter, bounds native.Rect) {
			target, visible := float32(0), float32(0)
			if active >= 0 {
				target, visible = items[active].LayoutBounds().Y, 1
			}
			position := card.AnimateTo("active-position", target, native.Animation{Spring: native.SpringOptions{Duration: 240 * time.Millisecond}})
			opacity := card.AnimateTo("active-opacity", visible, native.Animation{Spring: native.SpringOptions{Duration: 200 * time.Millisecond}})
			// 选中底沿运动方向拉长，像一滴液体滑过去；静止和到位后回到条目高度。
			stretch := selectionStretch(card.Velocity("active-position")) / 2
			pill := native.Rect{X: bounds.X + 4, Y: position - stretch, W: bounds.W - 8, H: navItemHeight + 2*stretch}
			painter.Fill(pill, selectionColor(theme).Alpha(0.92*opacity), controlRadius)
			painter.Stroke(pill, theme.Accent.Alpha(0.22*opacity), controlRadius, 1)
		})
	})
}

func sectionLabel(context *native.Context, label string) {
	top := float32(10)
	if _, h := context.Size(); h < 570 {
		top = 4
	}
	native.Text(context, label).FontSize(detailSize(context)).FontWeight(500).TextColor(context.Theme().TextMuted).
		Padding(top, 10, 4, 10)
}

func navigationItem(context *native.Context, label string, icon *native.SVG, selected bool) native.Element {
	theme := context.Theme()
	button := native.ButtonBase(context.Key("nav-"+label)).Label(label).Tooltip(label).FillWidth().Height(navItemHeight).
		Padding(0, 8).Gap(9).Justify(native.Start).Radius(controlRadius).AlignItems(native.Center).
		FocusRing(false).Transition(colorTransition(context))
	iconSize := float32(17)
	if width, _ := context.Size(); width < 900 {
		button.Padding(0, 6).Gap(7)
		iconSize = 15
	}
	color, iconColor := theme.Text, theme.TextMuted
	base := native.Transparent
	if selected {
		iconColor = theme.Accent
	}
	switch {
	case button.Pressed():
		base = theme.SurfacePressed
	case button.Hovered() && !selected:
		base = raisedColor(theme).Alpha(0.55)
	}
	button.Background(base)
	pressScale := float32(1)
	if button.Pressed() {
		pressScale = 0.975
	}
	button.AnimatePose(native.Pose{Scale: pressScale}, native.Animation{Spring: native.SpringOptions{Duration: 180 * time.Millisecond}})
	if button.FocusVisible() {
		// 键盘焦点画 2px 内描边；鼠标点击不显示。
		button.Draw(func(painter *native.Painter, bounds native.Rect) {
			painter.Stroke(native.Rect{X: bounds.X + 1, Y: bounds.Y + 1, W: bounds.W - 2, H: bounds.H - 2}, theme.Accent, controlRadius-1, 2)
		})
	}
	button.Children(func() {
		iconScale := float32(1)
		if button.Hovered() && !button.Pressed() {
			iconScale = 1.09
		}
		native.Icon(context, icon).Width(iconSize).Height(iconSize).TextColor(iconColor).
			AnimatePose(native.Pose{Scale: iconScale}, native.Animation{Spring: native.SpringOptions{Duration: 220 * time.Millisecond}})
		text := native.Text(context, label).FontSize(controlTextSize(context)).TextColor(color).SingleLine()
		if selected {
			text.FontWeight(500)
		}
	})
	return button
}

func (controller *Controller) shortcuts(context *native.Context) {
	// 模态确认期间不切换页面，也不提交刷新，以免键盘操作绕过恢复预览。
	if controller.modal != "" {
		return
	}
	for index := range 8 {
		context.OnShortcut(native.Cmd, native.Key1+native.Key(index), func() {
			controller.page, controller.tab = "path", index-1
			if index == 0 {
				controller.page, controller.tab = "home", 0
			}
			if index == 5 {
				controller.page, controller.tab = "desktop", 0
			}
			if index == 7 {
				controller.page, controller.tab = "browser", 0
			}
			if index == 6 {
				controller.page, controller.tab = "ime", 0
			}
		})
	}
	context.OnShortcut(native.Cmd, native.KeyComma, controller.ShowSettings)
	context.OnShortcut(native.Cmd, native.KeyR, func() {
		if controller.page == "ime" {
			controller.inputAction("refresh")
			return
		}
		controller.launch("读取 PATH", controller.actions.Refresh)
	})
}

var homeIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`))
var historyIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3 11a9 9 0 1 1 2 7M3 4v7h7M12 7v5l3 2"/></svg>`))

var browserIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M6 6.5h.5M9 6.5h.5M9 14.5h6"/></svg>`))
var desktopIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/></svg>`))
