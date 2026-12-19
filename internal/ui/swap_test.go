package ui

import (
	"image/color"
	"testing"
	"time"

	"toolnest/internal/app"

	native "github.com/egoist/mygo/ui"
)

// 数字与状态反馈：计数和状态文字变化时淡换，下载进度平滑推进，下载数字不抖宽度。

func luma(pixel color.RGBA) int {
	return (int(pixel.R)*299 + int(pixel.G)*587 + int(pixel.B)*114) / 1000
}

func textBox(t *testing.T, tester *native.Tester, text string) native.Rect {
	t.Helper()
	box, ok := tester.Find(text)
	if !ok {
		t.Fatalf("text %q not found", text)
	}
	return box
}

// darkest 返回区域内最深的像素亮度（0–255）：文字越实数值越低。
func darkest(t *testing.T, tester *native.Tester, box native.Rect) int {
	t.Helper()
	frame := tester.Image()
	bounds := frame.Bounds()
	lowest := 255
	for y := max(int(box.Y), bounds.Min.Y); y < min(int(box.Y+box.H), bounds.Max.Y); y++ {
		for x := max(int(box.X), bounds.Min.X); x < min(int(box.X+box.W), bounds.Max.X); x++ {
			if value := luma(frame.RGBAAt(x, y)); value < lowest {
				lowest = value
			}
		}
	}
	return lowest
}

// inkRight 返回文字区域内最靠右的墨迹位置，用来比较整行文字的宽度。
func inkRight(t *testing.T, tester *native.Tester, box native.Rect) int {
	t.Helper()
	frame := tester.Image()
	bounds := frame.Bounds()
	right := -1
	for y := max(int(box.Y), bounds.Min.Y); y < min(int(box.Y+box.H), bounds.Max.Y); y++ {
		for x := max(int(box.X), bounds.Min.X); x < min(int(box.X+box.W), bounds.Max.X); x++ {
			if luma(frame.RGBAAt(x, y)) < 170 {
				right = max(right, x)
			}
		}
	}
	if right < 0 {
		t.Fatal("no text ink found")
	}
	return right
}

// progressFill 量出进度条已填充的比例。
func progressFill(t *testing.T, tester *native.Tester) float32 {
	t.Helper()
	box, ok := tester.Find("更新下载进度")
	if !ok {
		t.Fatal("progress bar not found")
	}
	frame := tester.Image()
	y := int(box.Y + box.H/2)
	filled, total := 0, 0
	for x := int(box.X); x < int(box.X+box.W); x++ {
		pixel := frame.RGBAAt(x, y)
		total++
		if pixel.B > pixel.R+25 && pixel.R < 150 {
			filled++
		}
	}
	return float32(filled) / float32(total)
}

func TestSwapTextCrossFadesAndLands(t *testing.T) {
	// 淡换前后字形不同，不能拿“甲”的最深像素当“乙”完全不透明时的基准。
	reference := func(text string) int {
		tester := native.NewTesterWith(func(context *native.Context) {
			native.Row(context).Padding(20).Children(func() { swapText(context, "status", text) })
		}, 400, 120, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: true}})
		tester.Frame()
		return darkest(t, tester, textBox(t, tester, text))
	}
	targetRest := reference("乙")
	for _, reduceMotion := range []bool{false, true} {
		text := "甲"
		view := func(context *native.Context) {
			native.Row(context).Padding(20).Children(func() { swapText(context, "status", text) })
		}
		tester := native.NewTesterWith(view, 400, 120, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
		tester.Frame()
		text = "乙"
		tester.Frame()
		if reduceMotion {
			if early := darkest(t, tester, textBox(t, tester, text)); early > targetRest+5 {
				t.Fatalf("reduce motion must land at once: early=%d target=%d", early, targetRest)
			}
			continue
		}
		tester.Advance(50 * time.Millisecond)
		early := darkest(t, tester, textBox(t, tester, text))
		// 50ms 时既不是瞬间替换（与静止一样实），也不是空白（还没开始淡入）。
		if early < targetRest+40 || early > targetRest+120 {
			t.Fatalf("text should be mid-fade at 50ms: early=%d target=%d", early, targetRest)
		}
		tester.Advance(400 * time.Millisecond)
		if settled := darkest(t, tester, textBox(t, tester, text)); settled > targetRest+5 {
			t.Fatalf("text should land at full opacity: settled=%d target=%d", settled, targetRest)
		}
	}
}

func TestHomeCountsCrossFadeOnChange(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		actions := fixture()
		controller := New(actions)
		tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
		tester.Frame()
		rest := darkest(t, tester, textBox(t, tester, "3 项"))
		actions.state.User.Entries = append(actions.state.User.Entries, app.Entry{Index: 4, Text: "C:\\Two"})
		tester.Frame()
		if reduceMotion {
			if early := darkest(t, tester, textBox(t, tester, "4 项")); early > rest+5 {
				t.Fatalf("reduce motion must land at once: early=%d rest=%d", early, rest)
			}
			continue
		}
		tester.Advance(50 * time.Millisecond)
		early := darkest(t, tester, textBox(t, tester, "4 项"))
		if early < rest+15 {
			t.Fatalf("count should be mid-fade at 50ms: early=%d rest=%d", early, rest)
		}
		tester.Advance(400 * time.Millisecond)
		if settled := darkest(t, tester, textBox(t, tester, "4 项")); settled > rest+5 {
			t.Fatalf("count should land at full opacity: settled=%d rest=%d", settled, rest)
		}
	}
}

func TestUpdateProgressEasesAndSettles(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		actions := fixture()
		controller := New(actions)
		actions.state.Update = app.Update{State: "downloading", NetworkPhase: "downloading", Progress: 0.2, Downloaded: 2 << 20, Total: 10 << 20, BytesPerSecond: 1 << 20}
		controller.ShowUpdates()
		tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
		tester.Frame()
		actions.state.Update.Progress, actions.state.Update.Downloaded = 0.6, 6<<20
		tester.Frame()
		first := progressFill(t, tester)
		tester.Advance(40 * time.Millisecond)
		second := progressFill(t, tester)
		tester.Advance(1200 * time.Millisecond)
		settled := progressFill(t, tester)
		if settled < 0.58 || settled > 0.62 {
			t.Fatalf("progress should settle at 0.6: %.3f", settled)
		}
		if reduceMotion {
			if first < 0.58 || first > 0.62 {
				t.Fatalf("reduce motion must land at once: %.3f", first)
			}
			continue
		}
		if first < 0.18 || first > 0.22 {
			t.Fatalf("progress should not jump on the change frame: %.3f", first)
		}
		if second <= first+0.03 || second >= settled-0.03 {
			t.Fatalf("progress should glide toward the target: first=%.3f second=%.3f settled=%.3f", first, second, settled)
		}
		if tester.FramePending() {
			t.Fatal("progress must stop asking for frames once it settles")
		}
	}
}

func TestDownloadMessageKeepsWidthWhileDigitsChange(t *testing.T) {
	actions := fixture()
	controller := New(actions)
	controller.ShowUpdates()
	tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{})
	update := func(progress float64, downloaded int64, rate float64) {
		actions.state.Update = app.Update{State: "downloading", NetworkPhase: "downloading", Progress: progress, Downloaded: downloaded, Total: 888 << 20, BytesPerSecond: rate}
		tester.Frame()
	}
	update(0.11, 11<<20, 1.1*float64(1<<20))
	first := inkRight(t, tester, textBox(t, tester, "11% · 11.0 MB / 888.0 MB · 1.1 MB/s"))
	update(0.88, 88<<20, 8.8*float64(1<<20))
	second := inkRight(t, tester, textBox(t, tester, "88% · 88.0 MB / 888.0 MB · 8.8 MB/s"))
	if first-second > 1 || second-first > 1 {
		t.Fatalf("download message width changed with its digits: first=%d second=%d", first, second)
	}
}
