package desktopwheel

import (
	"bytes"
	"testing"
	"time"
)

func guid(value byte) []byte { return bytes.Repeat([]byte{value}, guidSize) }

func TestDecide(t *testing.T) {
	desktops := append(append(guid(1), guid(2)...), guid(3)...)
	for _, test := range []struct {
		name              string
		delta             int
		sinceLast         time.Duration
		desktops, current []byte
		want              int
	}{
		{"下滚到下一个", -120, time.Second, desktops, guid(2), 1},
		{"上滚到上一个", 120, time.Second, desktops, guid(2), -1},
		{"最后一个下滚绕回第一个", -120, time.Second, desktops, guid(3), -2},
		{"第一个上滚绕回最后一个", 120, time.Second, desktops, guid(1), 2},
		{"冷却期内忽略", -120, Cooldown - time.Millisecond, desktops, guid(2), 0},
		{"读不到列表只走一步", -120, time.Second, nil, nil, 1},
		{"找不到当前桌面只走一步", 120, time.Second, desktops, guid(9), -1},
		{"只有一个桌面不切换", -120, time.Second, guid(1), guid(1), 0},
		{"列表长度不整除视为不可用", -120, time.Second, append(guid(1), 2), guid(1), 1},
		{"水平滚动不切换", 0, time.Second, desktops, guid(2), 0},
	} {
		if got := Decide(test.delta, test.sinceLast, test.desktops, test.current); got != test.want {
			t.Errorf("%s: 得到 %d，应为 %d", test.name, got, test.want)
		}
	}
}

func TestLoopAvailable(t *testing.T) {
	desktops := append(guid(1), guid(2)...)
	for _, test := range []struct {
		name              string
		desktops, current []byte
		want              bool
	}{
		{"列表含当前桌面", desktops, guid(2), true},
		{"读不到列表", nil, nil, false},
		{"找不到当前桌面", desktops, guid(9), false},
		{"只有一个桌面", guid(1), guid(1), false},
	} {
		if got := LoopAvailable(test.desktops, test.current); got != test.want {
			t.Errorf("%s: 得到 %v，应为 %v", test.name, got, test.want)
		}
	}
}
