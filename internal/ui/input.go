package ui

import (
	"fmt"
	native "github.com/egoist/mygo/ui"
	"strings"
	"time"
	"toolnest/internal/ime"
)

var imeIcon = native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="5" width="20" height="14" rx="3"/><path d="M6 9h.5M10 9h.5M14 9h.5M18 9h.1M6 12h.5M10 12h.5M14 12h.5M18 12h.1M8 15.5h8"/></svg>`))

type inputActions interface {
	View() ime.View
	Start(string, string) bool
	Answer(uint64, string) bool
}
type inputPanel struct {
	tool           inputActions
	state          ime.View
	repoID, secret string
}

func (c *Controller) syncInputPanel() {
	p := &c.input
	if p.tool == nil {
		if provider, ok := c.actions.(interface{ InputTool() *ime.Service }); ok {
			if tool := provider.InputTool(); tool != nil {
				p.tool = tool
			}
		}
	}
	if p.tool == nil {
		return
	}
	v := p.tool.View()
	// 窄窗可能已滚到页面下方，新设备码和口令提示出现时要能直接看到。
	if c.page == "ime" && (v.Code != "" && v.Code != p.state.Code || v.PromptID != 0 && v.PromptID != p.state.PromptID || v.Issue != "" && v.Issue != p.state.Issue) {
		c.pageScroll().Y = 0
	}
	if v.PromptID != p.state.PromptID || c.page != "ime" {
		p.secret = ""
	}
	p.state = v
	if v.AskStartup && v.Busy == "" && !c.busy() && c.modal == "" && c.page == "ime" {
		p.tool.Start("ack-startup", "")
		if !c.view.Settings.LaunchAtLogin {
			c.openModal("ime-startup")
		}
	}
}
func (c *Controller) inputAction(action string) {
	p := &c.input
	if p.tool == nil {
		return
	}
	if !p.tool.Start(action, strings.TrimSpace(p.repoID)) {
		c.localError = "操作未开始，请检查是否有任务正在执行。"
	}
	p.secret = ""
}
func (c *Controller) inputPage(ctx *native.Context) {
	p := &c.input
	v := p.state
	theme := ctx.Theme()
	busy := c.busy() || v.Busy != ""
	action := func(label, op string, main bool) {
		kind := buttonSecondary
		if main {
			kind = buttonPrimary
		}
		if controlButton(ctx, kind, label, controlOptions{key: "ime-" + op, disabled: busy || !v.Available}).Clicked() {
			switch op {
			case "install", "pause":
				c.openModal("ime-" + op)
			default:
				c.inputAction(op)
			}
		}
	}
	text := func(line string, color native.Color) {
		native.Text(ctx, line).FillWidth().FontSize(detailSize(ctx)).LineHeight(1.45).TextColor(color).Selectable()
	}
	native.Column(ctx.Key("ime-page")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(18).Children(func() {
		if !v.Available {
			msg := v.Issue
			if msg == "" {
				msg = "隔离模式不会读取本机输入法、授权或私人词库。"
			}
			text(msg, theme.TextMuted)
			return
		}
		if v.Busy != "" || v.Issue != "" || v.Message != "" {
			groupBox(ctx, "ime-current").Padding(14).Gap(9).Children(func() {
				if v.Issue != "" {
					text(v.Issue, theme.Danger)
				} else {
					text(v.Message, theme.Text)
				}
				if v.Total > 0 {
					progress := min(1, max(0, float64(v.Received)/float64(v.Total)))
					native.Progress(ctx, progress).FillWidth().Label("输入法组件下载进度")
					line := fmt.Sprintf("%s · %.0f%% · %s / %s", v.Source, progress*100, downloadSize(v.Received), downloadSize(v.Total))
					if v.Speed > 0 && v.Received < v.Total {
						left := time.Duration(float64(v.Total-v.Received)/v.Speed) * time.Second
						line += fmt.Sprintf(" · %s/s · 约 %s", downloadSize(int64(v.Speed)), left)
					}
					text(line, theme.TextMuted)
				}
				if v.Code != "" {
					native.Row(ctx).Gap(8).AlignItems(native.Center).Wrap().Children(func() {
						native.Text(ctx, v.Code).FontSize(20).FontWeight(600).Selectable()
						if secondaryButton(ctx, "复制设备码", controlOptions{}).Clicked() {
							c.actions.Copy(v.Code)
						}
						if primaryButton(ctx, "打开授权页", controlOptions{}).Clicked() {
							ctx.OpenURL("https://github.com/login/device")
						}
					})
				}
				if v.Prompt != "" {
					text(v.Question, theme.Text)
					if v.Prompt == "passphrase" {
						textInput(ctx, fmt.Sprintf("ime-secret-%d", v.PromptID), &p.secret, "仅在本机使用", "词库加密口令").Password().FillWidth().AutoFocus()
					}
				}
				if v.Busy != "" {
					native.Row(ctx).Justify(native.End).Gap(8).Children(func() {
						if secondaryButton(ctx, "取消", controlOptions{key: "ime-cancel"}).Clicked() {
							c.inputAction("cancel")
						}
						confirm := "确认继续"
						if v.Prompt == "deploy" {
							confirm = "检查部署结果"
						}
						if v.Prompt != "" && primaryButton(ctx, confirm, controlOptions{key: "ime-answer", disabled: v.Prompt == "passphrase" && p.secret == ""}).Clicked() {
							p.tool.Answer(v.PromptID, p.secret)
							p.secret = ""
						}
					})
				}
			})
		}
		settingsGroup(ctx, "输入法与组件", imeIcon, func() {
			detail := "安装终末地、万象 Base 全拼和简体语法模型。无需登录 GitHub。"
			title := "安装输入法"
			if v.Installed {
				title = "终末地输入法"
				detail = "已安装，尚未检测到万象全拼"
			}
			if v.RimeIce {
				title = "终末地 · 雾凇拼音"
				detail = "已部署雾凇拼音，可直接同步个人词库。"
			}
			if v.Wanxiang {
				title = "终末地 · 万象全拼"
				if v.RimeIce {
					title = "终末地 · 万象全拼与雾凇拼音"
				}
				detail = "已安装，保留个人配置"
				if v.Managed {
					detail = "已验证万象 Base " + v.Component
				}
			}
			preference(ctx, title, detail, func() {
				if v.RimeIce && !v.Wanxiang && !v.Managed {
					action("安装万象", "install", false)
				} else if !v.Wanxiang {
					action("开始安装", "install", true)
				} else if !v.Managed {
					action("验证组件", "install", false)
				} else {
					action("刷新状态", "refresh", false)
				}
			})
			if v.ClientUpdate {
				preference(ctx, "终末地 "+v.ClientVersion, "升级需要管理员确认。", func() { action("升级客户端", "upgrade", false) })
			}
			if v.Managed || v.Wanxiang {
				desc := "每天检查一次。只更新已验证的方案和模型，遇到本机修改会暂停。"
				if !v.CanUpdate {
					desc = "此版本不支持组件更新，不影响个人词库同步。"
				} else if !v.Managed {
					desc = "请先点击「验证组件」，确认本机方案和模型与官方版本一致。"
				}
				preference(ctx, "空闲时更新万象", desc, func() {
					enabled := v.Managed && v.Auto && v.CanUpdate
					if native.Switch(ctx, &enabled).Label("空闲时更新万象").Disabled(busy || !v.Managed || !v.CanUpdate).Changed() {
						if enabled {
							c.inputAction("auto-on")
						} else {
							c.inputAction("auto-off")
						}
					}
				})
				if v.CanUpdate && v.Managed {
					preference(ctx, "万象组件", "有兼容版本时更新方案和模型，升级终末地需单独确认。", func() { action("检查更新", "check", false) })
				}
			}
		})
		settingsGroup(ctx, "个人词库", refreshIcon, func() {
			// 只有已部署且本设备同意的方案才真的参与同步，名称也只列这些方案。
			wanxiangScope, iceScope := v.Wanxiang && v.SyncWanxiang, v.RimeIce && v.SyncIce
			// 未连接时只说明首次开启将申请的范围。
			if !v.Authorized {
				iceScope = v.RimeIce
			}
			schemes := "万象"
			switch {
			case wanxiangScope && iceScope:
				schemes = "万象与雾凇拼音"
			case iceScope:
				schemes = "雾凇拼音"
			}
			switch {
			case !v.Wanxiang && !v.RimeIce:
				preference(ctx, "未检测到输入方案", "请在终末地部署雾凇拼音或万象。", func() {})
			case v.Legacy && !v.Wanxiang:
				preference(ctx, "发现独立版", "请先部署万象，再接管原词库。", func() {})
			case v.Legacy:
				preference(ctx, "发现独立版", "输入原仓库的数字 ID。先验证并备份，确认后才会停止独立版。", func() {})
				native.Row(ctx).Gap(8).Padding(10, 0).Children(func() {
					textInput(ctx, "ime-repo", &p.repoID, "原仓库数字 ID", "原仓库数字 ID").Grow(1)
					action("验证并接管", "takeover", true)
				})
			case !v.Authorized:
				if v.CanAuthorize {
					preference(ctx, "同步"+schemes+"个人词库", "已有词库请用原账号和口令。首次使用请先完成下方两步。", func() { action("开启同步", "enable", true) })
				}
				preference(ctx, "准备私有仓库", "选择 Private 并添加 README。已有专用仓库可跳过。", func() {
					if secondaryButton(ctx, "创建仓库", controlOptions{disabled: busy || !v.CanAuthorize}).Clicked() {
						ctx.OpenURL("https://github.com/new?name=rime-sync&visibility=private&description=Encrypted+dictionary+snapshots")
					}
				})
				if v.CanAuthorize {
					preference(ctx, "授权词库仓库", "只授权一个专用私有仓库。已安装此应用可跳过。", func() {
						if secondaryButton(ctx, "安装应用", controlOptions{disabled: busy}).Clicked() {
							ctx.OpenURL(v.AppURL)
						}
					})
				} else {
					preference(ctx, "尚未配置 GitHub App", "当前版本暂不能新建同步连接，输入法可正常使用。", func() {})
				}
			default:
				if v.RimeIce && !v.SyncIce {
					add := "加入雾凇"
					if !v.Enabled {
						add = "加入并恢复同步"
					}
					preference(ctx, "雾凇拼音", "加入后立即用原仓库和口令加密同步，词库与万象分开保存。", func() { action(add, "add-ice", !v.Wanxiang) })
				}
				if v.Wanxiang && !v.SyncWanxiang {
					add := "加入万象"
					if !v.Enabled {
						add = "加入并恢复同步"
					}
					preference(ctx, "万象全拼", "加入后立即用原仓库和口令加密同步，词库与雾凇分开保存。", func() { action(add, "add-wanxiang", !v.RimeIce) })
				}
				if wanxiangScope || iceScope {
					label := schemes + " · 已暂停"
					if v.Enabled {
						label = schemes + " · 每 15 分钟检查，空闲 1 分钟后同步"
					}
					preference(ctx, v.Repository, label, func() {
						if v.Enabled {
							action("立即同步", "sync", true)
						} else {
							action("恢复同步", "enable", true)
						}
					})
				}
				timeText := v.LastSync
				if timeText == "" {
					timeText = "尚无成功记录"
				}
				preference(ctx, "最近同步", timeText, func() {
					if v.CanAuthorize {
						action("重新授权", "login", false)
					}
					if v.Enabled {
						action("暂停同步", "pause", false)
					}
				})
			}
		})
		text("托盘运行时继续同步，退出后暂停，下次启动时补查。", theme.TextMuted)
	})
}
func (c *Controller) inputDialog(ctx *native.Context, kind string) {
	title, body, confirm := "安装输入法与万象全拼？", "将下载并核验公开组件，首次安装终末地时需要管理员确认。不会修改默认输入法或开启个人同步。", "确认安装"
	if kind == "ime-install" && c.input.state.Wanxiang {
		title, body, confirm = "验证已有组件？", "会下载官方方案和简体模型作对照（约 391 MiB，可复用缓存）。仅在文件匹配时交给工具箱管理；不覆盖手动修改。", "开始验证"
	}
	if kind == "ime-pause" {
		title, body, confirm = "暂停个人词库同步？", "保留本机授权、个人词库及仓库历史。其他工具和登录自启不受影响。", "确认暂停"
	}
	if kind == "ime-startup" {
		title, body, confirm = "登录时启动 ToolNest？", "同步已启用。选择开启后，ToolNest 和已启用的其他工具都会随登录运行。也可以稍后手动打开。", "开启自启"
	}
	native.Text(ctx, title).FontSize(sectionSize(ctx)).Bold()
	native.Text(ctx, body).FillWidth().LineHeight(1.4)
	native.Row(ctx).Justify(native.End).Gap(8).Children(func() {
		no := "取消"
		if kind == "ime-startup" {
			no = "暂不"
		}
		if secondaryButton(ctx, no, controlOptions{}).Clicked() {
			c.dismissModal()
		}
		if primaryButton(ctx, confirm, controlOptions{disabled: c.busy()}).Clicked() {
			c.dismissModal()
			switch kind {
			case "ime-startup":
				settings := c.view.Settings
				settings.LaunchAtLogin = true
				settings.StartInTray = true
				c.launch("开启登录自启", func() { c.actions.SaveSettings(settings) })
			case "ime-pause":
				c.inputAction("pause")
			case "ime-install":
				c.inputAction("install")
			}
		}
	})
}
