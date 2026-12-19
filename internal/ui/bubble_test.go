package ui

import (
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
	"toolnest/internal/app"
)

// 更新页同时有「版本说明」和「更新错误详情」两个气泡触发按钮。
func newBubbleTester(reduceMotion bool) *native.Tester {
	actions := fixture()
	actions.state.Update = app.Update{State: "blocked", Available: "0.2.0", Error: "下载失败", Details: "校验和不一致"}
	controller := New(actions)
	controller.ShowUpdates()
	return native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{
		Dark: false, Preferences: native.Preferences{ReduceTransparency: true, ReduceMotion: reduceMotion},
	})
}

func TestInfoBubbleGrowsFromItsTriggerAndHandsOver(t *testing.T) {
	tester := newBubbleTester(false)
	anchor, ok := tester.Find("版本说明")
	if !ok {
		t.Fatal("release notes trigger missing")
	}
	if err := tester.Click("版本说明"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(40 * time.Millisecond)
	early, ok := tester.Find("关闭说明")
	if !ok {
		t.Fatal("bubble did not open from its trigger")
	}
	tester.Advance(600 * time.Millisecond)
	rest, ok := tester.Find("关闭说明")
	if !ok {
		t.Fatal("bubble left after settling")
	}
	// 气泡贴着触发按钮的左沿向下长出；入场时远端按钮离锚点更近、面板更小。
	if rest.Y < anchor.Y+anchor.H || rest.X+rest.W > 1180 {
		t.Fatalf("bubble is not below its trigger inside the window: %#v", rest)
	}
	if title, _ := tester.Find("版本说明 · 0.2.0"); title.X < anchor.X || title.X > anchor.X+24 {
		t.Fatalf("bubble does not start at its trigger's edge: title=%#v anchor=%#v", title, anchor)
	}
	if early.Y > rest.Y-8 || early.W > rest.W-8 {
		t.Fatalf("bubble did not grow from its trigger: early=%#v rest=%#v", early, rest)
	}
	// 另一个触发按钮接管：旧气泡收起，新气泡从它自己的按钮长出。
	if err := tester.Click("更新错误详情"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(600 * time.Millisecond)
	if tester.HasText("版本说明 · 0.2.0") || !tester.HasText("关闭详情") {
		t.Fatal("second trigger did not take over the bubble")
	}
	// 再点同一个按钮收起。
	if err := tester.Click("更新错误详情"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(300 * time.Millisecond)
	if tester.HasText("关闭详情") {
		t.Fatal("clicking the trigger again did not close the bubble")
	}
	// Esc 收起。
	if err := tester.Click("版本说明"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, native.KeyEscape)
	tester.Advance(300 * time.Millisecond)
	if tester.HasText("关闭说明") {
		t.Fatal("escape did not close the bubble")
	}

	// 窄窗口下靠近右边缘的触发按钮：气泡右对齐并收进窗口。
	narrow := newBubbleTester(false)
	narrow.SetSize(620, 780)
	if err := narrow.Click("更新错误详情"); err != nil {
		t.Fatal(err)
	}
	narrow.Advance(600 * time.Millisecond)
	if close, ok := narrow.Find("关闭详情"); !ok || close.X < 8 || close.X+close.W > 620 {
		t.Fatalf("bubble left the narrow window: %#v", close)
	}
}

func TestInfoBubbleLandsAtOnceWithReducedMotion(t *testing.T) {
	tester := newBubbleTester(true)
	if err := tester.Click("版本说明"); err != nil {
		t.Fatal(err)
	}
	direct, ok := tester.Find("关闭说明")
	if !ok {
		t.Fatal("bubble did not open")
	}
	tester.Advance(600 * time.Millisecond)
	if rest, _ := tester.Find("关闭说明"); rest != direct {
		t.Fatalf("reduced motion did not land at once: %#v vs %#v", direct, rest)
	}
}
