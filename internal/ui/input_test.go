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
	d.v.Enabled, d.v.SyncWanxiang = true, true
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

func TestIMEIceControls(t *testing.T) {
	c := New(fixture())
	d := &demoInput{v: ime.View{Available: true, Installed: true, RimeIce: true, CanAuthorize: true}}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 1000, 700)
	if !tt.HasText("开启同步") || !tt.HasText("雾凇拼音") || tt.HasText("验证组件") || tt.HasText("空闲时更新万象") {
		t.Fatal("仅部署雾凇时应可同步", tt.Texts())
	}
	d.v.Wanxiang, d.v.Enabled, d.v.Authorized, d.v.SyncWanxiang = true, true, true, true
	d.v.Repository = "demo/words"
	tt.Frame()
	if err := tt.Click("加入雾凇"); err != nil || len(d.calls) != 1 || d.calls[0] != "add-ice" {
		t.Fatal("已有设备应沿用原授权", err, d.calls)
	}
	d.v.SyncIce = true
	tt.Advance(time.Second)
	if tt.HasText("加入雾凇") || !tt.HasText("立即同步") || !tt.HasText("万象与雾凇拼音") {
		t.Fatal(tt.Texts())
	}
}

func TestIMEWanxiangScope(t *testing.T) {
	c := New(fixture())
	d := &demoInput{v: ime.View{Available: true, Installed: true, Wanxiang: true, RimeIce: true, CanAuthorize: true, Authorized: true, Enabled: true, SyncIce: true, Repository: "demo/words"}}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 1000, 700)
	if !tt.HasText("加入万象") || tt.HasText("万象与雾凇") {
		t.Fatal("只同意雾凇时应提供加入万象，且不能显示已同步", tt.Texts())
	}
	if err := tt.Click("加入万象"); err != nil || len(d.calls) != 1 || d.calls[0] != "add-wanxiang" {
		t.Fatal(err, d.calls)
	}
	d.v.SyncWanxiang = true
	tt.Frame()
	if tt.HasText("加入万象") || !tt.HasText("万象与雾凇") {
		t.Fatal(tt.Texts())
	}
}

func TestIMEConnectExisting(t *testing.T) {
	c := New(fixture())
	cfg := ime.Production("")
	d := &demoInput{v: ime.View{Available: true, Installed: true, Wanxiang: true, Managed: true, CanAuthorize: cfg.AppID > 0 && cfg.ClientID != "", AppURL: cfg.AppURL}}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 1000, 700)
	if !tt.HasText("开启同步") || !tt.HasText("安装应用") || !tt.HasText("创建仓库") || tt.HasText("尚未配置 GitHub App") {
		t.Fatal("缺少新设备同步入口", tt.Texts())
	}
	if err := tt.Click("开启同步"); err != nil || len(d.calls) != 1 || d.calls[0] != "enable" {
		t.Fatal(err, d.calls)
	}
}
func TestIMEAuthorizationVisibleAfterScroll(t *testing.T) {
	c := New(fixture())
	d := &demoInput{v: ime.View{Available: true, Installed: true, Wanxiang: true, CanAuthorize: true, Managed: true, CanUpdate: true, Busy: "开启词库同步"}}
	c.page, c.input.tool = "ime", d
	tt := native.NewTester(c.render, 620, 520)
	c.pageScroll().Y = 200
	d.v.Code = "TEST-CODE"
	tt.Frame()
	if !tt.HasText("TEST-CODE") || c.pageScroll().Y != 0 {
		t.Fatal("device code remained off screen")
	}
	c.pageScroll().Y = 200
	d.v.Code, d.v.Prompt, d.v.PromptID, d.v.Question = "", "passphrase", 1, "词库加密口令"
	tt.Frame()
	if c.pageScroll().Y != 0 {
		t.Fatal("passphrase prompt remained off screen")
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
	for _, scene := range []string{"new", "ice", "add-ice", "add-wanxiang", "dual", "dual-narrow", "connect", "connect-narrow", "manual-deploy", "manual-deploy-narrow", "sync", "narrow", "handoff", "authorize", "conflict", "download", "startup", "passphrase"} {
		a := fixture()
		c := New(a)
		v := ime.View{Available: true, Installed: true, Wanxiang: true, CanAuthorize: true, CanUpdate: true, Managed: true, Auto: true, Component: "18.4.3"}
		w, h := 1000, 700
		switch scene {
		case "connect", "connect-narrow":
			v.AppURL = ime.Production("").AppURL
			if scene == "connect-narrow" {
				w, h = 620, 520
				a.state.Settings.TextSize = "comfortable"
				a.state.Settings.Theme = "dark"
			}
		case "manual-deploy", "manual-deploy-narrow":
			v = manualDeployView()
			if scene == "manual-deploy-narrow" {
				w, h = 620, 520
				a.state.Settings.TextSize = "comfortable"
				a.state.Settings.Theme = "dark"
			}
		case "ice":
			v = ime.View{Available: true, Installed: true, RimeIce: true, CanAuthorize: true}
		case "add-ice", "dual", "dual-narrow":
			v.RimeIce, v.Authorized, v.Enabled, v.SyncWanxiang = true, true, true, true
			v.SyncIce = scene != "add-ice"
			v.Repository = "demo/words"
			v.LastSync = "2026-12-29 09:15"
			if scene == "dual-narrow" {
				w, h = 620, 520
				a.state.Settings.TextSize = "comfortable"
				a.state.Settings.Theme = "dark"
			}
		case "add-wanxiang":
			// 原先只授权雾凇、现在只部署万象：暂停时只提供「加入并恢复同步」，不把万象当作已在同步。
			v.Authorized, v.SyncIce, v.Repository = true, true, "demo/words"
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
			v.Message = "在 GitHub 输入下方设备码，核对应用为 ToolNest Dictionary Sync 后授权。请勿分享设备码。"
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
			v.Authorized, v.SyncWanxiang = true, true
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
