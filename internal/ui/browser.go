package ui

import (
	"fmt"
	"strings"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/platform/browser"
)

func (c *Controller) browserPage(ctx *native.Context) {
	settings := c.view.Settings
	cfg, status := &settings.Browser, c.view.Browser
	busy := c.busy() || c.view.PendingExit != ""
	native.Column(ctx.Key("browser-content")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(16).Children(func() {
		groupBox(ctx, "browser-main").Padding(2, 14).Dividers(1, ctx.Theme().Border).Children(func() {
			detail := "在选中的浏览器按快捷键收起，再按一次恢复。"
			if status.Running {
				detail = "当前快捷键：" + cfg.Hotkey + "。隐藏到托盘后仍可使用。"
			}
			preference(ctx, "浏览器显隐", detail, func() {
				native.Switch(ctx, &cfg.Enabled).Label("启用浏览器显隐").Disabled(busy || c.view.Isolated)
			})
			preference(ctx, "快捷键", "Ctrl 或 Alt 搭配字母、数字，可加 Shift。", func() {
				textInput(ctx, "browser-hotkey", &c.browserKey, "Alt+Q", "显隐快捷键").Width(150).Disabled(busy)
				key := strings.TrimSpace(c.browserKey)
				if secondaryButton(ctx, "应用", controlOptions{key: "browser-apply", disabled: busy || key == cfg.Hotkey}).Clicked() {
					cfg.Hotkey = key
				}
			})
			if status.Error != "" {
				native.Text(ctx, status.Error).FillWidth().FontSize(controlTextSize(ctx)).Role(native.RoleAlert).TextColor(ctx.Theme().Danger).Padding(10, 0)
			}
			label := "没有收起的窗口"
			if status.Hidden > 0 {
				label = fmt.Sprintf("已收起 %d 个窗口", status.Hidden)
			}
			preference(ctx, label, status.Detail, func() {
				if primaryButton(ctx, "全部恢复", controlOptions{key: "browser-restore", disabled: status.Hidden == 0 || c.view.PendingExit != ""}).Clicked() {
					c.actions.RestoreBrowsers()
				}
			})
		})
		settingsGroup(ctx, "收起范围", browserIcon, func() {
			preference(ctx, "浏览器", "", func() {
				for _, item := range []struct {
					kind browser.Kind
					name string
				}{{browser.Edge, "Edge"}, {browser.Chrome, "Chrome"}, {browser.Firefox, "Firefox"}, {browser.Brave, "Brave"}} {
					checked := cfg.Targets&item.kind != 0
					if native.Checkbox(ctx.Key(item.name), &checked, item.name).Disabled(busy || cfg.Targets == item.kind).Changed() {
						cfg.Targets ^= item.kind
					}
				}
			})
			preference(ctx, "窗口", "仅当前桌面，跳过已最小化的窗口。", func() {
				choice(ctx, "browser-scope", &cfg.Scope, []string{"当前一个", "同款全部", "所选全部"}, []string{"current", "same", "all"})
			})
		})
		settingsGroup(ctx, "快捷键行为", nil, func() {
			preference(ctx, "唤回最近使用的浏览器", "没有收起的窗口时，在其他应用按快捷键可唤回当前桌面的最近窗口，包括无痕窗口。", func() {
				native.Switch(ctx, &cfg.Recall).Label("唤回最近使用的浏览器").Disabled(busy)
			})
			preference(ctx, "收起时静音", "仅控制能确认归属的音频。多个窗口共用声音时跳过，恢复后还原。", func() {
				native.Switch(ctx, &cfg.Mute).Label("收起时静音").Disabled(busy)
			})
		})
	})
	if !busy && *cfg != c.view.Settings.Browser {
		c.launch("保存浏览器显隐设置", func() { c.actions.SaveSettings(settings) })
	}
}
