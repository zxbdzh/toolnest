package ui

import (
	"strings"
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
	// 短说明的位移也更短，按离锚点的距离和按钮宽度判断缩放，不绑定正文行数。
	bottom := anchor.Y + anchor.H
	if early.Y-bottom > (rest.Y-bottom)*0.95 || early.W > rest.W*0.95 {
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
}

func TestInfoBubblesKeepActionsInsideMinimumWindow(t *testing.T) {
	for _, tc := range []struct{ trigger, close string }{
		{"更新错误详情", "关闭详情"}, {"版本说明", "关闭说明"},
	} {
		actions := fixture()
		actions.state.Settings.TextSize = "comfortable"
		actions.state.Update = app.Update{
			State: "blocked", Available: "0.2.0", Error: "新版启动失败", SourceURL: "https://example.invalid/releases",
			Details: strings.Repeat("更新详情\n", 32), Notes: strings.Repeat("- 改善窄窗布局。\n", 32) + "最后一条说明",
		}
		controller := New(actions)
		controller.ShowUpdates()
		tester := native.NewTester(controller.render, 620, 520)
		if err := tester.Click(tc.trigger); err != nil {
			t.Fatal(err)
		}
		tester.Advance(600 * time.Millisecond)
		if tc.trigger == "更新错误详情" {
			if err := tester.Click("复制完整内容"); err != nil || len(actions.copied) != 1 || !strings.HasSuffix(actions.copied[0], actions.state.Update.Details) {
				t.Fatalf("窄窗应能复制未截断的详情：%v", err)
			}
		} else {
			first, ok := tester.Find("• 改善窄窗布局。")
			if !ok || first.H < 15 {
				t.Fatalf("版本说明首行不可读：%+v", first)
			}
			tester.Scroll(first.X+12, first.Y+8, 0, 1200)
			tester.Frame()
			if last, ok := tester.Find("最后一条说明"); !ok || last.H < 15 {
				t.Fatalf("无法滚到最后一条说明：%+v", last)
			}
		}
		b, ok := tester.Find(tc.close)
		if !ok || b.X < 8 || b.Y < 8 || b.X+b.W > 612 || b.Y+b.H > 512 || b.H < controlHeight-1 {
			t.Fatalf("%s 不应被窗口截断或压扁：%+v", tc.close, b)
		}
		if err := tester.Click(tc.close); err != nil || controller.bubbleOpen {
			t.Fatalf("%s 无法关闭：%v", tc.close, err)
		}
	}
}

func longRestoreResult() *app.OperationResult {
	return &app.OperationResult{
		Operation: "恢复 PATH", Title: "已恢复用户 PATH", Outcome: "partial", SnapshotID: "snapshot-1", ProtectionID: "protection",
		Message: "已恢复用户 PATH，系统 PATH 保持原样。", Details: strings.Repeat("系统 PATH 写入失败。\n", 20),
		Scopes: []app.ScopeResult{{Name: "用户 PATH", Status: "已恢复"}, {Name: "系统 PATH", Status: "未写入"}},
	}
}

func TestRecordBubbleKeepsActionsVisibleWithLongDetails(t *testing.T) {
	actions := fixture()
	actions.state.Settings.TextSize = "comfortable"
	result := longRestoreResult()
	actions.state.Records = []app.Record{{At: "09:00"}, {At: "10:00"}, {At: "11:00", Operation: result.Operation, Result: result}}
	controller := New(actions)
	controller.page, controller.tab = "path", 3
	tester := native.NewTester(controller.render, 620, 520)
	if err := tester.Click("查看记录 11:00 恢复 PATH"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(600 * time.Millisecond)
	message, ok := tester.Find(result.Message)
	if !ok || message.H < 15 {
		t.Fatalf("结果正文不可读：%+v", message)
	}
	tester.Scroll(message.X+12, message.Y+8, 0, 600)
	tester.Frame()
	if body, ok := tester.Find(result.Details); !ok || body.H < 32 {
		t.Fatalf("滚动后仍看不全错误详情：%+v", body)
	}
	for _, label := range []string{"查看保护快照", "撤回这次恢复…", "重新预览恢复", "复制结果", "关闭结果"} {
		b, ok := tester.Find(label)
		if !ok || b.X < 8 || b.X+b.W > 612 || b.Y < 8 || b.Y+b.H > 512 || b.H < controlHeight-1 {
			t.Fatalf("%s 在长记录里不可见：%+v", label, b)
		}
	}
	if err := tester.Click("关闭结果"); err != nil || controller.bubbleOpen {
		t.Fatalf("无法关闭记录：%v", err)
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
