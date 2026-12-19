package ui

import (
	"fmt"
	"strings"

	native "github.com/egoist/mygo/ui"

	"toolnest/internal/app"
)

const snapshotRowHeight = float32(58)

// 一次只看一段 PATH：范围切换和搜索条一起固定在胶囊下沿，长路径有整页宽度。
func (controller *Controller) currentPage(context *native.Context) {
	scope, pane, list := controller.view.User, &controller.panes[0], &controller.pathLists[0]
	key, title := "current-user", "用户 PATH"
	if controller.pathScope == 1 {
		scope, pane, list = controller.view.System, &controller.panes[1], &controller.pathLists[1]
		key, title = "current-system", "系统 PATH"
	}
	head := func() {
		native.Row(context).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
			segmentedControl(context, "current-scope", &controller.pathScope, "用户 PATH", "系统 PATH")
			native.Text(context, scopeSummary(scope)).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Grow(1).SingleLine()
		})
	}
	controller.pathPane(context, key, title, scope, pane, list, true, head)
}

// pathPane 是一段 PATH 的搜索、表格和行内操作；compact 时不画范围标题，把「复制完整值」放到行内。
func (controller *Controller) pathPane(context *native.Context, key, title string, scope app.Scope, pane *pathPane, list *native.ListState, compact bool, head func()) {
	theme := context.Theme()
	top := controller.pinTop()
	native.Column(context.Key(key)).FillWidth().MinWidth(0).Gap(5).Padding(0, 0).Children(func() {
		if !compact {
			native.Row(context).Gap(10).Children(func() {
				icon := userScopeIcon
				if strings.Contains(key, "system") {
					icon = systemScopeIcon
				}
				native.Icon(context, icon).Width(18).Height(18).TextColor(theme.TextMuted)
				native.Column(context).Grow(1).MinWidth(0).Gap(2).Children(func() {
					native.Text(context, title).FontSize(controlTextSize(context)).FontWeight(600)
					native.Text(context, scopeSummary(scope)).FontSize(detailSize(context)).TextColor(theme.TextMuted).SingleLine()
				})
				if quietButton(context, "复制完整值", controlOptions{label: title + "复制完整值", icon: copyIcon, disabled: !scope.Exists}).Clicked() {
					controller.actions.Copy(scope.Text)
				}
			})
		}
		entries := filterEntries(scope.Entries, pane.query)
		bind := func() {
			list.Selected = &pane.selected
			list.Key = func(row int) any { return entries[row].Index }
			list.Label = func(row int) string { return entryText(entries[row]) }
		}
		// 搜索条和表头一起固定在胶囊下沿；筛选变化时清掉原生列表的选中，再按新结果绑定。
		search := func() {
			if head != nil {
				head()
			}
			if searchField(context, "search", &pane.query, "搜索路径，保留原始顺序", title+"搜索").FillWidth().Changed() {
				pane.selected = -1
				*list = native.ListState{}
				bind()
			}
		}
		bind()
		columns := []native.TableColumn{{Title: "序号", Width: 58, Fixed: true}, {Title: "路径 · 只读", Width: 0, MinWidth: 680}}
		var table native.Element
		if len(entries) == 0 {
			heading, reason := "没有匹配的路径", "清空搜索，查看保留原序号的全部路径。"
			if !scope.Exists {
				heading, reason = "尚未设置 "+title, "注册表中没有此值；只读查看不会创建它。"
			} else if len(scope.Entries) == 0 {
				heading, reason = "PATH 值为空", "完整复制仍保留原始内容，不合并空项。"
			}
			search()
			emptyState(context, heading, reason)
		} else {
			// 沿用原生 Table 的键盘、选中和横向滚动，不以手绘行替代可访问控件。
			table = dataTable(context, key+"-entries", list, columns, len(entries), top, tableRowHeight-10, controller.tableWidth(key+"-entries"), search, func(row, column int) {
				if column == 0 {
					tableCellText(context, fmt.Sprintf("%02d", entries[row].Index), true, true)
					return
				}
				tableCellText(context, entryText(entries[row]), true, false)
			})
		}
		native.Row(context).Gap(8).Children(func() {
			swapText(context, "entry-count", fmt.Sprintf("%d / %d 项", len(entries), len(scope.Entries))).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).Grow(1)
			valid := pane.selected >= 0 && pane.selected < len(entries)
			if compact {
				if quietButton(context, "复制完整值", controlOptions{key: "copy-all-" + key, label: title + "复制完整值", icon: copyIcon, disabled: !scope.Exists, height: 34}).Clicked() {
					controller.actions.Copy(scope.Text)
				}
			}
			view := secondaryButton(context, "查看原值", controlOptions{key: "view-" + key, label: title + "查看选中原值", icon: eyeIcon, disabled: !valid, height: 34})
			// 回车提交表格与点击按钮打开同一个气泡。
			controller.infoBubble(context, view, "view-"+key, view.Clicked() || table.Submitted() && valid, func() {
				controller.showText(title+" · 完整路径", entries[pane.selected].Text)
			})
			if secondaryButton(context, "复制选中", controlOptions{key: "copy-" + key, label: title + "复制选中", icon: copyIcon, disabled: !valid, height: 34}).Clicked() {
				controller.actions.Copy(entries[pane.selected].Text)
			}
		})
	})
}

func (controller *Controller) snapshotsPage(context *native.Context, width float32) {
	// 未明确选择时默认展示最新可读快照；详情区不再用一整块空白等用户点击。
	if controller.snapshotID == "" {
		_, latest := validSnapshotSummary(controller.view.Snapshots)
		if latest.ID != "" {
			controller.snapshotID = latest.ID
			for index, snapshot := range controller.view.Snapshots {
				if snapshot.ID == latest.ID {
					controller.snapshotSelected = index
				}
			}
		}
	}
	filtered := controller.filteredSnapshots()
	snapshot, visible := controller.currentSnapshot(filtered)
	list := func() { controller.snapshotRows(context, filtered) }
	detail := func() { controller.snapshotDetail(context, snapshot) }
	if width < 900 {
		if controller.snapshotDetailOpen && visible {
			native.Column(context.Key("snapshot-detail-narrow")).FillWidth().Gap(8).Children(func() {
				if secondaryButton(context, "返回快照列表", controlOptions{key: "snapshot-back"}).Clicked() {
					controller.snapshotDetailOpen = false
				}
				detail()
			})
		} else {
			native.Column(context.Key("snapshot-list-narrow")).FillWidth().Children(list)
		}
		return
	}
	native.SplitPercent(context.Key("snapshot-split"), &controller.snapshotSplit, func() {
		native.Column(context).FillWidth().Padding(0, 10, 0, 0).Children(list)
	}, func() {
		if len(filtered) > 0 {
			native.Column(context).FillWidth().Padding(0, 0, 0, 8).Children(detail)
		}
	}).SplitReset(36)
}

// 列表上方一行：平时是数量和「选择多份」；多选时换成已选数量、删除和完成。
func (controller *Controller) snapshotToolbar(context *native.Context, snapshots []app.Snapshot) {
	theme := context.Theme()
	count, _ := validSnapshotSummary(snapshots)
	native.Row(context.Key("snapshot-toolbar")).FillWidth().MinHeight(30).Gap(8).AlignItems(native.Center).Children(func() {
		if controller.multiSelect {
			selected := len(controller.selectedSnapshots())
			swapText(context, "snapshot-count", fmt.Sprintf("已选 %d 份", selected)).FontSize(detailSize(context)).TextColor(theme.Text).Grow(1)
			if dangerButton(context, fmt.Sprintf("删除 (%d)", selected), controlOptions{key: "delete-selected", label: fmt.Sprintf("删除选中 (%d)", selected), disabled: selected == 0 || controller.busy()}).Clicked() {
				controller.deleteIDs = controller.selectedSnapshots()
				controller.openModal("delete")
			}
			if quietButton(context, "完成", controlOptions{key: "multi-done", label: "完成多选"}).Clicked() {
				controller.multiSelect = false
				controller.checked = make(map[string]bool)
			}
			return
		}
		validText := fmt.Sprintf("%d 份可用", count)
		if count != len(snapshots) {
			validText += fmt.Sprintf(" · %d 份需检查", len(snapshots)-count)
		}
		swapText(context, "snapshot-count", validText).FontSize(detailSize(context)).TextColor(theme.TextMuted).Grow(1)
		if quietButton(context, "选择多份", controlOptions{key: "multi-select"}).Clicked() {
			controller.multiSelect = true
		}
	})
}

func (controller *Controller) filteredSnapshots() []app.Snapshot {
	query := strings.ToLower(controller.snapshotQuery)
	var filtered []app.Snapshot
	for _, snapshot := range controller.view.Snapshots {
		if strings.Contains(strings.ToLower(snapshot.CreatedAt+" "+displayTime(snapshot.CreatedAt)+" "+snapshot.Source+" "+operationLabel(snapshot.Source)+" "+snapshot.Summary+" "+snapshot.ID), query) {
			filtered = append(filtered, snapshot)
		}
	}
	return filtered
}

func (controller *Controller) selectedSnapshots() []string {
	var ids []string
	for _, snapshot := range controller.view.Snapshots {
		if controller.checked[snapshot.ID] {
			ids = append(ids, snapshot.ID)
		}
	}
	return ids
}

func (controller *Controller) snapshotRows(context *native.Context, snapshots []app.Snapshot) {
	theme := context.Theme()
	native.Column(context.Key("snapshot-list")).FillWidth().Gap(8).Children(func() {
		// 搜索框固定在胶囊下沿，下面一行是数量和「选择多份」。
		native.Row(context.Key("snapshot-search-bar")).FillWidth().Height(controlHeight).Gap(8).AlignItems(native.Center).
			Sticky().Top(controller.pinTop()).Background(contentColor(theme)).Children(func() {
			searchField(context, "snapshot-search", &controller.snapshotQuery, "搜索时间、来源或摘要", "搜索快照").Grow(1)
		})
		// 无匹配时仍允许退出多选，但不能把筛选结果当成整个快照库。
		if len(snapshots) > 0 || controller.multiSelect {
			controller.snapshotToolbar(context, snapshots)
		}
		if len(snapshots) == 0 {
			// 数据问题已有顶部处理入口；目录读取失败不等于用户还没备份。
			for _, problem := range controller.view.Problems {
				if problem.Action == "data" {
					return
				}
			}
			if total := len(controller.view.Snapshots); total > 0 {
				emptyState(context, "暂无匹配快照", fmt.Sprintf("清空搜索可查看全部 %d 份快照。", total))
			} else {
				emptyState(context, "还没有快照", "点击顶栏的备份按钮创建还原点。")
			}
			return
		}
		controller.snapshotList.Selected = &controller.snapshotSelected
		controller.snapshotList.Key = func(row int) any { return snapshots[row].ID }
		controller.snapshotList.Label = func(row int) string { return snapshots[row].CreatedAt + " " + snapshots[row].Summary }
		// 原生 List 保留虚拟化、方向键和 Enter；行的实底由本页统一绘制，不被换成整块 Accent。
		listTheme := *theme
		listTheme.Accent, listTheme.InactiveAccent, listTheme.SurfaceHover = native.Transparent, native.Transparent, native.Transparent
		listTheme.Background = native.Transparent
		var table native.Element
		groupBox(context, "snapshot-list-surface").Children(func() {
			// 列表在改过主题的容器里创建：原生选中底是整块 Accent，这里改由行自己画，避免多选时透出一整条蓝底。
			native.Themed(context.Key("snapshot-list-rows"), &listTheme).FillWidth().Children(func() {
				table = native.List(context.Key("snapshots"), &controller.snapshotList, len(snapshots), func(row int) {
					snapshot := snapshots[row]
					selected := controller.snapshotID == snapshot.ID && !controller.multiSelect
					background := native.Transparent
					if selected {
						background = selectionColor(theme)
					}
					top, bottom := float32(0), float32(0)
					if row == 0 {
						top = panelRadius - 1
					}
					if row == len(snapshots)-1 {
						bottom = panelRadius - 1
					}
					line := native.Themed(context.Key("snapshot-row-"+snapshot.ID), theme).Row().FillWidth().Height(snapshotRowHeight).
						Padding(0, 12).Gap(10).AlignItems(native.Center).Radius(top, top, bottom, bottom).
						Background(background).Transition(colorTransition(context))
					if row < len(snapshots)-1 {
						// 行间分隔线左右各缩进 12px，不顶到分组边缘。
						line.Draw(func(painter *native.Painter, bounds native.Rect) {
							painter.Fill(native.Rect{X: bounds.X + 12, Y: bounds.Y + bounds.H - 1, W: bounds.W - 24, H: 1}, theme.Border, 0)
						})
					}
					line.Children(func() {
						if controller.multiSelect {
							checked := controller.checked[snapshot.ID]
							// 勾选框与查看按钮并列：键盘、读屏和 UIA 都能独立操作，勾选不会触发查看。
							if native.Checkbox(context.Key("select-"+snapshot.ID), &checked, "").Width(24).Label("选择快照 " + snapshot.ID).Changed() {
								controller.checked[snapshot.ID] = checked
							}
						}
						button := native.ButtonBase(context.Key("view-"+snapshot.ID)).Label("查看快照 "+snapshot.ID).
							Grow(1).MinWidth(0).Height(snapshotRowHeight).Padding(0, 0).Gap(10).AlignItems(native.Center).
							Background(native.Transparent).TextColor(theme.Text).FocusRing(false).Transition(colorTransition(context))
						if button.Hovered() && !selected {
							button.Background(theme.SurfaceHover)
						}
						button.Children(func() {
							native.Column(context).Grow(1).MinWidth(0).Gap(3).Justify(native.Center).Children(func() {
								native.Row(context).FillWidth().Gap(8).AlignItems(native.Center).Children(func() {
									native.Text(context, displayTime(snapshot.CreatedAt)).FontSize(controlTextSize(context)).SingleLine().Tooltip(snapshot.CreatedAt)
									native.Spacer(context)
									tag(context, operationLabel(snapshot.Source))
								})
								native.Row(context).FillWidth().Gap(8).AlignItems(native.Center).Children(func() {
									summary := fmt.Sprintf("用户 %d 项 · 系统 %d 项", len(snapshot.User.Entries), len(snapshot.System.Entries))
									if snapshot.Error != "" {
										summary = "不可使用：" + snapshot.Error
									}
									native.Text(context, summary).FontSize(detailSize(context)).TextColor(theme.TextMuted).Grow(1).MinWidth(0).SingleLine().Tooltip(summary)
									label, color := "有差异", theme.TextMuted
									switch {
									case snapshot.Error != "":
										label, color = "不可用", theme.Danger
									case controller.pathReadFailed():
										label = "待刷新"
									case samePath(snapshot.User, controller.view.User) && samePath(snapshot.System, controller.view.System):
										label = "与当前相同"
									}
									native.Text(context, label).FontSize(detailSize(context)).TextColor(color).SingleLine()
								})
							})
							if !controller.multiSelect {
								native.Icon(context, chevronRightIcon).Width(14).Height(14).TextColor(theme.TextMuted)
							}
						})
						if button.Clicked() {
							if controller.multiSelect {
								controller.checked[snapshot.ID] = !controller.checked[snapshot.ID]
								return
							}
							controller.showSnapshot(row, snapshot.ID)
						}
					})
				}).Height(float32(len(snapshots)) * snapshotRowHeight)
			})
		})
		// 行内按钮负责鼠标查看，列表仍负责方向键、Enter 和可访问行选择；多选时方向键不再换详情。
		if !controller.multiSelect && (table.Changed() || table.Submitted()) && controller.snapshotSelected >= 0 && controller.snapshotSelected < len(snapshots) {
			controller.showSnapshot(controller.snapshotSelected, snapshots[controller.snapshotSelected].ID)
		}
	})
}

// showSnapshot 选中一行并在窄窗打开详情；详情里的页签和搜索随所选快照重置。
func (controller *Controller) showSnapshot(row int, id string) {
	controller.snapshotSelected, controller.snapshotID = row, id
	controller.snapshotDetailOpen = id != ""
	controller.snapshotTab, controller.changesMode = 0, 0
	controller.snapshotPanes = [2]pathPane{{selected: -1}, {selected: -1}}
	controller.snapshotLists = [2]native.ListState{}
}

// 恢复入口只对应筛选后仍可见的快照，不能沿用列表外的旧目标。
func (controller *Controller) currentSnapshot(snapshots []app.Snapshot) (app.Snapshot, bool) {
	for _, snapshot := range snapshots {
		if snapshot.ID == controller.snapshotID {
			return snapshot, true
		}
	}
	return app.Snapshot{}, false
}

func (controller *Controller) snapshotDetail(context *native.Context, snapshot app.Snapshot) {
	theme := context.Theme()
	native.Column(context.Key("snapshot-detail")).FillWidth().Gap(10).Children(func() {
		if snapshot.ID == "" {
			emptyState(context, "选择一份快照", "查看原值、比较差异，确认后再恢复 PATH。")
			return
		}
		native.Row(context).Gap(8).AlignItems(native.Center).Children(func() {
			native.Text(context, displayTime(snapshot.CreatedAt)).FontSize(sectionSize(context)).FontWeight(600).Grow(1).SingleLine().Tooltip(snapshot.CreatedAt)
			if primaryButton(context, "恢复快照…", controlOptions{key: "restore-snapshot", disabled: snapshot.Error != "" || controller.busy()}).Clicked() {
				controller.beginRestore(snapshot.ID)
			}
		})
		if snapshot.Error != "" {
			native.Text(context, "不可使用："+snapshot.Error).FontSize(controlTextSize(context)).TextColor(theme.Danger).Selectable()
			return
		}
		native.Row(context).Gap(8).AlignItems(native.Center).Children(func() {
			tag(context, operationLabel(snapshot.Source))
			native.Text(context, fmt.Sprintf("用户 PATH %d 项 · 系统 PATH %d 项", len(snapshot.User.Entries), len(snapshot.System.Entries))).
				FontSize(detailSize(context)).TextColor(theme.TextMuted).SingleLine()
		})
		segmentedControl(context, "snapshot-detail-tabs", &controller.snapshotTab, "用户 PATH", "系统 PATH", "与当前比较")
		switch controller.snapshotTab {
		case 0:
			controller.pathPane(context, "snapshot-user", "快照用户 PATH", snapshot.User, &controller.snapshotPanes[0], &controller.snapshotLists[0], true, nil)
		case 1:
			controller.pathPane(context, "snapshot-system", "快照系统 PATH", snapshot.System, &controller.snapshotPanes[1], &controller.snapshotLists[1], true, nil)
		case 2:
			native.Text(context, "方向：所选快照 → 当前 PATH（只读比较，不执行恢复）").FontSize(detailSize(context)).TextColor(theme.TextMuted)
			if controller.pathReadFailed() {
				native.Text(context, "暂时无法比较，请刷新 PATH 后重试。").TextColor(theme.Warning)
				break
			}
			rows := append(scopeRows(snapshot.User, controller.view.User, "用户"), scopeRows(snapshot.System, controller.view.System, "系统")...)
			controller.changesView(context, "changes", rows, "快照值", "当前值", 236, true)
		}
		controller.snapshotRecord(context, snapshot.ID)
	})
}

// 详情页底部用所选快照对应的真实记录承接空间；没有记录时也不编造内容。
func (controller *Controller) snapshotRecord(context *native.Context, id string) {
	var record *app.Record
	for index := range controller.view.Records {
		if controller.view.Records[index].SnapshotID == id {
			record = &controller.view.Records[index]
			break
		}
	}
	if record == nil {
		return
	}
	sectionHeader(context, "执行记录", nil, "全部记录", func() { controller.page, controller.tab = "path", 3 })
	sectionPanel(context, "snapshot-record").Padding(4, 0).Children(func() {
		native.Row(context).MinHeight(38).Gap(10).AlignItems(native.Center).Children(func() {
			native.Box(context).Width(5).Height(5).Radius(3).Background(context.Theme().TextMuted)
			native.Column(context).Grow(1).MinWidth(0).Children(func() {
				message := recordMessage(*record)
				native.Text(context, message).FontSize(controlTextSize(context)).FontWeight(500).SingleLine().Tooltip(message)
				native.Text(context, displayTime(record.At)+" · "+operationLabel(record.Outcome)).FontSize(detailSize(context)).TextColor(context.Theme().TextMuted).SingleLine()
			})
		})
	})
}

// changesView 把差异行按范围画成表格：每个范围一行汇总固定在表头之上，差异行带标记和底色。
// toggle 为真时显示「只看差异 / 全部」，没有变化的行只在「全部」时出现。
func (controller *Controller) changesView(context *native.Context, key string, rows []changeRow, beforeTitle, afterTitle string, valueWidth float32, toggle bool) {
	theme := context.Theme()
	// 弹窗用独立滚动区，表头不避让主窗口顶栏，也不沿用只读比较的筛选。
	top, positionTitle := float32(0), "类型"
	if toggle {
		top, positionTitle = controller.pinTop(), "位置"
	}
	only := toggle && controller.changesMode == 0
	var scopes []string
	byScope := map[string][]changeRow{}
	for _, row := range rows {
		if _, seen := byScope[row.scope]; !seen {
			scopes = append(scopes, row.scope)
		}
		byScope[row.scope] = append(byScope[row.scope], row)
	}
	if len(scopes) == 0 {
		native.Text(context, "所选范围的可见内容没有差异；恢复安全校验以业务层原始数据为准。").FontSize(detailSize(context)).TextColor(theme.TextMuted)
		return
	}
	cellHeight := tableRowHeight - 12
	native.Column(context.Key(key)).FillWidth().Gap(8).Children(func() {
		for index, scope := range scopes {
			visible := make([]changeRow, 0, len(byScope[scope]))
			added, removed, changed := 0, 0, 0
			for _, row := range byScope[scope] {
				switch row.mark {
				case markAdded:
					added++
				case markRemoved:
					removed++
				case markChanged:
					changed++
				}
				if !only || row.mark != 0 {
					visible = append(visible, row)
				}
			}
			summary := func() {
				native.Row(context).FillWidth().MinHeight(34).Gap(10).AlignItems(native.Center).Children(func() {
					native.Text(context, scope+" PATH").FontSize(controlTextSize(context)).FontWeight(500).SingleLine()
					if added+removed+changed == 0 {
						native.Text(context, "无差异").FontSize(detailSize(context)).TextColor(theme.TextMuted)
					}
					for _, item := range []struct {
						mark  rune
						count int
						color native.Color
					}{{markAdded, added, statusAdded(theme)}, {markRemoved, removed, statusRemoved(theme)}, {markChanged, changed, statusChanged(theme)}} {
						if item.count > 0 {
							native.Textf(context, "%c %d", item.mark, item.count).FontSize(detailSize(context)).FontWeight(500).TextColor(item.color).SingleLine()
						}
					}
					native.Spacer(context)
					if toggle && index == 0 {
						segmentedControl(context, key+"-mode", &controller.changesMode, "只看差异", "全部")
					}
				})
			}
			if len(visible) == 0 {
				summary()
				continue
			}
			cells := make([]native.Element, len(visible))
			measured := controller.tableWidth(key + "-" + scope)
			// 两列值都要能在最小窗口露出；长路径保留悬停和选择复制。
			const markWidth, positionWidth, minValue = 56, 94, 132
			half := (*measured - markWidth - positionWidth - 2) / 2
			columns := []native.TableColumn{
				{Title: "变化", Width: markWidth, Fixed: true}, {Title: positionTitle, Width: positionWidth},
				{Title: beforeTitle, Width: min(valueWidth, max(minValue, half))}, {Title: afterTitle, MinWidth: minValue},
			}
			table := dataTable(context, key+"-"+scope, nil, columns, len(visible), top, cellHeight, measured, summary, func(row, column int) {
				item := visible[row]
				switch column {
				case 0:
					mark := ""
					if item.mark != 0 {
						mark = string(item.mark)
					}
					cells[row] = native.Text(context, mark).FontSize(controlTextSize(context)).FontWeight(600).Height(cellHeight).SingleLine().TextColor(markColor(theme, item.mark))
				case 1:
					native.Text(context, positionLabel(item.label)).FontSize(detailSize(context)).TextColor(theme.TextMuted).Height(cellHeight).SingleLine().Tooltip(item.label)
				default:
					text := item.before
					if column == 3 {
						text = item.after
					}
					element := native.Text(context, text).FontSize(controlTextSize(context)).Height(cellHeight).SingleLine().Tooltip(text).Selectable()
					missing := column == 2 && item.mark == markAdded || column == 3 && item.mark == markRemoved
					if item.mark == 0 || toggle && missing {
						element.TextColor(theme.TextMuted)
					}
				}
			})
			table.Draw(func(painter *native.Painter, bounds native.Rect) {
				// 底色铺满整行：单元格只量得到内边距以内的区域，按行高向上下各补一半。
				rowHeight := cellHeight + 2*theme.Space(1.5)
				// 宽窗下表格比各列之和宽，底色按表格自身的外框铺满整行。
				full := table.LayoutBounds()
				for row, cell := range cells {
					if tint := rowTint(theme, visible[row].mark); tint != (native.Color{}) {
						rect := cell.LayoutBounds()
						painter.Fill(native.Rect{X: full.X + 1, Y: rect.Y - (rowHeight-rect.H)/2, W: full.W - 2, H: rowHeight}, tint, 0)
					}
				}
			})
		}
	})
}

func markColor(theme *native.Theme, mark rune) native.Color {
	switch mark {
	case markAdded:
		return statusAdded(theme)
	case markRemoved:
		return statusRemoved(theme)
	case markChanged:
		return statusChanged(theme)
	}
	return theme.TextMuted
}

func rowTint(theme *native.Theme, mark rune) native.Color {
	switch mark {
	case markAdded:
		return statusAdded(theme).Alpha(0.08)
	case markRemoved:
		return statusRemoved(theme).Alpha(0.08)
	case markChanged:
		return statusChanged(theme).Alpha(0.08)
	}
	return native.Color{}
}

const recordRowHeight = float32(60)

func (controller *Controller) records(context *native.Context, width float32) {
	theme := context.Theme()
	top := controller.pinTop()
	// 搜索框不随表格、列表或空状态重建，筛到零条时仍能继续输入。
	const gap = float32(6)
	native.Row(context).FillWidth().Padding(0, 0, gap, 0).Margin(0, 0, -gap, 0).Sticky().Top(top).Background(contentColor(theme)).Children(func() {
		searchField(context, "record-search", &controller.recordQuery, "搜索时间、操作、结果或说明", "搜索执行记录").Grow(1)
	})
	query := strings.ToLower(strings.TrimSpace(controller.recordQuery))
	var matches []int
	for index, record := range controller.view.Records {
		if query == "" || strings.Contains(strings.ToLower(strings.Join([]string{
			record.At, displayTime(record.At), record.Operation, record.Trigger, operationLabel(record.Trigger),
			record.Outcome, operationLabel(record.Outcome), recordMessage(record), record.SnapshotID,
		}, " ")), query) {
			matches = append(matches, index)
		}
	}
	if len(matches) == 0 {
		if len(controller.view.Records) == 0 {
			emptyState(context, "暂无活动记录", "备份、恢复等操作完成后，结果会显示在这里。")
		} else {
			emptyState(context, "暂无匹配记录", "换个关键词，或清空搜索查看全部记录。")
		}
		return
	}
	if width < 720 {
		groupBox(context, "record-rows").Children(func() {
			native.List(context.Key("records-compact"), nil, len(matches), func(row int) {
				controller.recordButton(context, matches[row], true)
			}).Height(float32(len(matches))*recordRowHeight).Dividers(1, theme.Border)
		})
		return
	}
	columns := []native.TableColumn{
		{Title: "时间", Width: 168}, {Title: "操作", Width: 120}, {Title: "触发", Width: 92},
		{Title: "结果", Width: 96}, {Title: "说明", MinWidth: 200},
	}
	dataTable(context, "records", &controller.recordList, columns, len(matches), top+controlHeight+gap, 30, controller.tableWidth("records"), nil, func(row, column int) {
		record := controller.view.Records[matches[row]]
		switch column {
		case 0:
			tableCellText(context, displayTime(record.At), false, true)
		case 1:
			tableCellText(context, record.Operation, false, false)
		case 2:
			tableCellText(context, operationLabel(record.Trigger), false, true)
		case 3:
			recordOutcome(context, record.Outcome)
		case 4:
			controller.recordButton(context, matches[row], false)
		}
	})
}

func recordOutcome(context *native.Context, outcome string) {
	theme := context.Theme()
	color := theme.Text
	switch outcome {
	case "failed":
		color = theme.Danger
	case "partial", "rolled-back":
		color = theme.Warning
	case "unchanged", "skipped", "cancelled":
		color = theme.TextMuted
	}
	native.Text(context, operationLabel(outcome)).FontSize(controlTextSize(context)).TextColor(color).SingleLine()
}

func recordMessage(record app.Record) string {
	// 自动备份正常完成时只写结果码，不能把空消息当成一条空白记录。
	if record.Message != "" {
		return record.Message
	}
	if record.Operation == "自动备份" {
		switch record.Outcome {
		case "unchanged":
			return "PATH 无变化，未创建新快照"
		case "success":
			return "快照已保存"
		}
	}
	return record.Operation
}

// 宽窗把详情入口放进说明列，窄窗整行可点。记录按追加顺序存储，同秒操作用原始下标区分。
func (controller *Controller) recordButton(context *native.Context, index int, compact bool) {
	record := controller.view.Records[index]
	theme := context.Theme()
	site := fmt.Sprintf("record-%d", index)
	message := recordMessage(record)
	button := native.ButtonBase(context.Key(site)).Label("查看记录 " + record.At + " " + record.Operation).
		FillWidth().Height(30).Gap(8).AlignItems(native.Center).Transition(colorTransition(context))
	if compact {
		button.Height(recordRowHeight).Padding(0, 12)
	}
	if button.Hovered() {
		button.Background(theme.SurfaceHover)
	}
	button.Children(func() {
		native.Column(context).Grow(1).MinWidth(0).Gap(3).Justify(native.Center).Children(func() {
			native.Row(context).FillWidth().Gap(8).AlignItems(native.Center).Children(func() {
				native.Text(context, message).FontSize(controlTextSize(context)).SingleLine().Grow(1).MinWidth(0).Tooltip(message)
				if compact {
					recordOutcome(context, record.Outcome)
				}
			})
			if compact {
				meta := displayTime(record.At) + " · " + record.Operation + " · " + operationLabel(record.Trigger)
				native.Text(context, meta).FontSize(detailSize(context)).TextColor(theme.TextMuted).SingleLine().Tooltip(meta)
			}
		})
		native.Icon(context, chevronRightIcon).Width(14).Height(14).TextColor(theme.TextMuted)
	})
	controller.infoBubble(context, button, site, button.Clicked(), func() {
		if result, ok := resultFromRecord(record); ok {
			controller.resultShown = result
			controller.openModal("operation-result")
		} else {
			controller.showText("执行记录", fmt.Sprintf("开始：%s\n结束：%s\n操作：%s\n触发：%s\n结果：%s\n快照：%s\n\n%s", record.At, record.FinishedAt, record.Operation, operationLabel(record.Trigger), operationLabel(record.Outcome), record.SnapshotID, message))
		}
	})
}
