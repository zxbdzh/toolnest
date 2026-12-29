package ui

import (
	"fmt"
	"strings"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

func field(context *native.Context, label string, content func()) {
	width, _ := context.Size()
	labelWidth := float32(136)
	if width < 780 {
		labelWidth = 86
	}
	native.Row(context.Key(label)).MinHeight(46).Gap(10).AlignItems(native.Center).Children(func() {
		native.Text(context, label).Width(labelWidth).FontSize(controlTextSize(context))
		native.Row(context).Grow(1).MinWidth(0).Gap(8).AlignItems(native.Center).Children(content)
	})
}

func settingsGroup(context *native.Context, title string, icon *native.SVG, rows func()) {
	native.Column(context.Key(title)).FillWidth().Gap(4).Children(func() {
		sectionHeader(context, title, icon, "", nil)
		groupBox(context, nil).Padding(2, 14).Dividers(1, context.Theme().Border).Children(rows)
	})
}

// 分类使用紧凑内嵌分段控件，与主题和字号选项保持同一按压、选中语言。
func settingsTabs(context *native.Context, selected *int, labels ...string) bool {
	before := *selected
	native.Row(context.Key("settings-sections")).FillWidth().Height(controlHeight).AlignItems(native.Center).Children(func() {
		segmentedControl(context, "settings-category", selected, labels...)
	})
	return *selected != before
}

func choice(context *native.Context, key string, target *string, labels, values []string) {
	index := 0
	for position, value := range values {
		if *target == value {
			index = position
		}
	}
	if segmentedControl(context, key, &index, labels...) {
		*target = values[index]
	}
}

func integerInput(context *native.Context, label string, value *int, minimum, maximum float64) {
	number := float64(*value)
	if numberInput(context, label, &number, minimum, maximum, label).Changed() {
		*value = int(number)
	}
}

func (controller *Controller) scheduleFields(context *native.Context, settings *app.Settings) {
	preference(context, "自动备份", "定时检查 PATH，有变化时才保存新快照。", func() {
		native.Switch(context, &settings.ScheduleEnabled).Label("启用自动备份")
	})
	if !settings.ScheduleEnabled {
		return
	}
	preference(context, "计划模式", "", func() {
		choice(context, "schedule-mode", &settings.ScheduleMode, []string{"间隔备份", "每天定时"}, []string{"interval", "daily"})
	})
	if settings.ScheduleMode == "daily" {
		preference(context, "本地时间", "", func() {
			integerInput(context, "每日小时", &settings.DailyHour, 0, 23)
			native.Text(context, "时")
			integerInput(context, "每日分钟", &settings.DailyMinute, 0, 59)
			native.Text(context, "分")
		})
	} else {
		preference(context, "备份间隔", "", func() {
			integerInput(context, "间隔小时", &settings.IntervalHours, 1, 168)
			native.Text(context, "小时（1–168）").TextColor(context.Theme().TextMuted)
		})
	}
}

func (controller *Controller) schedulePage(context *native.Context) {
	theme := context.Theme()
	native.Column(context.Key("schedule-content")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(20).Children(func() {
		groupBox(context, "schedule-editor").Padding(2, 14).Dividers(1, theme.Border).Children(func() {
			controller.scheduleFields(context, &controller.draft)
		})
		native.Column(context).FillWidth().Gap(6).Children(func() {
			sectionHeader(context, "当前计划", nil, "", nil)
			groupBox(context, "schedule-current").Dividers(1, theme.Border).Children(func() {
				// 当前计划只读已保存的配置；开关和频率草稿等保存成功后才反映在这里。
				status, frequency := scheduleSummary(controller.view)
				if controller.view.Settings.ScheduleEnabled {
					statusRow(context, "schedule-next", "下次运行", strings.TrimPrefix(status, "下次检查 "), nil)
					statusRow(context, "schedule-frequency", "频率", frequency, nil)
				} else {
					statusRow(context, "schedule-off", "状态", status, nil)
				}
				if result := controller.view.LastPlanResult; result != "" {
					statusRow(context, "schedule-result", "最近结果", operationLabel(result), nil)
				}
				statusRow(context, "view-records", "执行记录", "查看", func() { controller.tab = 3 })
			})
			native.Text(context, "隐藏到托盘后继续备份，退出应用后暂停。休眠期间错过的计划，会在恢复运行后检查一次。").
				FontSize(detailSize(context)).TextColor(theme.TextMuted).LineHeight(1.35).Padding(0, 2)
		})
	})
	controller.draftButtons(context, true)
}

// normalizeSettingsSection 把越界的分类编号收回「通用」。
func normalizeSettingsSection(section int) int {
	if section < 1 || section > 4 {
		return 1
	}
	return section
}

func (controller *Controller) settingsPage(context *native.Context) {
	// 两个页面独立滚动，仍编辑同一份设置草稿。
	native.Column(context.Key("settings-content")).FillWidth().MaxWidth(880).AlignSelf(native.Center).Gap(4).Children(func() {
		category := 0
		if controller.settingsSection != 1 {
			category = 1
		}
		if settingsTabs(context, &category, "通用", "高级") {
			controller.settingsSection = []int{1, 4}[category]
		}
		native.Column(context).FillWidth().Gap(14).Padding(8, 0, 16, 0).Children(func() {
			switch controller.settingsSection {
			case 1:
				controller.generalSettings(context)
			case 2:
				controller.advancedBack(context, "网络连接")
				controller.networkSettings(context)
			case 3:
				controller.advancedBack(context, "备份存储")
				controller.storageSettings(context)
			case 4:
				controller.advancedSettings(context)
			}
		})
		controller.draftButtons(context, false)
	})
}

func (controller *Controller) advancedBack(context *native.Context, title string) {
	native.Row(context).Gap(12).Children(func() {
		if secondaryButton(context, "返回高级设置", controlOptions{key: "advanced-back", height: 34}).Clicked() {
			controller.settingsSection = 4
		}
		native.Text(context, title).FontSize(sectionSize(context)).FontWeight(600)
	})
}

func (controller *Controller) advancedSettings(context *native.Context) {
	groupBox(context, "advanced-options").Padding(2, 14).Dividers(1, context.Theme().Border).Children(func() {
		preference(context, "网络连接", "仅影响 ToolNest 的联网功能", func() {
			if compactAction(context, "配置代理", controlOptions{key: "configure-proxy"}).Clicked() {
				controller.settingsSection = 2
			}
		})
		preference(context, "备份存储", "查看快照目录或迁移已有数据", func() {
			if compactAction(context, "管理存储", controlOptions{key: "manage-storage"}).Clicked() {
				controller.settingsSection = 3
			}
		})
	})
}

// 分组行给右侧控件留足宽度，左侧说明在窄窗内换行。
func preference(context *native.Context, title, detail string, content func()) {
	native.Row(context.Key(title)).MinHeight(46).Padding(4, 0).Gap(12).AlignItems(native.Center).Children(func() {
		native.Column(context).Grow(1).MinWidth(0).Gap(1).Children(func() {
			native.Text(context, title).FontSize(controlTextSize(context))
			if detail != "" {
				swapText(context, "detail", detail).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).LineHeight(1.35)
			}
		})
		native.Row(context).Gap(8).AlignItems(native.Center).Children(content)
	})
}

func (controller *Controller) generalSettings(context *native.Context) {
	settingsGroup(context, "外观", textSizeIcon, func() {
		preference(context, "主题", "", func() {
			choice(context, "theme", &controller.draft.Theme, []string{"跟随系统", "浅色", "深色"}, []string{"system", "light", "dark"})
		})
		preference(context, "字号", "", func() {
			choice(context, "text-size", &controller.draft.TextSize, []string{"小", "标准", "大"}, []string{"compact", "standard", "comfortable"})
		})
	})
	settingsGroup(context, "启动与关闭", powerIcon, func() {
		preference(context, "开机自启", "登录 Windows 后启动 ToolNest", func() {
			if native.Switch(context, &controller.draft.LaunchAtLogin).Label("开机自启").Changed() && controller.draft.LaunchAtLogin {
				controller.draft.StartInTray = true
			}
		})
		preference(context, "自启时隐藏窗口", "启动后只在托盘显示图标", func() {
			native.Switch(context, &controller.draft.StartInTray).Label("自启直接进入托盘").Disabled(!controller.draft.LaunchAtLogin)
		})
		preference(context, "关闭窗口", "", func() {
			choice(context, "close-behavior", &controller.draft.CloseBehavior, []string{"每次询问", "隐藏托盘", "退出应用"}, []string{"ask", "tray", "exit"})
		})
		if !controller.view.TrayAvailable {
			native.Text(context, "当前托盘不可用，关闭时会再次确认。").FontSize(detailSize(context)).TextColor(context.Theme().Warning).Padding(8, 0)
		}
	})
	settingsGroup(context, "快捷键", keyboardIcon, func() {
		for _, shortcut := range []struct{ action, detail, keys string }{
			{"切换页面", "概览、PATH 保护、快照、自动备份、活动记录、桌面切换、输入法同步、浏览器显隐", "Ctrl+1–8"},
			{"打开设置", "", "Ctrl+,"},
			{"重新读取", "", "Ctrl+R"},
		} {
			preference(context, shortcut.action, shortcut.detail, func() {
				native.Text(context, shortcut.keys).FontSize(controlTextSize(context)).Font("Cascadia Mono")
			})
		}
	})
}

func (controller *Controller) networkSettings(context *native.Context) {
	groupBox(context, "network").Padding(2, 14).Dividers(1, context.Theme().Border).Children(func() {
		field(context, "代理模式", func() {
			choice(context, "proxy-mode", &controller.draft.ProxyMode, []string{"跟随系统", "直连", "自定义"}, []string{"system", "direct", "custom"})
		})
		if controller.draft.ProxyMode == "custom" {
			field(context, "代理地址", func() {
				textInput(context, "proxy-url", &controller.draft.ProxyURL, "http://127.0.0.1:7890 或 socks5://…", "代理地址").Grow(1)
			})
			field(context, "代理账号", func() {
				textInput(context, "proxy-username", &controller.draft.ProxyUsername, "可选", "代理账号").Grow(1)
			})
			field(context, "代理密码", func() {
				textInput(context, "proxy-password", &controller.draft.ProxyPassword, "留空保留已保存密码", "代理密码").Grow(1).Password()
			})
		} else {
			detail := "沿用系统或环境变量中的代理设置。"
			if controller.draft.ProxyMode == "direct" {
				detail = "ToolNest 直接连接网络，不使用代理。"
			}
			native.Text(context, detail).FontSize(controlTextSize(context)).TextColor(context.Theme().TextMuted).Padding(8, 0)
		}
		field(context, "更新服务", func() {
			if secondaryButton(context, "测试连接", controlOptions{key: "test-proxy", label: "使用草稿测试连接", disabled: controller.busy() || controller.view.ProxyTesting}).Clicked() {
				settings := controller.draft
				if err := validateDraft(settings); err != nil {
					controller.localError = err.Error()
				} else {
					controller.launchBackground("测试更新入口连接", func() { controller.actions.TestProxy(settings) })
				}
			}
			if controller.view.ProxyTesting {
				swapText(context, "proxy-testing", "正在测试…").FontSize(controlTextSize(context)).Role(native.RoleStatus)
			}
		})
	})
	native.Text(context, "测试不保存、不改系统代理。代理失败时不转直连。").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
}

func (controller *Controller) storageSettings(context *native.Context) {
	groupBox(context, "storage").Padding(2, 14).Dividers(1, context.Theme().Border).Children(func() {
		native.Column(context).FillWidth().Gap(8).Padding(10, 0).Children(func() {
			native.Text(context, "快照目录").FontSize(controlTextSize(context))
			directory := controller.view.Settings.SnapshotDir
			textInput(context, "snapshot-directory", &directory, "", "当前快照目录").ReadOnly(true).FillWidth().Tooltip(directory)
			native.Row(context).Gap(8).Wrap().Children(func() {
				if secondaryButton(context, "迁移…", controlOptions{key: "migrate-storage", disabled: controller.busy()}).Clicked() {
					controller.chooseSnapshotDirectory()
				}
				if secondaryButton(context, "重新检查目录", controlOptions{key: "recheck-storage", disabled: controller.busy()}).Clicked() {
					controller.launch("重新检查目录", controller.actions.Refresh)
				}
				if secondaryButton(context, "复制快照目录", controlOptions{key: "copy-storage"}).Clicked() {
					controller.actions.Copy(controller.view.Settings.SnapshotDir)
				}
			})
		})
		preference(context, "用户数据", "查看本机保存的配置与记录", func() {
			if secondaryButton(context, "打开数据目录", controlOptions{key: "open-data"}).Clicked() {
				controller.actions.OpenDataDirectory()
			}
		})
		if controller.view.LegacyCount > 0 {
			preference(context, "旧版快照", fmt.Sprintf("检测到 %d 份可导入快照", controller.view.LegacyCount), func() {
				if secondaryButton(context, "导入旧版快照…", controlOptions{key: "import-legacy", disabled: controller.busy()}).Clicked() {
					controller.openModal("import")
				}
			})
		}
		if len(controller.view.LegacyEntries) > 0 {
			controller.legacyEntries(context)
		}
	})
	native.Text(context, "目录迁移与旧版导入会单独确认；已有快照不会自动清理。").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
}

func (controller *Controller) legacyEntries(context *native.Context) {
	for _, entry := range controller.view.LegacyEntries {
		native.Row(context.Key("legacy-" + entry.ID)).MinHeight(40).Gap(8).Children(func() {
			native.Text(context, entry.Kind+" · "+entry.Description).Grow(1).SingleLine().Tooltip(entry.Description)
			if !entry.Owned {
				native.Text(context, "归属未确认，不改动").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted)
				return
			}
			label := "停用旧入口…"
			kind := "disable-legacy"
			if entry.Disabled {
				label, kind = "撤销停用…", "undo-legacy"
			}
			if secondaryButton(context, label, controlOptions{key: "legacy-" + entry.ID, disabled: controller.busy()}).Clicked() {
				controller.legacyID = entry.ID
				controller.openModal(kind)
			}
		})
	}
}

func (controller *Controller) draftButtons(context *native.Context, scheduleOnly bool) {
	if (!scheduleOnly && controller.draft == controller.base) || (scheduleOnly && sameSchedule(controller.draft, controller.base)) {
		return
	}
	// 保存条吸在窗口底边：正文再长也不用滚到底才能保存。
	native.Row(context.Key("draft-actions")).MinHeight(44).Gap(8).Justify(native.End).AlignItems(native.Center).
		Sticky().Bottom(-contentBottom).Background(contentColor(context.Theme())).Children(func() {
		dirty := controller.draft != controller.base
		if scheduleOnly {
			dirty = !sameSchedule(controller.draft, controller.base)
		}
		if dirty {
			native.Text(context, "有未保存的修改").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Grow(1)
		} else if !scheduleOnly {
			native.Text(context, "修改后保存生效").FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Grow(1)
		} else {
			native.Spacer(context)
		}
		if secondaryButton(context, "取消修改", controlOptions{key: "cancel-draft", disabled: !dirty || controller.busy()}).Clicked() {
			if scheduleOnly {
				copySchedule(&controller.draft, controller.view.Settings)
			} else {
				controller.draft = controller.view.Settings
			}
			controller.base, controller.localError = controller.view.Settings, ""
			controller.submitted = nil
		}
		label := "保存设置"
		if scheduleOnly {
			label = "保存计划"
		}
		if primaryButton(context, label, controlOptions{key: "save-draft", disabled: !dirty || controller.busy()}).Clicked() {
			controller.saveDraft(scheduleOnly)
		}
	})
}

func copySchedule(target *app.Settings, source app.Settings) {
	target.ScheduleEnabled, target.ScheduleMode = source.ScheduleEnabled, source.ScheduleMode
	target.IntervalHours, target.DailyHour, target.DailyMinute = source.IntervalHours, source.DailyHour, source.DailyMinute
}

func (controller *Controller) saveDraft(scheduleOnly bool) {
	settings := controller.draft
	if scheduleOnly {
		settings = controller.view.Settings
		copySchedule(&settings, controller.draft)
	}
	// 目录切换只走复制校验事务，不能被普通设置草稿绕过或写回旧位置。
	settings.SnapshotDir, settings.OnboardingDone = controller.view.Settings.SnapshotDir, controller.view.Settings.OnboardingDone
	if err := validateDraft(settings); err != nil {
		controller.localError = err.Error()
		return
	}
	controller.submitted = &settings
	controller.submittedSchedule = scheduleOnly
	controller.submittedRevision = controller.view.SettingsRevision
	controller.launch("保存设置", func() { controller.actions.SaveSettings(settings) })
}

func (controller *Controller) chooseSnapshotDirectory() {
	if controller.busy() {
		return
	}
	controller.pending = "选择快照目录"
	go func() {
		directory, err := controller.actions.ChooseDirectory()
		controller.events <- func() {
			controller.pending = ""
			if err != nil {
				controller.localError = err.Error()
				return
			}
			if directory == "" || directory == controller.view.Settings.SnapshotDir {
				return
			}
			controller.moveTarget = directory
			controller.openModal("move")
		}
	}()
}

func (controller *Controller) migrationSummary() string {
	valid := 0
	for _, snapshot := range controller.view.Snapshots {
		if snapshot.Error == "" {
			valid++
		}
	}
	return fmt.Sprintf("源目录：%s\n目标目录：%s\n当前可识别快照：%d 份（执行前重新核实）\n\n先复制并校验，全部成功才生效；保留源文件，不覆盖未知文件。失败继续使用原目录。", controller.view.Settings.SnapshotDir, controller.moveTarget, valid)
}
