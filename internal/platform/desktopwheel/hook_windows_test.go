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
