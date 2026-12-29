package ui

import (
	native "github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"toolnest/internal/ime"
)

type demoInput struct {
	v     ime.View
	calls []string
}

func (d *demoInput) View() ime.View { return d.v }
func (d *demoInput) Start(name, arg string) bool {
	d.calls = append(d.calls, name)
	if name == "ack-startup" {
		d.v.AskStartup = false
	}
	return true
}
func (d *demoInput) Answer(id uint64, s string) bool {
	d.calls = append(d.calls, "answer")
	return id == d.v.PromptID
}
func TestIMEPage(t *testing.T) {
	a := fixture()
	c := New(a)
	d := &demoInput{v: ime.View{Available: true}}
	c.input.tool = d
	tt := native.NewTester(c.render, 1000, 700)
	if err := tt.Click("输入法同步"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if c.page != "ime" || !tt.HasText("开始安装") || len(d.calls) > 0 {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("开始安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if c.modal != "ime-install" || len(d.calls) > 0 {
		t.Fatal("install without confirmation")
	}
	if err := tt.Click("确认安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(d.calls) != 1 || d.calls[0] != "install" {
		t.Fatal(d.calls)
	}
	d.v.Installed = true
	d.v.Wanxiang = true
	tt.Frame()
	if !tt.HasText("尚未配置 GitHub App") || tt.HasText("开启同步") {
		t.Fatal(tt.Texts())
	}
	d.v.Legacy = true
	tt.Frame()
	if !tt.HasText("验证并接管") {
		t.Fatal(tt.Texts())
	}
	d.v.Legacy = false
	d.v.Enabled = true
	d.v.Authorized = true
	d.v.Repository = "demo/words"
	d.v.AskStartup = true
	tt.Frame()
	if c.modal != "ime-startup" {
		t.Fatal("startup prompt")
	}
	if err := tt.Click("暂不"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(savedSettings(a)) != 0 {
		t.Fatal("unexpected startup change")
	}
	if err := tt.Click("暂停同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if c.modal != "ime-pause" {
		t.Fatal("confirmation missing")
	}
	if err := tt.Click("确认暂停"); err != nil {
		t.Fatal(err)
	}
	if d.calls[len(d.calls)-1] != "pause" || len(savedSettings(a)) != 0 {
		t.Fatal("changed unrelated settings")
	}
}

func TestIMEComponentControls(t *testing.T) {
	c := New(fixture())
	d := &demoInput{v: ime.View{Available: true, Installed: true, Wanxiang: true, CanUpdate: true}}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 1000, 700)
	tt.Advance(time.Second)
	toggle, ok := tt.AccessByRole(native.RoleSwitch, "空闲时更新万象")
	if !ok || !toggle.Disabled || !tt.HasText("验证组件") || tt.HasText("检查更新") {
		t.Fatal("未验证的方案不能直接更新", tt.Texts())
	}
	d.v.Managed, d.v.Auto, d.v.Component = true, true, "18.4.3"
	tt.Frame()
	toggle, ok = tt.AccessByRole(native.RoleSwitch, "空闲时更新万象")
	if !ok || toggle.Disabled || !toggle.Checked {
		t.Fatal("已验证设备应沿用原有开关，不要求 GitHub 授权", toggle)
	}
	tt.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
	if len(d.calls) != 1 || d.calls[0] != "auto-off" {
		t.Fatal(d.calls)
	}
	d.v.Auto = false
	tt.Frame()
	if err := tt.Click("检查更新"); err != nil || len(d.calls) != 2 || d.calls[1] != "check" {
		t.Fatal("关闭自动更新后仍可手动检查", err, d.calls)
	}
}

func manualDeployView() ime.View {
	return ime.View{Available: true, Installed: true, Busy: "安装输入法", Prompt: "deploy", PromptID: 7,
		Message:  "自动部署未能启动（0xc0000142），万象文件已就位。",
		Question: "按 Win 搜索并打开【终末地】重新部署。等维护结束后，回来检查部署结果。"}
}

func TestIMEManualDeploy(t *testing.T) {
	c := New(fixture())
	d := &demoInput{v: manualDeployView()}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 620, 520)
	if err := tt.Click("检查部署结果"); err != nil || len(d.calls) != 1 || d.calls[0] != "answer" {
		t.Fatal("manual check must answer the pending prompt, not start a new install", err, d.calls)
	}
}
func TestIMEViews(t *testing.T) {
	dir := os.Getenv("TOOLNEST_IME_SHOTS")
	if dir != "" {
		if !filepath.IsAbs(dir) {
			t.Fatal("absolute review dir required")
		}
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for _, scene := range []string{"new", "manual-deploy", "manual-deploy-narrow", "sync", "narrow", "handoff", "authorize", "conflict", "download", "startup", "passphrase"} {
		a := fixture()
		c := New(a)
		v := ime.View{Available: true, Installed: true, Wanxiang: true, CanAuthorize: true, CanUpdate: true, Managed: true, Auto: true, Component: "18.4.3"}
		w, h := 1000, 700
		switch scene {
		case "manual-deploy", "manual-deploy-narrow":
			v = manualDeployView()
			if scene == "manual-deploy-narrow" {
				w, h = 620, 520
				a.state.Settings.TextSize = "comfortable"
				a.state.Settings.Theme = "dark"
			}
		case "new":
			v = ime.View{Available: true}
		case "narrow":
			w, h = 620, 520
			a.state.Settings.TextSize = "comfortable"
			v.Legacy = true
		case "handoff":
			v.Legacy = true
			v.Managed = false
			v.Auto = false
		case "authorize":
			v.Code = "TEST-ONLY"
			v.Busy = "开启词库同步"
			v.Message = "在 GitHub 输入设备码并确认授权"
		case "conflict":
			v.Issue = "组件更新已暂停，以下文件与原版不同：wanxiang.schema.yaml"
		case "download":
			v.Busy = "安装输入法"
			v.Source = "万象官方 CNB"
			v.Message = "正在下载简体语法模型"
			v.Speed = 5 << 20
			v.Total = 383997996
			v.Received = 158 << 20
			v.Wanxiang = false
		case "passphrase":
			v.Prompt = "passphrase"
			v.PromptID = 4
			v.Question = "输入加密口令（至少 16 个字符）："
			v.Busy = "开启词库同步"
		default:
			v.Enabled = true
			v.Authorized = true
			v.Repository = "demo/words"
			v.LastSync = "2026-12-29 09:15"
			v.AskStartup = scene == "startup"
			a.state.Settings.Theme = "dark"
		}
		c.input.tool = &demoInput{v: v}
		c.page = "ime"
		tt := native.NewTester(c.render, w, h)
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText("输入法同步") {
			t.Fatal(scene, tt.Texts())
		}
		if r, ok := tt.Find("关于与更新"); !ok || r.Y+r.H > float32(h) {
			t.Fatalf("navigation clipped: %s %v", scene, r)
		}
		if dir != "" {
			f, e := os.Create(filepath.Join(dir, scene+".png"))
			if e != nil {
				t.Fatal(e)
			}
			if e = png.Encode(f, tt.Image()); e != nil {
				t.Fatal(e)
			}
			if e = f.Close(); e != nil {
				t.Fatal(e)
			}
		}
	}
}
