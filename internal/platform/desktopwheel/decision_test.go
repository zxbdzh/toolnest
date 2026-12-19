package desktopwheel

import (
	"bytes"
	"math"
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

func TestBandVisible(t *testing.T) {
	clear := BandState{Hint: true, InZone: true}
	for _, test := range []struct {
		name  string
		state BandState
		want  bool
	}{
		{"刚进入触发区", clear, true},
		{"提示开关关闭", BandState{InZone: true}, false},
		{"不在触发区", BandState{Hint: true}, false},
		{"按住鼠标键", BandState{Hint: true, InZone: true, Button: true}, false},
		{"管理员窗口", BandState{Hint: true, InZone: true, Blocked: true}, false},
		{"停住未满 2 秒", BandState{Hint: true, InZone: true, Idle: BandIdle - time.Millisecond}, true},
		{"停住满 2 秒", BandState{Hint: true, InZone: true, Idle: BandIdle}, false},
	} {
		if got := BandVisible(test.state); got != test.want {
			t.Errorf("%s: 得到 %v，应为 %v", test.name, got, test.want)
		}
	}
}

func TestBandAlpha(t *testing.T) {
	for _, test := range []struct {
		name    string
		from    float64
		want    bool
		elapsed time.Duration
		expect  float64
	}{
		{"淡入到一半", 0, true, bandFadeIn / 2, 0.5},
		{"淡入完成", 0, true, bandFadeIn, 1},
		{"淡出到一半", 1, false, bandFadeOut / 2, 0.5},
		{"淡出完成", 1, false, bandFadeOut, 0},
		{"淡出途中重新进入", 0.5, true, bandFadeIn / 2, 0.75},
	} {
		if got := BandAlpha(test.from, test.want, test.elapsed); math.Abs(got-test.expect) > 1e-9 {
			t.Errorf("%s: 得到 %v，应为 %v", test.name, got, test.expect)
		}
	}
}

func TestBandPulse(t *testing.T) {
	rise := float64(bandPulseRise) / float64(bandPulsePeriod)
	for _, test := range []struct {
		name    string
		elapsed time.Duration
		expect  float64
	}{
		{"刚出现时最暗", 0, 0},
		{"亮起结束时最亮", bandPulseRise, 1},
		{"周期过半时已暗到一多半", bandPulsePeriod / 2, 1 - (0.5-rise)/(1-rise)},
		{"一个周期后回到最暗", bandPulsePeriod, 0},
		{"多个周期后仍在同一相位", 5*bandPulsePeriod + bandPulseRise, 1},
	} {
		if got := BandPulse(test.elapsed); math.Abs(got-test.expect) > 1e-9 {
			t.Errorf("%s: 得到 %v，应为 %v", test.name, got, test.expect)
		}
	}
}
