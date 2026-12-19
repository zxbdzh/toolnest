package ui

import (
	native "github.com/egoist/mygo/ui"
)

// desktopPage 是「桌面切换」工具页：开关立即生效，不走设置草稿。
func (controller *Controller) desktopPage(context *native.Context) {
	theme := context.Theme()
	native.Column(context.Key("desktop-content")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(20).Children(func() {
		groupBox(context, "desktop-switch").Padding(2, 14).Dividers(1, theme.Border).Children(func() {
			preferenceRow(context, "桌面切换", "在屏幕顶部 8 像素内滚动滚轮，切换虚拟桌面。", false, func() {
				enabled := controller.view.Settings.DesktopSwitch
				if native.Switch(context, &enabled).Label("启用桌面切换").Disabled(controller.busy()).Changed() {
					if enabled && !controller.view.Settings.LaunchAtLogin {
						controller.openModal("desktop-startup")
					} else {
						controller.saveDesktopSwitch(enabled, false)
					}
				}
			})
			preferenceRow(context, "顶部提示", "进入触发区时显示一条细线，停留 2 秒后隐去。", false, func() {
				hint := controller.view.Settings.DesktopSwitchHint
				if native.Switch(context, &hint).Label("显示顶部提示").Disabled(controller.busy() || !controller.view.Settings.DesktopSwitch).Changed() {
					controller.saveDesktopHint(hint)
				}
			})
			status, detail, color := "未启用", "", theme.TextMuted
			switch {
			case !controller.view.Settings.DesktopSwitch:
			case controller.view.DesktopSwitchError != "":
				status, detail, color = "启动失败", controller.view.DesktopSwitchError, theme.Danger
			case !controller.view.DesktopSwitchLoop:
				status, detail, color = "运行中 · 循环不可用", "无法读取桌面列表，切到首尾时会停住。", theme.Warning
			default:
				status, color = "运行中", theme.Text
			}
			preferenceRow(context, "状态", detail, false, func() {
				swapText(context, "desktop-status", status).FontSize(controlTextSize(context)).TextColor(color).Role(native.RoleStatus)
			})
		})
		native.Column(context).FillWidth().Gap(6).Children(func() {
			sectionHeader(context, "使用说明", nil, "", nil)
			groupBox(context, "desktop-guide").Dividers(1, theme.Border).Children(func() {
				for _, line := range []string{
					"向上滚动切到上一个桌面，向下滚动切到下一个。",
					"首尾相连。无法读取桌面列表时，切到首尾就停。",
					"关闭切换动画：Windows 设置 → 辅助功能 → 视觉效果。",
					"ToolNest 运行时生效，管理员窗口和 UAC 弹窗不触发。",
					"关闭其他鼠标工具的同类规则，避免重复切换。",
				} {
					native.Text(context, line).FillWidth().FontSize(controlTextSize(context)).LineHeight(1.35).Padding(11, 14)
				}
			})
		})
	})
}

// saveDesktopSwitch 立即保存工具开关；startup 为真时同时开启开机自启并隐藏到托盘。
func (controller *Controller) saveDesktopSwitch(enabled, startup bool) {
	settings := controller.view.Settings
	settings.DesktopSwitch = enabled
	if startup {
		settings.LaunchAtLogin, settings.StartInTray = true, true
	}
	controller.launch("保存桌面切换设置", func() { controller.actions.SaveSettings(settings) })
}

// saveDesktopHint 立即保存顶部提示开关；只改提示，不动桌面切换本身。
func (controller *Controller) saveDesktopHint(on bool) {
	settings := controller.view.Settings
	settings.DesktopSwitchHint = on
	controller.launch("保存顶部提示设置", func() { controller.actions.SaveSettings(settings) })
}
