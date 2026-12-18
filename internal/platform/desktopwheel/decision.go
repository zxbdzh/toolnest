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
	// guidSize 是注册表里每个虚拟桌面标识的字节数。
	guidSize = 16
)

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
