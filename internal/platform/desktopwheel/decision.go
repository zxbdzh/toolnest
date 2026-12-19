// Package desktopwheel 在屏幕顶部捕获滚轮并切换 Windows 虚拟桌面。
package desktopwheel

import (
	"bytes"
	"time"
)

const (
	// ZoneHeight 是顶部触发区高度（像素）。
	ZoneHeight = 8
	// Cooldown 是两次切换之间的最短间隔，避免一次滚动连切多个桌面。
	Cooldown = 300 * time.Millisecond

	// BandIdle 是光标在触发区内停住多久后光带隐去。
	BandIdle = 2 * time.Second
	// 光带淡入、淡出时长。
	bandFadeIn  = 120 * time.Millisecond
	bandFadeOut = 200 * time.Millisecond
	// guidSize 是注册表里每个虚拟桌面标识的字节数。
	guidSize = 16
	// 脉冲：光带亮度每个周期快速亮起再慢慢暗下去；bandPulseDim 是最暗时保留的亮度比例。
	bandPulsePeriod = 2 * time.Second
	bandPulseRise   = 400 * time.Millisecond
	bandPulseDim    = 0.45
)

// BandPulse 返回光带此刻的亮度系数（0 最暗，1 最亮）：每个周期快速亮起，再慢慢暗下去。
func BandPulse(elapsed time.Duration) float64 {
	phase := float64(elapsed%bandPulsePeriod) / float64(bandPulsePeriod)
	rise := float64(bandPulseRise) / float64(bandPulsePeriod)
	if phase < rise {
		return phase / rise
	}
	return 1 - (phase-rise)/(1-rise)
}

// BandState 是一次轮询得到的光带输入。
type BandState struct {
	Hint    bool          // 提示开关打开
	InZone  bool          // 光标在所在屏幕顶部触发区内
	Button  bool          // 有鼠标键按住
	Blocked bool          // 前台窗口属于管理员进程
	Idle    time.Duration // 光标在触发区内没有移动也没有滚动的时长
}

// BandVisible 判断光带此刻是否应该显示。
func BandVisible(state BandState) bool {
	return state.Hint && state.InZone && !state.Button && !state.Blocked && state.Idle < BandIdle
}

// Decide 根据一次滚轮事件算出要模拟的 Ctrl+Win+→ 次数：正数向右（下一个桌面），负数向左（上一个桌面），0 表示不切换。
// desktops 与 current 是注册表 VirtualDesktopIDs 和 CurrentVirtualDesktop 的原始字节；读不到时只走一步，到头停住。
func Decide(delta int, sinceLast time.Duration, desktops, current []byte) int {
	if delta == 0 || sinceLast < Cooldown {
		return 0
	}
	step := 1
	if delta > 0 {
		step = -1 // 上滚切到上一个桌面
	}
	index, count := desktopIndex(desktops, current)
	if count == 1 {
		return 0
	}
	if index < 0 {
		return step
	}
	if step > 0 && index == count-1 || step < 0 && index == 0 {
		return -step * (count - 1)
	}
	return step
}

// LoopAvailable 判断能否循环：需要读到桌面列表并在其中找到当前桌面。
func LoopAvailable(desktops, current []byte) bool {
	index, count := desktopIndex(desktops, current)
	return index >= 0 && count > 1
}

// desktopIndex 返回当前桌面在列表中的位置和桌面总数；列表不可用或找不到当前桌面时位置为 -1。
func desktopIndex(desktops, current []byte) (int, int) {
	if len(desktops) == 0 || len(desktops)%guidSize != 0 || len(current) != guidSize {
		return -1, 0
	}
	count := len(desktops) / guidSize
	for index := range count {
		if bytes.Equal(desktops[index*guidSize:(index+1)*guidSize], current) {
			return index, count
		}
	}
	return -1, count
}

// BandAlpha 按淡入淡出时长算出光带当前不透明度（0–1）。want 是目标状态，from 是这次变化开始时的不透明度，
// 所以淡出途中重新进入触发区不会跳变。
func BandAlpha(from float64, want bool, elapsed time.Duration) float64 {
	duration := bandFadeOut
	target := 0.0
	if want {
		duration, target = bandFadeIn, 1
	}
	progress := float64(elapsed) / float64(duration)
	if progress >= 1 {
		return target
	}
	if progress < 0 {
		progress = 0
	}
	return from + (target-from)*progress
}
