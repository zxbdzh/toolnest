package ui

import (
	native "github.com/egoist/mygo/ui"
)

// desktopPage 是「桌面切换」工具页：开关立即生效，不走设置草稿。
func (controller *Controller) desktopPage(context *native.Context) {
	theme := context.Theme()
	native.Scroll(context.Key("desktop-scroll")).Grow(1).MinHeight(0).Children(func() {
		sectionPanel(context, "desktop-switch").Padding(10, 14).Gap(6).Children(func() {
			preference(context, "桌面切换", "光标在屏幕顶部滚动滚轮时切换虚拟桌面", func() {
				enabled := controller.view.Settings.DesktopSwitch
				if native.Switch(context, &enabled).Label("启用桌面切换").Disabled(controller.busy()).Changed() {
					if enabled && !controller.view.Settings.LaunchAtLogin {
						controller.openModal("desktop-startup")
					} else {
						controller.saveDesktopSwitch(enabled, false)
					}
				}
			})
			preference(context, "顶部提示", "进入触发区时在屏幕最上方显示一条细线，停住 2 秒后隐去", func() {
				hint := controller.view.Settings.DesktopSwitchHint
				if native.Switch(context, &hint).Label("显示顶部提示").Disabled(controller.busy() || !controller.view.Settings.DesktopSwitch).Changed() {
					controller.saveDesktopHint(hint)
				}
			})
			divider(context)
			status, color := "未启用", theme.TextMuted
			switch {
			case !controller.view.Settings.DesktopSwitch:
			case controller.view.DesktopSwitchError != "":
				status, color = "启动失败："+controller.view.DesktopSwitchError, theme.Danger
			case !controller.view.DesktopSwitchLoop:
				status, color = "运行中 · 循环不可用（读不到桌面列表，到头会停住）", theme.Warning
			default:
				status, color = "运行中", theme.Text
			}
			native.Text(context, status).FontSize(controlTextSize(context)).TextColor(color).Role(native.RoleStatus)
		})
		section(context, "使用说明")
		for _, line := range []string{
			"把鼠标移到屏幕最上方 8 像素内滚动滚轮：上滚切到上一个桌面，下滚切到下一个桌面。",
			"到头会回到另一端；读不到桌面列表时在头尾停住。",
			"切换动画跟随系统：想关掉动画，在「设置 → 辅助功能 → 视觉效果」里关闭动画效果。",
			"需要 ToolNest 保持运行；管理员窗口和 UAC 弹窗上不触发。",
			"如果同时用了其他鼠标增强工具，请关掉它们的同类规则，避免重复切换。",
		} {
			native.Text(context, line).FontSize(controlTextSize(context)).TextColor(theme.TextMuted)
		}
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
