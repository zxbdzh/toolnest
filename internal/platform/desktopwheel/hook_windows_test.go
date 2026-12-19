//go:build windows

package desktopwheel

import (
	"testing"
	"unsafe"
)

// 结构体大小必须与 Win32 一致，否则 SendInput 和 GetMonitorInfo 会直接失败。
func TestStructsMatchWin32Layout(t *testing.T) {
	for _, test := range []struct {
		name string
		size uintptr
		want uintptr
	}{
		{"INPUT", unsafe.Sizeof(input{}), 40},
		{"MSG", unsafe.Sizeof(message{}), 48},
		{"MSLLHOOKSTRUCT", unsafe.Sizeof(mouseHookStruct{}), 32},
		{"MONITORINFO", unsafe.Sizeof(monitorInfo{}), 40},
		{"D2D1_RENDER_TARGET_PROPERTIES", unsafe.Sizeof(d2dRenderTargetProperties{}), 32},
		{"D2D1_HWND_RENDER_TARGET_PROPERTIES", unsafe.Sizeof(d2dHwndRenderTargetProperties{}), 24},
		{"D2D1_GRADIENT_STOP", unsafe.Sizeof(d2dGradientStop{}), 20},
		{"D2D1_LINEAR_GRADIENT_BRUSH_PROPERTIES", unsafe.Sizeof(d2dLinearGradient{}), 16},
		{"D2D1_RECT_F", unsafe.Sizeof(d2dRect{}), 16},
		{"D2D1_COLOR_F", unsafe.Sizeof(d2dColor{}), 16},
	} {
		if test.size != test.want {
			t.Errorf("%s 大小应为 %d 字节，实际 %d", test.name, test.want, test.size)
		}
	}
}

func TestInZoneUsesMonitorTopEdge(t *testing.T) {
	if !inZone(point{X: 100, Y: 0}) {
		t.Fatal("主屏最上方应属于触发区")
	}
	if inZone(point{X: 100, Y: 500}) {
		t.Fatal("屏幕中部不应触发")
	}
}

// 彩虹色标必须从左端 0 排到右端 1 且不透明，渐变才正好铺满整条线。
func TestRainbowStopsSpanFullWidth(t *testing.T) {
	for index := 1; index < len(rainbowStops); index++ {
		if rainbowStops[index].Position <= rainbowStops[index-1].Position {
			t.Fatalf("第 %d 个色标的位置没有递增", index)
		}
	}
	first, last := rainbowStops[0], rainbowStops[len(rainbowStops)-1]
	if first.Position != 0 || last.Position != 1 || first.Color.A != 1 || last.Color.A != 1 {
		t.Errorf("彩虹应从左端 0 铺到右端 1 且两端不透明")
	}
}
