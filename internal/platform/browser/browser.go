// Package browser 只管理白名单内的顶层浏览器窗口，不读取页面或窗口标题。
package browser

import (
	"errors"
	"slices"
	"strings"
)

type Kind uint8

const (
	Edge Kind = 1 << iota
	Chrome
	Firefox
	Brave
)

type Config struct {
	Enabled, Recall, Mute bool
	Targets               Kind
	Scope, Hotkey         string
}

func Default() Config {
	return Config{Targets: Edge | Chrome, Scope: "current", Hotkey: "Alt+Q", Recall: true}
}

func (c Config) Validate() error {
	if c.Targets == 0 || c.Targets & ^(Edge|Chrome|Firefox|Brave) != 0 {
		return errors.New("请至少选择一种支持的浏览器")
	}
	if c.Scope != "current" && c.Scope != "same" && c.Scope != "all" {
		return errors.New("浏览器收起范围无效")
	}
	_, _, err := parseKey(c.Hotkey)
	return err
}

// 仅接受带修饰键的字母或数字，不拦截单键输入。
func parseKey(key string) (mods, vk uintptr, err error) {
	parts := strings.Split(strings.ToUpper(key), "+")
	bad := errors.New("快捷键需使用 Ctrl、Alt、Shift 加一个字母或数字，例如 Alt+Q")
	for _, part := range parts[:len(parts)-1] {
		bit := map[string]uintptr{"ALT": 1, "CTRL": 2, "SHIFT": 4}[part]
		if bit == 0 || mods&bit != 0 {
			return 0, 0, bad
		}
		mods |= bit
	}
	last := parts[len(parts)-1]
	if mods&3 == 0 || len(last) != 1 || !strings.Contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", last) {
		return 0, 0, bad
	}
	return mods, uintptr(last[0]), nil
}

type Status struct {
	Hidden        int
	Running       bool
	Error, Detail string
}

// Prepare 同时保留旧键和新键，直到设置写入成功；停用和退出确认期间暂停热键。
type Service interface {
	Status() Status
	Prepare(Config) (finish func(commit bool), err error)
	Restore() error
	Close()
}

type window struct {
	handle uintptr
	pid    uint32
	kind   Kind
}

type system interface {
	foreground() window
	windows(onlyMarked bool) []window
	current(window) bool
	minimized(window) bool
	visible(window) bool
	marked(window) bool
	hide(window) bool
	show(window) bool
	focus(window)
	mute(window) func()
}

type batch struct {
	system
	config         Config
	hidden, recent []window
	previous       window
	unmute         map[window]func()
	detail         string
}

func (b *batch) selected(w window) bool { return w.kind&b.config.Targets != 0 }

func (b *batch) observe(w window) {
	if w.handle == 0 || !b.visible(w) || b.minimized(w) {
		return
	}
	// 同进程新开窗口后音频不再独占，立即归还，避免连新窗口一起静音。
	for old, release := range b.unmute {
		if old.pid == w.pid {
			release()
			delete(b.unmute, old)
		}
	}
	if !b.selected(w) {
		b.previous = w
		return
	}
	if b.config.Recall {
		b.recent = slices.DeleteFunc(b.recent, func(old window) bool { return old.handle == w.handle || !b.visible(old) && !b.marked(old) })
		b.recent = append(b.recent, w)
	}
}

func (b *batch) recover() {
	for _, w := range b.windows(true) {
		if b.marked(w) {
			b.hidden = append(b.hidden, w)
		}
	}
	if len(b.hidden) > 0 {
		b.detail = "检测到上次收起的窗口，等待你主动恢复。"
	}
}

// 浏览器自行显示或关闭时，不再持有该窗口，也不在下次按键时重复显示。
func (b *batch) reconcile() {
	b.hidden = slices.DeleteFunc(b.hidden, func(w window) bool {
		if b.marked(w) {
			return false
		}
		if release := b.unmute[w]; release != nil {
			release()
			delete(b.unmute, w)
		}
		return true
	})
}

func (b *batch) toggle() {
	b.reconcile()
	if len(b.hidden) != 0 {
		_ = b.restore()
		return
	}
	front := b.foreground()
	b.detail = ""
	if !b.selected(front) {
		if !b.config.Recall {
			return
		}
		for _, w := range slices.Backward(b.recent) {
			if b.selected(w) && b.visible(w) && b.current(w) {
				b.focus(w)
				return
			}
		}
		b.detail = "当前桌面没有最近使用的已选浏览器。"
		return
	}
	if !b.current(front) || !b.visible(front) || b.minimized(front) {
		b.detail = "无法确认当前窗口所在的桌面，未收起。"
		return
	}
	b.observe(front)
	targets := []window{front}
	if b.config.Scope != "current" {
		for _, w := range b.windows(false) {
			if w != front && b.selected(w) && (b.config.Scope == "all" || w.kind == front.kind) && b.visible(w) && !b.minimized(w) && b.current(w) {
				targets = append(targets, w)
			}
		}
	}
	failed := false
	for _, w := range targets {
		if !b.hide(w) {
			failed = true
			continue
		}
		b.hidden = append(b.hidden, w)
		if b.config.Mute {
			if release := b.mute(w); release != nil {
				if b.unmute == nil {
					b.unmute = make(map[window]func())
				}
				b.unmute[w] = release
			} else {
				b.detail = "未找到可独立控制的音频，已跳过静音。"
			}
		}
	}
	if failed {
		b.detail = "有窗口未能收起，请检查窗口权限。" + b.detail
	}
	if slices.Contains(b.hidden, front) && b.previous.handle != 0 && b.visible(b.previous) && !b.minimized(b.previous) && b.current(b.previous) {
		b.focus(b.previous)
	}
}

func (b *batch) restore() error {
	b.reconcile()
	b.detail = ""
	var focus window
	// 倒序展开，让原来的前台窗口最后获得焦点；其他桌面只显示，不激活。
	for _, w := range slices.Backward(b.hidden) {
		if b.show(w) {
			if b.current(w) {
				focus = w
			} else {
				b.detail = "部分窗口已在原桌面恢复，未切换桌面。"
			}
		}
	}
	b.reconcile()
	if focus.handle != 0 && b.current(focus) {
		b.focus(focus)
	}
	if len(b.hidden) > 0 {
		b.detail = "仍有窗口未能恢复，请重试。" + b.detail
		return errors.New(b.detail)
	}
	return nil
}
