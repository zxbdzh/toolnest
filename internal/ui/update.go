package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	native "github.com/egoist/mygo/ui"
)

func (controller *Controller) updatesPage(context *native.Context) {
	native.Column(context.Key("updates")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(14).Children(func() {
		groupBox(context, "update-status").Padding(14).Gap(10).Children(func() {
			controller.updateSummary(context)
			// 已有更新包时复查仍显示「已就绪」，取消与进度跟随实际网络阶段。
			phase := controller.view.Update.NetworkPhase
			if phase == "" {
				phase = controller.view.Update.State
			}
			controller.updateActions(context, phase)
			controller.updateProgress(context, phase)
			controller.updateFeedback(context)
		})
		settingsGroup(context, "自动更新", updateIcon, func() {
			preference(context, "后台检查", "自动检查是否有新版本", func() {
				native.Switch(context, &controller.draft.AutoCheck).Label("自动检查更新")
			})
			preference(context, "后台下载", "下载后由你决定何时重启", func() {
				native.Switch(context, &controller.draft.AutoDownload).Label("自动下载更新")
			})
		})
		// 字体随程序内嵌使用；许可条款要求软件中明确注明，不单独分发字体文件。
		native.Text(context, "字体：MiSans（小米）　许可见安装目录 ThirdParty-MiSans.txt").
			FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Selectable()
		controller.draftButtons(context, false)
	})
}

func (controller *Controller) updateSummary(context *native.Context) {
	update := controller.view.Update
	version := update.Current
	if version == "" {
		version = controller.view.Version
	}
	theme := context.Theme()
	native.Row(context).Gap(12).AlignItems(native.Center).Children(func() {
		iconTile(context, nestIcon, 40)
		native.Column(context).Grow(1).MinWidth(0).Gap(3).Children(func() {
			native.Text(context, "ToolNest").FontSize(sectionSize(context)).FontWeight(600)
			native.Text(context, "当前版本 "+version).FontSize(controlTextSize(context)).TextColor(theme.TextMuted).Selectable().SingleLine().Tooltip(version)
		})
		native.Column(context).MinWidth(0).AlignItems(native.End).Gap(3).Children(func() {
			swapText(context, "update-state", updateLabel(update.State)).Role(native.RoleStatus).FontSize(controlTextSize(context)).FontWeight(500)
			if update.Available != "" {
				label := "可用版本 "
				if update.State == "blocked" {
					label = "失败版本 "
				}
				swapText(context, "available-version", label+update.Available).FontSize(controlTextSize(context)).TextColor(theme.TextMuted).Selectable().SingleLine().Tooltip(update.Available)
			}
		})
	})
}

func (controller *Controller) updateActions(context *native.Context, phase string) {
	update := controller.view.Update
	working := update.NetworkPhase != "" || phase == "checking" || phase == "downloading" || phase == "verifying"
	restart := update.State == "ready" || update.State == "waiting" || update.State == "waiting-safe-switch"
	download := update.Available != "" && !working && !restart && update.State != "blocked" && update.State != "applying" && update.State != "pending-startup-confirmation"
	// 已有下一步时仍可重新检查，但不与下载或重启争夺主操作。
	native.Row(context).Gap(8).Wrap().AlignItems(native.Center).Children(func() {
		checkKind := buttonPrimary
		if download || restart {
			checkKind = buttonSecondary
		}
		if download {
			label := "下载更新"
			if update.Error != "" {
				label = "重新下载"
			}
			if primaryButton(context, label, controlOptions{key: "download-update", label: "下载更新", disabled: controller.pending != ""}).Clicked() {
				controller.launchBackground("准备下载更新", controller.actions.DownloadUpdate)
			}
		}
		if restart {
			if primaryButton(context, "重启更新…", controlOptions{key: "restart-update", disabled: working || controller.view.PendingExit != ""}).Clicked() {
				controller.openModal("restart")
			}
			if secondaryButton(context, "下次打开时更新", controlOptions{key: "update-next-open"}).Clicked() {
				controller.dismissUpdate()
			}
		}
		if controlButton(context, checkKind, "检查更新", controlOptions{key: "check-update", disabled: controller.pending != "" || working}).Clicked() {
			controller.launchBackground("检查更新", controller.actions.CheckUpdate)
		}
		if working {
			if cancellation, ok := controller.actions.(interface{ CancelDownload() }); ok {
				label := "取消准备"
				switch phase {
				case "checking":
					label = "取消检查"
				case "downloading":
					label = "取消下载"
				}
				if secondaryButton(context, label, controlOptions{key: "cancel-download"}).Clicked() {
					cancellation.CancelDownload()
				}
			}
		}
		if update.State == "blocked" {
			if secondaryButton(context, "重新尝试此版本…", controlOptions{key: "retry-update", disabled: working || len(controller.view.Problems) > 0}).Clicked() {
				controller.openModal("retry-update")
			}
		}
		// 窄窗下链接整组换行，避免最后一项单独占一行。
		native.Row(context).Gap(8).Shrink(0).Children(func() {
			if update.Available != "" || update.State == "confirmed" {
				notes := quietButton(context, "版本说明", controlOptions{key: "release-notes", textColor: context.Theme().Accent}).Padding(0, 6)
				controller.infoBubble(context, notes, "release-notes", notes.Clicked(), func() {
					controller.openModal("release-notes")
				})
			}
			if update.Error != "" {
				updateError := quietButton(context, "更新错误详情", controlOptions{key: "update-error-detail", textColor: context.Theme().Accent}).Padding(0, 6)
				controller.infoBubble(context, updateError, "update-error-detail", updateError.Clicked(), func() {
					controller.showText("更新错误详情", update.Error+"\n\n"+update.Details)
				})
			}
			if update.SourceURL != "" {
				if actions, ok := controller.actions.(interface{ OpenUpdateSource() }); ok {
					if quietButton(context, "发布页面", controlOptions{key: "open-update-source", label: "打开发布页面", textColor: context.Theme().Accent}).Padding(0, 6).Clicked() {
						actions.OpenUpdateSource()
					}
				}
			}
		})
	})
}

func (controller *Controller) updateFeedback(context *native.Context) {
	update := controller.view.Update
	if update.Error != "" {
		if update.RolledBack {
			native.Text(context, "已回退至 "+controller.view.Version+"，快照和设置已保留。").FontSize(controlTextSize(context)).FontWeight(600)
		}
		swapText(context, "update-error", update.Error).FontSize(controlTextSize(context)).TextColor(context.Theme().Danger).Selectable()
		if update.ErrorCode == "network" || update.ErrorCode == "proxy" || update.ErrorCode == "credentials" || update.ErrorCode == "network-config" || update.ErrorCode == "http-407" {
			if secondaryButton(context, "修改公共代理", controlOptions{key: "edit-proxy"}).AlignSelf(native.Start).Clicked() {
				controller.page, controller.settingsSection = "settings", 2
			}
		}
		if update.State == "blocked" && len(controller.view.Problems) > 0 {
			native.Text(context, "先处理数据目录或读取问题，再重新尝试更新。").FontSize(controlTextSize(context))
			if secondaryButton(context, "处理数据问题", controlOptions{key: "handle-data-problem"}).AlignSelf(native.Start).Clicked() {
				controller.page, controller.settingsSection = "settings", 3
			}
		}
		if update.RecoveryPath != "" && update.ErrorCode == "recovery" {
			native.Text(context, "恢复文件位置："+update.RecoveryPath).FontSize(detailSize(context)).Selectable()
			if secondaryButton(context, "复制恢复位置", controlOptions{key: "copy-recovery"}).AlignSelf(native.Start).Clicked() {
				controller.actions.Copy(update.RecoveryPath)
			}
		}
	}
	if update.State == "ready" {
		native.Text(context, "退出后下次启动时更新。隐藏到托盘会继续使用当前版本。").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
	}
	if update.NewerVersion != "" {
		native.Text(context, "另有新版 "+update.NewerVersion+"，先完成已准备的更新后再检查。").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
	}
	if update.LastCheck != "" || update.PreparedAt != "" {
		native.Row(context).Gap(12).Wrap().Children(func() {
			if update.LastCheck != "" {
				native.Text(context, "最近检查  "+update.LastCheck).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
			}
			if update.PreparedAt != "" {
				native.Text(context, "准备完成  "+update.PreparedAt).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
			}
		})
	}
}

func (controller *Controller) dismissUpdate() {
	version := controller.view.Update.Available
	if controller.view.Update.State == "confirmed" {
		version = controller.view.Version
	}
	controller.dismissedUpdate = controller.view.Update.State + ":" + version
	if actions, ok := controller.actions.(interface{ DismissUpdate(string) }); ok {
		actions.DismissUpdate(version)
	}
}

func (controller *Controller) updateMessage() string {
	update := controller.view.Update
	message, version := "", update.Available
	switch update.State {
	case "ready", "waiting-safe-switch":
		message = "新版 " + version + " 已准备好 · 下次打开时生效，或现在重启"
	case "available":
		message = "发现新版 " + version + " · 查看变化并准备更新"
	case "confirmed":
		version = controller.view.Version
		message = "已更新至 " + version + " · 快照和设置继续保留"
	case "blocked", "failed":
		message = "更新未完成 · 当前版本继续可用，请查看处理方式"
		if update.RolledBack {
			message = "更新未完成，已回退至 " + controller.view.Version + " · 查看原因与处理方式"
		}
	}
	notice := update.State + ":" + version
	if message == "" || notice == controller.dismissedUpdate || notice == update.DismissedVersion {
		return ""
	}
	return message
}

func (controller *Controller) updateNotice(context *native.Context) {
	message := controller.updateMessage()
	if message == "" {
		return
	}
	noticePanel(context, "update-notice").Row().Gap(8).Children(func() {
		native.Icon(context, updateIcon).Width(18).Height(18).TextColor(context.Theme().TextMuted)
		swapText(context, "update-notice", message).FontSize(controlTextSize(context)).Grow(1).MinWidth(0).SingleLine().Tooltip(message).Role(native.RoleStatus)
		if secondaryButton(context, "查看更新", controlOptions{key: "view-update", icon: eyeIcon, height: 34}).Clicked() {
			controller.ShowUpdates()
		}
		if secondaryButton(context, "稍后", controlOptions{key: "dismiss-update", label: "稍后提醒更新", height: 34}).Clicked() {
			controller.dismissUpdate()
		}
	})
}

func (controller *Controller) exitNotice(context *native.Context) {
	if controller.view.PendingExit == "" {
		return
	}
	message := "正在等待当前操作完成，然后退出"
	if controller.view.PendingExit == "restart" {
		message = "正在等待当前操作完成，然后重启更新"
	}
	if controller.view.ExitCommitting {
		message = "正在保存并安全退出…"
	}
	noticePanel(context, "exit-wait").Row().Gap(12).Children(func() {
		swapText(context, "exit-notice", message).FontSize(detailSize(context)).Role(native.RoleStatus).Grow(1)
		if actions, ok := controller.actions.(interface{ CancelExit() }); ok {
			if secondaryButton(context, "取消等待", controlOptions{key: "cancel-exit", height: 34, disabled: controller.view.ExitCommitting}).Clicked() {
				actions.CancelExit()
			}
		}
	})
}

func (controller *Controller) updateProgress(context *native.Context, phase string) {
	update := controller.view.Update
	if phase == "checking" {
		if update.State != phase {
			swapText(context, "update-phase", "正在检查更新…").Role(native.RoleStatus).FontSize(detailSize(context))
		}
		return
	}
	if phase == "verifying" {
		swapText(context, "update-phase", "下载完成，正在校验签名与文件…").Role(native.RoleStatus).FontSize(detailSize(context))
		return
	}
	if phase != "downloading" {
		return
	}
	target := float32(max(0, min(1, update.Progress)))
	shown := controller.progressShown
	if context.Preferences().ReduceMotion {
		shown = target
	} else if now := context.Now(); now.After(controller.progressAt) {
		// 进度条平滑推进：按经过的时间向真实进度靠拢，同一帧内的重复构建不会重复推进。
		shown += (target - shown) * float32(1-math.Exp(-float64(now.Sub(controller.progressAt))/float64(120*time.Millisecond)))
		controller.progressAt = now
	}
	if target-shown < 0.002 && shown-target < 0.002 {
		shown = target
	}
	if shown != target {
		context.After(40 * time.Millisecond)
	}
	controller.progressShown = shown
	native.Progress(context, float64(shown)).FillWidth().Label("更新下载进度")
	message := "正在连接下载服务…"
	if update.Total > 0 {
		message = fmt.Sprintf("%.0f%% · %s / %s", max(0, min(1, update.Progress))*100, downloadSize(update.Downloaded), downloadSize(update.Total))
		if update.BytesPerSecond > 0 && update.Downloaded < update.Total {
			message += fmt.Sprintf(" · %s/s", downloadSize(int64(update.BytesPerSecond)))
		}
	}
	// 数字等宽（tnum），否则 1 和 0 宽度不同，下载时整行会左右抖。
	native.Text(context, message).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Role(native.RoleStatus).FontFeatures("tnum")
}

func downloadSize(bytes int64) string {
	if bytes >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	}
	if bytes >= 1<<10 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
	}
	return fmt.Sprintf("%d B", bytes)
}

func (controller *Controller) releaseNotes(context *native.Context) {
	notes := controller.view.Update.Notes
	if notes == "" {
		notes = "版本说明暂不可用，可以稍后重新检查。已经完成校验的文件会保留在本机。"
	}
	native.Scroll(context.Key("release-notes")).MaxHeight(220).Children(func() {
		native.Column(context).FillWidth().Gap(8).Children(func() {
			for _, line := range strings.Split(notes, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				heading := strings.HasPrefix(line, "#")
				line = strings.TrimSpace(strings.TrimLeft(line, "#"))
				if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
					line = "• " + line[2:]
				}
				text := native.Text(context, line).FontSize(detailSize(context)).Selectable()
				if heading {
					text.FontWeight(600).FontSize(controlTextSize(context))
				}
			}
		})
	})
}
