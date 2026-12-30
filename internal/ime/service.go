// Package ime 管理输入法工具；词库不进入 PATH 快照或公共执行记录。
package ime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"toolnest/internal/core"
	"toolnest/internal/network"
)

var errConflict = errors.New("组件更新已暂停")

type View struct {
	Available, Installed, Wanxiang, Legacy  bool
	RimeIce, SyncIce, SyncWanxiang          bool
	Enabled, Authorized, Managed, Auto      bool
	ClientUpdate, CanUpdate, CanAuthorize   bool
	Busy, Message, Issue, Repository        string
	LastSync, Component, Source, Code       string
	Prompt, Question, AppURL, ClientVersion string
	Received, Total                         int64
	Speed                                   float64
	PromptID                                uint64
	AskStartup                              bool
}
type Config struct {
	Root             string
	ClientID, AppURL string
	AppID            int64
	Feed, PublicKey  string
	Network          func() *network.Client
	Acquire          func(string) (func(), error)
}
type prefs struct {
	Enabled, Managed, Auto, Asked, Migrated bool
	SyncIce                                 bool
	// 记录本设备同意的万象范围；旧版本没有这一项，按万象默认同步兼容。
	SyncWanxiang                  *bool
	Repository, LastSync, Profile string
	RepoID                        int64
	LastCheck                     time.Time
	Installed, Pending            Bundle
}

// 旧版只有万象，未记录范围时按允许处理；记录后只同步本设备确认的方案。
func (p prefs) wanxiangAllowed() bool     { return p.SyncWanxiang == nil || *p.SyncWanxiang }
func (p *prefs) setWanxiang(allowed bool) { p.SyncWanxiang = &allowed }

type Service struct {
	mu                  sync.Mutex
	cfg                 Config
	ctx                 context.Context
	view                View
	prefs               prefs
	seq                 uint64
	answer              chan string
	cancel              context.CancelFunc
	nextSync, nextCheck time.Time
	runCtx              context.Context
}

func New(ctx context.Context, cfg Config) *Service {
	if cfg.Root == "" || cfg.Acquire == nil || cfg.Network == nil {
		return nil
	}
	s := &Service{cfg: cfg, ctx: ctx}
	s.view.Available = true
	s.view.CanAuthorize = cfg.AppID > 0 && cfg.ClientID != "" && strings.HasPrefix(cfg.AppURL, "https://github.com/apps/")
	s.view.CanUpdate = cfg.PublicKey != "" && cfg.Feed != ""
	if s.view.CanAuthorize {
		s.view.AppURL = cfg.AppURL
	}
	if err := core.CheckDirectory(cfg.Root); err != nil {
		s.view.Available = false
		s.view.Issue = "输入法数据目录不可用"
		return s
	}
	b, err := os.ReadFile(s.path("state.json"))
	if !os.IsNotExist(err) && (err != nil || json.Unmarshal(b, &s.prefs) != nil) {
		s.view.Available = false
		s.view.Issue = "输入法设置无法读取，已暂停写入"
		return s
	}
	s.nextCheck = s.prefs.LastCheck.Add(24 * time.Hour)
	s.refresh()
	return s
}
func (s *Service) path(n string) string { return filepath.Join(s.cfg.Root, n) }
func (s *Service) View() View {
	if s == nil {
		return View{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view
}
func (s *Service) change(fn func(*View)) { s.mu.Lock(); defer s.mu.Unlock(); fn(&s.view) }
func (s *Service) refresh() {
	installed, base, ice, legacy, clientVersion := s.probe()
	p := s.prefs
	s.change(func(v *View) {
		v.Installed, v.Wanxiang, v.Legacy = installed, base, legacy && !p.Migrated
		v.RimeIce, v.SyncIce, v.SyncWanxiang = ice, p.SyncIce, p.wanxiangAllowed()
		v.Enabled = p.Enabled
		v.Authorized = p.RepoID > 0
		v.Repository = p.Repository
		v.LastSync = p.LastSync
		v.Managed, v.Auto = p.Managed, p.Auto
		v.Component = p.Installed.Version
		v.ClientUpdate = newerClient(p.Pending.Installer.Version, clientVersion)
		v.ClientVersion = p.Pending.Installer.Version
	})
}
func (s *Service) save(p prefs) error {
	b, e := json.Marshal(p)
	if e != nil {
		return e
	}
	if e = core.AtomicWrite(s.path("state.json"), b, true); e != nil {
		return e
	}
	s.prefs = p
	return nil
}
func (s *Service) Cancel() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}
func (s *Service) Answer(id uint64, text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answer == nil || s.view.PromptID != id || s.runCtx.Err() != nil || (s.view.Prompt == "passphrase" && text == "") {
		return false
	}
	s.answer <- text
	s.answer = nil
	s.view.PromptID = 0
	s.view.Prompt = ""
	s.view.Question = ""
	return true
}
func (s *Service) ask(kind, msg string) (string, error) {
	s.mu.Lock()
	s.seq++
	s.view.PromptID = s.seq
	s.view.Prompt = kind
	s.view.Question = msg
	ch := make(chan string, 1)
	s.answer = ch
	s.mu.Unlock()
	select {
	case <-s.runCtx.Done():
		return "", context.Canceled
	case v := <-ch:
		return v, s.runCtx.Err()
	}
}
func (s *Service) message(msg string) {
	s.change(func(v *View) { v.Message = msg; v.Source = ""; v.Received = 0; v.Total = 0; v.Speed = 0 })
}
func (s *Service) Start(action, arg string) bool {
	if s == nil {
		return false
	}
	if action == "cancel" {
		s.Cancel()
		return true
	}
	if action == "ack-startup" {
		s.change(func(v *View) { v.AskStartup = false })
		return true
	}
	return s.start(action, arg, false)
}
func (s *Service) start(action, arg string, auto bool) bool {
	label := map[string]string{"install": "安装输入法", "enable": "开启词库同步", "add-ice": "加入雾凇拼音", "add-wanxiang": "加入万象", "takeover": "接管同步", "login": "重新授权", "sync": "同步个人词库", "pause": "停用词库同步", "check": "检查输入法更新", "upgrade": "升级终末地", "auto-on": "启用组件更新", "auto-off": "暂停组件更新", "refresh": "刷新输入法状态"}[action]
	if label == "" {
		return false
	}
	s.mu.Lock()
	if s.view.Busy != "" || !s.view.Available || s.ctx.Err() != nil {
		s.mu.Unlock()
		return false
	}
	if auto && ((action == "sync" && (!s.view.Enabled || time.Now().Before(s.nextSync))) || (action == "check" && (!s.view.Auto || !s.view.CanUpdate || time.Now().Before(s.nextCheck)))) {
		s.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel, s.runCtx, s.view.Busy = cancel, ctx, label
	s.mu.Unlock()
	release, err := s.cfg.Acquire(label)
	if err != nil {
		cancel()
		s.change(func(v *View) {
			v.Busy = ""
			if !auto {
				v.Issue = "有其他操作正在进行，请稍后重试"
			}
		})
		return false
	}
	s.mu.Lock()
	s.view.Message = label
	s.view.Issue = ""
	s.mu.Unlock()
	go func() {
		defer release()
		defer cancel()
		e := s.do(action, arg, auto)
		if action == "check" && errors.Is(e, errConflict) && s.prefs.Auto {
			p := s.prefs
			p.Auto = false
			e = errors.Join(e, s.save(p))
		}
		s.refresh()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cancel = nil
		s.answer = nil
		v := &s.view
		v.PromptID = 0
		v.Prompt, v.Question, v.Code, v.Busy, v.Source = "", "", "", "", ""
		v.Total = 0
		v.Received = 0
		v.Speed = 0
		if action == "sync" || action == "enable" || action == "add-ice" || action == "add-wanxiang" || action == "takeover" {
			s.nextSync = time.Now().Add(15 * time.Minute)
			if errors.Is(e, errBusy) {
				s.nextSync = time.Now().Add(time.Minute)
			}
		}
		if action == "check" {
			s.nextCheck = time.Now().Add(24 * time.Hour)
			if e != nil {
				s.nextCheck = time.Now().Add(time.Hour)
			}
		}
		if e != nil {
			v.Message = ""
			switch {
			case errors.Is(e, context.Canceled):
				v.Message = "已取消"
			case errors.Is(e, errNewDevice) && s.prefs.Enabled && s.prefs.LastSync == "":
				v.Message = "已连接，等待首份词库。请用已加入同步的方案输入几个常用词，再点「立即同步」。"
			case errors.Is(e, errBusy):
				v.Message = "等待输入法空闲"
			default:
				v.Issue = e.Error()
			}
		} else if v.Message == label {
			v.Message = label + "完成"
		}
	}()
	return true
}
func (s *Service) Loop() {
	if s == nil {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		v := s.View()
		if v.Available && v.Busy == "" && (v.Enabled || v.Auto && v.CanUpdate) && s.idle() {
			if !s.start("sync", "", true) {
				s.start("check", "", true)
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
	}
}
func (s *Service) do(action, arg string, auto bool) error {
	if err := core.CheckDirectory(s.cfg.Root); err != nil {
		return err
	}
	if err := os.MkdirAll(s.cfg.Root, 0700); err != nil {
		return err
	}
	p := s.prefs
	switch action {
	case "refresh":
		return nil
	case "pause":
		p.Enabled = false
		return s.save(p)
	case "auto-off":
		p.Auto = false
		return s.save(p)
	case "auto-on":
		if !p.Managed {
			return errors.New("请先验证本机万象版本")
		}
		p.Auto = true
		return s.save(p)
	}
	net := s.cfg.Network()
	if net == nil {
		return errors.New("工具箱代理不可用，请先检查应用设置")
	}
	c := &client{ctx: s.runCtx, net: net}
	switch action {
	case "install", "check", "upgrade":
		return s.components(c, action, auto)
	case "enable", "add-ice", "add-wanxiang", "takeover", "sync", "login":
		return s.personal(c, action, arg, auto)
	}
	return fmt.Errorf("不支持的操作：%s", action)
}
