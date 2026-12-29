package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	native "github.com/egoist/mygo/ui"
	"toolnest/internal/platform/browser"
)

func TestBrowserControls(t *testing.T) {
	a := fixture()
	a.state.Settings.Browser = browser.Default()
	c := New(a)
	tester := native.NewTester(c.render, 1180, 780)
	if err := tester.Click("浏览器显隐"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("启用浏览器显隐"); err != nil {
		t.Fatal(err)
	}
	if !waitForSaved(t, a, 1)[0].Browser.Enabled {
		t.Fatal("toggle not submitted")
	}
}

func TestBrowserPage(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
	}{{"light", 1180, 780, false}, {"narrow", 620, 520, true}} {
		a := fixture()
		a.state.Settings.Browser = browser.Default()
		a.state.Settings.Browser.Enabled = true
		a.state.Browser = browser.Status{Running: true, Hidden: 2}
		if size.dark {
			a.state.Settings.TextSize = "comfortable"
		}
		c := New(a)
		c.page = "browser"
		tester := native.NewTesterWith(c.render, size.width, size.height, native.TesterOptions{Dark: size.dark, Preferences: native.Preferences{TextScale: 1}})
		if bounds, ok := tester.Find("关于与更新"); !ok || bounds.Y+bounds.H > float32(size.height) {
			t.Fatal("clipped sidebar", bounds)
		}
		if !tester.HasText("已收起 2 个窗口") {
			t.Fatal("missing hidden count")
		}
		if dir := os.Getenv("TOOLNEST_UI_REVIEW_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(dir, "browser-"+size.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, tester.Image()); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if err := tester.Click("全部恢复"); err != nil || a.state.Browser.Hidden != 0 {
			t.Fatal("restore", err)
		}
	}
}
