package ui

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"toolnest/internal/app"
)

type pathPane struct {
	query    string
	selected int
}

func displayTime(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	// 只转换显示格式；记录中的原始时区与精度仍保留，便于追溯。
	return parsed.Local().Format("2006-01-02 15:04")
}

func filterEntries(entries []app.Entry, query string) []app.Entry {
	query = strings.ToLower(query)
	filtered := make([]app.Entry, 0, len(entries))
	for _, entry := range entries {
		// 搜索仅决定可见性，保留空项、重复项和注册表中的原始序号。
		if strings.Contains(strings.ToLower(entry.Text), query) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func entryText(entry app.Entry) string {
	if entry.Text == "" {
		return "（空条目）"
	}
	return entry.Text
}

func scopeSummary(scope app.Scope) string {
	if !scope.Exists {
		return "注册表中不存在 PATH 值"
	}
	return fmt.Sprintf("%s · %d 项", scope.Type, len(scope.Entries))
}

// 列表只判断是否有差异，不为每一份快照展开全部条目。原始字节能区分同文不同编码。
func samePath(a, b app.Scope) bool {
	if a.Exists != b.Exists || a.Type != b.Type {
		return false
	}
	if a.RawDigest != "" && b.RawDigest != "" {
		return a.RawDigest == b.RawDigest
	}
	return a.Text == b.Text && slices.Equal(a.Entries, b.Entries)
}

func (controller *Controller) pathReadFailed() bool {
	for _, problem := range controller.view.Problems {
		if problem.Code == "path-read" {
			return true
		}
	}
	return false
}

// changeRow 是差异表的一行；mark 为 0 表示这一行没有变化，只在「全部」时出现。
type changeRow struct {
	scope, label, before, after string
	mark                        rune
}

const (
	markAdded   = '+'
	markRemoved = '−'
	markChanged = '△'
)

// scopeRows 按原始位置逐项比较；恢复预览则直接使用业务层核验的变更，不按这里的行反推。
func scopeRows(before, after app.Scope, scope string) []changeRow {
	var rows []changeRow
	changed := false
	add := func(kind, from, to string) {
		changed = true
		rows = append(rows, changeRow{scope: scope, label: kind, before: from, after: to, mark: markChanged})
	}
	if before.Exists != after.Exists {
		add("存在性", strconv.FormatBool(before.Exists), strconv.FormatBool(after.Exists))
	}
	if before.Type != after.Type {
		add("注册表类型", before.Type, after.Type)
	}
	length := max(len(before.Entries), len(after.Entries))
	for position := 0; position < length; position++ {
		from, to := "（无此项）", "（无此项）"
		if position < len(before.Entries) {
			from = entryText(before.Entries[position])
		}
		if position < len(after.Entries) {
			to = entryText(after.Entries[position])
		}
		mark := rune(0)
		// 按位置是否存在判增减；空项、重复项和恰好等于占位文案的路径都是实际条目。
		switch {
		case position >= len(before.Entries):
			mark = markAdded
		case position >= len(after.Entries):
			mark = markRemoved
		case before.Entries[position].Text != after.Entries[position].Text:
			mark = markChanged
		}
		changed = changed || mark != 0
		rows = append(rows, changeRow{scope: scope, label: fmt.Sprintf("原始位置 %d", position+1), before: from, after: to, mark: mark})
	}
	// Text 用于展示而非恢复；即便条目列表不完整，也不能把可见差异误报为无变化。
	if !changed && before.Text != after.Text {
		add("原值", before.Text, after.Text)
	}
	if before.RawDigest != "" && after.RawDigest != "" && before.RawDigest != after.RawDigest {
		add("原始字节", fmt.Sprintf("%d 字节 · %s", before.RawSize, before.RawDigest), fmt.Sprintf("%d 字节 · %s", after.RawSize, after.RawDigest))
	}
	return rows
}

func displayChanges(before, after app.Scope, scope string) []app.Change {
	var changes []app.Change
	for _, row := range scopeRows(before, after, scope) {
		if row.mark != 0 {
			changes = append(changes, app.Change{Kind: row.label, Scope: scope, Before: row.before, After: row.after})
		}
	}
	return changes
}

// previewRows 把业务层的恢复预览转成差异行：条目数量按增减给 +/−，其余按修改处理。
func previewRows(changes []app.Change) []changeRow {
	rows := make([]changeRow, 0, len(changes))
	for _, change := range changes {
		mark := markChanged
		if change.Kind == "条目数量" {
			var old, next int
			var oldOK, nextOK bool
			change.Before, old, oldOK = previewCount(change.Before)
			change.After, next, nextOK = previewCount(change.After)
			switch {
			case !oldOK || !nextOK || old == next:
				mark = 0
			case old == 0:
				mark = markAdded
			case next == 0:
				mark = markRemoved
			}
		}
		rows = append(rows, changeRow{scope: scopeName(change.Scope), label: change.Kind, before: change.Before, after: change.After, mark: mark})
	}
	return rows
}

// 路径本身可以包含「 × 」，只有最后一个计数分隔符前没有内容才是空条目。
func previewCount(text string) (string, int, bool) {
	index := strings.LastIndex(text, " × ")
	if index < 0 {
		return text, 0, false
	}
	count, err := strconv.Atoi(text[index+len(" × "):])
	if index == 0 && err == nil {
		text = "（空条目）" + text
	}
	return text, count, err == nil
}

func scopeName(scope string) string {
	switch scope {
	case "user":
		return "用户"
	case "system":
		return "系统"
	}
	return scope
}

// positionLabel 把业务层的「原始位置 N」换成更短的「第 N 项」。
func positionLabel(kind string) string {
	if position, ok := strings.CutPrefix(kind, "原始位置 "); ok {
		return "第 " + position + " 项"
	}
	return kind
}

// clockTime 只取时分秒，用于结果卡上的完成时间。
func clockTime(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return ""
	}
	return parsed.Local().Format("15:04:05")
}

func validateDraft(settings app.Settings) error {
	// 字号只接受三档语义值；空值兼容旧配置，由服务层按标准档补齐。
	if settings.TextSize != "" && settings.TextSize != "compact" && settings.TextSize != "standard" && settings.TextSize != "comfortable" {
		return fmt.Errorf("请选择有效的字号")
	}
	if settings.ScheduleEnabled {
		switch settings.ScheduleMode {
		case "interval":
			if settings.IntervalHours < 1 || settings.IntervalHours > 168 {
				return fmt.Errorf("间隔必须为 1–168 的整数小时")
			}
		case "daily":
			if settings.DailyHour < 0 || settings.DailyHour > 23 || settings.DailyMinute < 0 || settings.DailyMinute > 59 {
				return fmt.Errorf("每日时间必须在 00:00–23:59 之间")
			}
		default:
			return fmt.Errorf("请选择有效的计划模式")
		}
	}
	if settings.ProxyMode == "custom" {
		address, err := url.Parse(settings.ProxyURL)
		if err != nil || address.Hostname() == "" || (address.Scheme != "http" && address.Scheme != "socks5") {
			return fmt.Errorf("自定义代理须为 http:// 或 socks5:// 地址")
		}
		port, err := strconv.Atoi(address.Port())
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("代理地址需要 1–65535 的有效端口")
		}
		if address.User != nil || address.RawQuery != "" || address.Fragment != "" || (address.Path != "" && address.Path != "/") {
			return fmt.Errorf("代理地址只填写协议、主机和端口，账号密码请分开填写")
		}
	}
	return nil
}

func updateLabel(state string) string {
	labels := map[string]string{
		"": "尚未检查", "unchecked": "尚未检查", "checking": "正在检查",
		"latest": "已是最新版本", "available": "发现新版本", "downloading": "正在下载",
		"verifying": "正在校验", "ready": "更新已就绪", "waiting": "等待安全切换",
		"failed": "更新失败", "error": "更新失败", "disabled": "更新源未配置", "unconfigured": "更新源或签名公钥未配置",
		"waiting-safe-switch": "等待安全切换", "applying": "正在切换版本", "pending-startup-confirmation": "等待新版启动确认",
		"confirmed": "新版启动已确认", "blocked": "新版启动失败",
	}
	if label, ok := labels[state]; ok {
		return label
	}
	return state
}

func operationLabel(value string) string {
	labels := map[string]string{
		"manual": "手动", "automatic": "自动", "schedule": "定时", "catch-up": "补跑", "retry": "失败重试",
		"before-restore": "恢复前保护", "imported": "旧版导入", "success": "成功", "unchanged": "无变化",
		"skipped": "已跳过", "cancelled": "已取消", "failed": "失败", "partial": "部分完成", "rolled-back": "已回滚",
	}
	if label, ok := labels[value]; ok {
		return label
	}
	return value
}

func persistedSettings(settings app.Settings) app.Settings {
	// 服务不会回传系统凭据里的密码，确认保存时必须按公开配置比较。
	settings.ProxyPassword = ""
	return settings
}

func sameSchedule(first, second app.Settings) bool {
	return first.ScheduleEnabled == second.ScheduleEnabled && first.ScheduleMode == second.ScheduleMode &&
		first.IntervalHours == second.IntervalHours && first.DailyHour == second.DailyHour && first.DailyMinute == second.DailyMinute
}
