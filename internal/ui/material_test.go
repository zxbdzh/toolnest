package ui

import (
	"image/color"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
)

func TestControlPressCancelsAndCommitsOnlyOnRelease(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		name := "animated"
		if reduceMotion {
			name = "reduce-motion"
		}
		t.Run(name, func(t *testing.T) {
			committed := 0
			tester := native.NewTesterWith(func(context *native.Context) {
				theme := refinedTheme(native.LightTheme())
				context.SetTheme(&theme)
				native.Column(context).Padding(24).Children(func() {
					if primaryButton(context, "保存", controlOptions{key: "save"}).Clicked() {
						committed++
					}
				})
			}, 320, 140, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
			bounds, exists := tester.Find("保存")
			if !exists {
				t.Fatal("primary control missing")
			}
			x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
			tester.Press(x, y)
			tester.Advance(75 * time.Millisecond)
			if committed != 0 {
				t.Fatal("press feedback committed before release")
			}
			tester.Release(300, 120)
			tester.Advance(240 * time.Millisecond)
			if committed != 0 {
				t.Fatal("releasing outside the control did not cancel")
			}
			// 在回弹结束前重新按下，验证可中断反馈不会吞掉或重复提交操作。
			tester.Press(x, y)
			tester.Advance(30 * time.Millisecond)
			tester.Release(x, y)
			tester.Advance(30 * time.Millisecond)
			if committed != 1 {
				t.Fatalf("expected exactly one release action, got %d", committed)
			}
		})
	}
}

func TestSnapshotSelectionKeepsFullThemeAndAccessibleControls(t *testing.T) {
	controller := New(fixture())
	controller.page, controller.tab = "path", 1
	tester := native.NewTester(controller.render, 1180, 780)
	for _, label := range []string{"查看快照 snapshot-1", "恢复快照…"} {
		if button, exists := tester.AccessByRole(native.RoleButton, label); !exists || button.Disabled {
			t.Fatalf("snapshot action lost behind list styling: %s", label)
		}
	}
	// 平时不显示复选框；进入「选择多份」后才有勾选框和删除入口。
	if err := tester.Click("选择多份"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("选择快照 snapshot-1"); err != nil {
		t.Fatal(err)
	}
	if checkbox, exists := tester.AccessByRole(native.RoleCheckBox, "选择快照 snapshot-1"); !exists || !checkbox.Checked {
		t.Fatal("inset selection styling hid checkbox state")
	}
	if controller.renderTheme().Accent.A != 255 {
		t.Fatal("list-only accent override leaked into the application theme")
	}
}

func TestGlassMaterialSamplesBackdropAndHonorsAccessibility(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, preferences := range []native.Preferences{{}, {ReduceTransparency: true}, {HighContrast: true}, {ReduceTransparency: true, HighContrast: true}} {
			render := func(background native.Color) color.RGBA {
				tester := native.NewTesterWith(func(context *native.Context) {
					source := native.LightTheme()
					if dark {
						source = native.DarkTheme()
					}
					theme := refinedTheme(source)
					context.SetTheme(&theme)
					context.Root().Background(background)
					glassSurface(native.Box(context).Fill(), 0)
				}, 240, 120, native.TesterOptions{Dark: dark, Preferences: preferences})
				return tester.Image().RGBAAt(120, 60)
			}
			blue, warm := render(native.Hex("#335c88")), render(native.Hex("#88664c"))
			if preferences.ReduceTransparency {
				if blue != warm || blue.A != 255 {
					t.Fatalf("reduce transparency fallback depends on backdrop: dark=%v preferences=%+v", dark, preferences)
				}
			} else if blue == warm {
				t.Fatalf("glass stopped sampling its actual backdrop: dark=%v", dark)
			}
		}
	}
}

func TestReducedTransparencyMakesGlassOpaque(t *testing.T) {
	for _, dark := range []bool{false, true} {
		source := native.LightTheme()
		if dark {
			source = native.DarkTheme()
		}
		theme := refinedTheme(source)
		render := func(reduceTransparency bool) color.RGBA {
			controller := New(fixture())
			tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{
				Dark: dark, Preferences: native.Preferences{ReduceTransparency: reduceTransparency},
			})
			item, exists := tester.Find("快照")
			if !exists {
				t.Fatal("sidebar item missing")
			}
			// 取导航项下方的空隙，只比较玻璃本身，不碰选中底和文字。
			return tester.Image().RGBAAt(int(item.X+item.W/2), int(item.Y+item.H+3))
		}
		glassy, opaque := render(false), render(true)
		if opaque != (color.RGBA{R: theme.Surface.R, G: theme.Surface.G, B: theme.Surface.B, A: 255}) {
			t.Fatalf("reduce transparency did not fall back to the opaque surface: dark=%v got=%v want=%v", dark, opaque, theme.Surface)
		}
		if glassy == opaque {
			t.Fatalf("glass over the ambient backdrop is indistinguishable from the opaque fallback: dark=%v", dark)
		}
	}
}

func TestGlassActuallyBlursContent(t *testing.T) {
	render := func(paint func(painter *native.Painter)) color.RGBA {
		tester := native.NewTesterWith(func(context *native.Context) {
			theme := refinedTheme(native.LightTheme())
			context.SetTheme(&theme)
			native.Row(context).Fill().Draw(func(painter *native.Painter, bounds native.Rect) { paint(painter) }).Children(func() {
				glassSurface(native.Box(context).Fill(), 0)
			})
		}, 240, 120, native.TesterOptions{})
		return tester.Image().RGBAAt(119, 60)
	}
	solid := func(c native.Color) func(*native.Painter) {
		return func(painter *native.Painter) { painter.Fill(native.Rect{X: 0, Y: 0, W: 240, H: 120}, c, 0) }
	}
	edge := render(func(painter *native.Painter) {
		painter.Fill(native.Rect{X: 0, Y: 0, W: 120, H: 120}, native.Hex("#ffffff"), 0)
		painter.Fill(native.Rect{X: 120, Y: 0, W: 120, H: 120}, native.Hex("#000000"), 0)
	})
	white, black := render(solid(native.Hex("#ffffff"))), render(solid(native.Hex("#000000")))
	if edge == white || edge == black {
		t.Fatalf("glass did not blur its backdrop at the edge: edge=%v white=%v black=%v", edge, white, black)
	}
}

func TestScrollingSoftensBackdropBehindToolbar(t *testing.T) {
	for _, dark := range []bool{false, true} {
		controller := New(fixture())
		controller.page, controller.tab, controller.systemDark = "path", 3, dark
		controller.synchronize()
		// 用同一对明暗底对比透过率，采样点避开标题、按钮和折射边。
		contrast := func(scrollY float32) int {
			sample := func(background native.Color) int {
				tester := native.NewTesterWith(func(context *native.Context) {
					context.SetTheme(controller.renderTheme())
					context.Root().Background(background)
					controller.topbar(context, 680, scrollY)
				}, 680, 120, native.TesterOptions{Dark: dark})
				return int(tester.Image().RGBAAt(340, 34).R)
			}
			return sample(native.Hex("#ffffff")) - sample(native.Hex("#000000"))
		}
		rest, scrolled := contrast(0), contrast(140)
		controller.localError = "读取 PATH 失败"
		withNotice := contrast(140)
		if scrolled <= 0 || scrolled*4 > rest || withNotice < rest/2 {
			t.Fatalf("只应在正文经过顶栏时降低对比度：dark=%v 顶部=%d 滚动=%d 反馈占位=%d", dark, rest, scrolled, withNotice)
		}
	}
}

func TestGlassShellKeepsNavigationAndActionsClickable(t *testing.T) {
	for _, width := range []int{620, 1180} {
		for _, preferences := range []native.Preferences{{}, {ReduceMotion: true}, {ReduceTransparency: true}, {HighContrast: true}} {
			controller := New(fixture())
			tester := native.NewTesterWith(controller.render, width, 780, native.TesterOptions{Preferences: preferences})
			// 环境色场虽然在布局树里是全屏节点，也不能遮挡正常页面的鼠标命中。
			if err := tester.Click("应用设置"); err != nil {
				t.Fatal(err)
			}
			if controller.page != "settings" || !tester.HasText("字号") {
				t.Fatalf("ambient backdrop blocked settings at width %d", width)
			}
			if err := tester.Click("快照"); err != nil {
				t.Fatal(err)
			}
			if controller.page != "path" || controller.tab != 1 {
				t.Fatalf("ambient backdrop blocked snapshots at width %d", width)
			}
			if err := tester.Click("选择多份"); err != nil {
				t.Fatal(err)
			}
			if checkbox, exists := tester.AccessByRole(native.RoleCheckBox, "选择快照 snapshot-1"); !exists || checkbox.Disabled {
				t.Fatal("frosted list lost its independent checkbox")
			}
		}
	}
}

func TestNavigationMotionRemainsInterruptibleWithoutDelayingPageChange(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		controller := New(fixture())
		tester := native.NewTesterWith(controller.render, 1180, 780, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
		if err := tester.Click("快照"); err != nil {
			t.Fatal(err)
		}
		if controller.page != "path" || controller.tab != 1 || !tester.HasText("选择多份") {
			t.Fatal("page change waited for the navigation animation")
		}
		tester.Advance(60 * time.Millisecond)
		if err := tester.Click("概览"); err != nil {
			t.Fatal(err)
		}
		tester.Advance(30 * time.Millisecond)
		if err := tester.Click("自动备份"); err != nil {
			t.Fatal(err)
		}
		tester.Advance(400 * time.Millisecond)
		if controller.page != "path" || controller.tab != 2 || !tester.HasText("当前计划") {
			t.Fatal("interrupted navigation animation restored an outdated page")
		}
	}
}

func TestHouseTransitionsUseInterruptibleSprings(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		var color, motion native.ElementTransition
		tester := native.NewTesterWith(func(context *native.Context) {
			color, motion = colorTransition(context), motionTransition(context)
		}, 64, 64, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduceMotion}})
		tester.Frame()
		if reduceMotion {
			if color.Duration != -1 || motion.Duration != -1 || color.Animation != nil || motion.Animation != nil {
				t.Fatalf("reduce motion must land at once: color=%+v motion=%+v", color, motion)
			}
			continue
		}
		for name, transition := range map[string]native.ElementTransition{"color": color, "motion": motion} {
			if transition.Animation == nil || transition.Animation.Duration != 0 || transition.Animation.Spring.Duration <= 0 {
				t.Fatalf("%s transition is not an interruptible spring: %+v", name, transition.Animation)
			}
		}
	}
}

func TestNavigationSelectionStretchesInFlightAndSettles(t *testing.T) {
	// 选中底是玻璃卡上的白色胶囊：取条目右侧没有文字的一列，按亮度量出它的上下沿。
	measure := func(tester *native.Tester) (top, height int) {
		item, exists := tester.Find("关于与更新")
		if !exists {
			t.Fatal("sidebar item missing")
		}
		frame := tester.Image()
		x := int(item.X + item.W*0.85)
		first, last := -1, -1
		for y := range frame.Bounds().Dy() {
			// 选中底是浅蓝胶囊（#e7eeff 叠在卡上）：蓝通道接近满值、红通道明显低于白卡和窗口底。
			if pixel := frame.RGBAAt(x, y); pixel.B >= 250 && pixel.R <= 240 {
				if first < 0 {
					first = y
				}
				last = y
			}
		}
		if first < 0 {
			t.Fatal("selection pill not found")
		}
		return first, last - first + 1
	}
	// 减少动态效果时直接到位，给出静止时选中底的位置和高度。
	direct := native.NewTesterWith(New(fixture()).render, 1180, 780, native.TesterOptions{
		Dark: false, Preferences: native.Preferences{ReduceTransparency: true, ReduceMotion: true},
	})
	if err := direct.Click("关于与更新"); err != nil {
		t.Fatal(err)
	}
	wantTop, wantHeight := measure(direct)
	if wantHeight != int(navItemHeight) {
		t.Fatalf("reduce motion did not land the selection at once: top=%d height=%d want %d", wantTop, wantHeight, int(navItemHeight))
	}
	tester := native.NewTesterWith(New(fixture()).render, 1180, 780, native.TesterOptions{
		Dark: false, Preferences: native.Preferences{ReduceTransparency: true},
	})
	if err := tester.Click("关于与更新"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(40 * time.Millisecond)
	if _, height := measure(tester); height < wantHeight+8 {
		t.Fatalf("selection did not stretch while moving: %d (rest %d)", height, wantHeight)
	}
	tester.Advance(600 * time.Millisecond)
	if top, height := measure(tester); top != wantTop || height != wantHeight {
		t.Fatalf("selection did not settle where reduce motion lands it: top=%d height=%d want %d/%d", top, height, wantTop, wantHeight)
	}
}
