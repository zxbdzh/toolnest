package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	native "github.com/egoist/mygo/ui"
)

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

func (controller *Controller) updateProgress(context *native.Context) {
	update := controller.view.Update
	phase := update.NetworkPhase
	if phase == "" {
		phase = update.State
	}
	if phase == "checking" {
		swapText(context, "update-phase", "正在检查更新…").Role(native.RoleStatus).FontSize(detailSize(context))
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
	native.Text(context, "本次更新").FontSize(controlTextSize(context)).FontWeight(600)
	notes := controller.view.Update.Notes
	if notes == "" {
		notes = "版本说明暂不可用，可以稍后重新检查。已经完成校验的文件会保留在本机。"
	}
	_, height := context.Size()
	native.Scroll(context.Key("release-notes")).MaxHeight(min(220, max(110, height*0.22))).Children(func() {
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
