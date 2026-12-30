package ime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"toolnest/internal/core"
)

func legacyRoot() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "EndfieldWanxiangSync") }
func (s *Service) probe() (bool, bool, bool, bool, string) {
	base, i := installation()
	var wanxiang, ice bool
	if d, err := detect(); err == nil {
		wanxiang, _ = d.deployed(dictWanxiang)
		ice, _ = d.deployed(dictRimeIce)
	}
	_, e := os.Stat(filepath.Join(legacyRoot(), "account.dpapi"))
	var current string
	if i == nil {
		current = productVersion(base)
	}
	return i == nil, wanxiang, ice, e == nil, current
}
func (s *Service) idle() bool { return ready(false) }
func readAccount(dir string, id int64, c *client) (*account, error) {
	if id <= 0 {
		return nil, errors.New("请填写 GitHub 原仓库的数字 ID")
	}
	b, err := os.ReadFile(filepath.Join(dir, "account.dpapi"))
	if err != nil {
		return nil, errors.New("未找到本机授权")
	}
	raw, err := protect(binding(id), b, false)
	if err != nil {
		return nil, errors.New("无法读取授权，请核对原仓库数字 ID 和 Windows 用户")
	}
	defer clear(raw)
	var a account
	if json.Unmarshal(raw, &a) != nil || !validID.MatchString(a.ID) || len(a.Salt) != 16 || len(a.Key) != 32 || a.Client == "" || a.Token == "" || a.Refresh == "" || (a.RepoID != 0 && a.RepoID != id) {
		return nil, errData
	}
	a.api = c
	a.RepoID = id
	return &a, nil
}
func storeAccount(dir string, a *account) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	defer clear(raw)
	enc, err := protect(binding(a.RepoID), raw, true)
	if err != nil {
		return err
	}
	return core.AtomicWrite(filepath.Join(dir, "account.dpapi"), enc, true)
}
func (s *Service) personal(c *client, op, arg string, auto bool) error {
	d, err := detect()
	if err != nil {
		return err
	}
	dicts, err := d.dictionaries()
	if err != nil {
		return err
	}
	return s.syncPersonal(c, op, arg, dicts, func() bool { return ready(!auto) })
}

// 授权、首次合并和后台同步共用同一份仓库绑定与本机设备记录。
func (s *Service) syncPersonal(c *client, op, arg string, dicts []dictionary, available func() bool) error {
	p := s.prefs
	if op == "sync" && !p.Enabled {
		return errors.New("尚未启用同步")
	}
	legacy := legacyRoot()
	take := op == "takeover"
	// 老版本仅获准同步万象。升级、恢复和重新授权都不自动扩大范围。
	var selected []dictionary
	hasIce, hasWanxiang, withWanxiang := false, false, false
	for _, d := range dicts {
		switch d.dictionaryName() {
		case dictRimeIce:
			hasIce = true
			if take || (!p.SyncIce && op != "add-ice" && p.RepoID != 0) {
				continue
			}
			p.SyncIce = true
		case dictWanxiang:
			hasWanxiang = true
			// 只同意雾凇的设备，之后装上万象也不能在后台自动上传。
			if !take && !p.wanxiangAllowed() && op != "add-wanxiang" {
				continue
			}
			withWanxiang = true
		default:
			return errData
		}
		selected = append(selected, d)
	}
	if op == "add-ice" && (!hasIce || p.RepoID == 0) {
		return errors.New("请先部署雾凇并连接词库仓库")
	}
	if op == "add-wanxiang" && (!hasWanxiang || p.RepoID == 0) {
		return errors.New("请先部署万象并连接词库仓库")
	}
	if len(selected) == 0 {
		return errors.New("没有可同步的输入方案，请在「个人词库」加入雾凇或万象")
	}
	if op == "add-wanxiang" {
		p.setWanxiang(true)
	}
	dicts = selected
	if take && (!s.View().Legacy || p.RepoID != 0) {
		return errors.New("无法重复接管，请检查旧版状态")
	}
	if !take && !p.Migrated && s.View().Legacy {
		return errors.New("已检测到独立版，请先验证并接管同步")
	}
	if _, err := os.Stat(legacy); err == nil {
		if err = core.CheckDirectory(legacy); err != nil {
			return err
		}
		h, e := lock(legacy, "worker.lock")
		if e != nil {
			return errors.New("独立版正在使用词库，请稍后重试")
		}
		defer windows.CloseHandle(h)
		if p.Migrated {
			// 接管后若独立版被手动重启，不让两套计划交替写入同一份个人词库。
			watch, e := lock(legacy, "watch.lock")
			if e != nil {
				return errors.New("检测到独立版后台，请先停用独立版再同步")
			}
			defer windows.CloseHandle(watch)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// 新设备没有旧版目录，探测时的 NotExist 不得带入下面的授权流程。
	var err error
	a := &account{api: c}
	if take {
		id, e := strconv.ParseInt(arg, 10, 64)
		if e != nil || id <= 0 {
			return errors.New("请填写旧版仓库的数字 ID")
		}
		a, err = readAccount(legacy, id, c)
	} else if p.RepoID != 0 {
		a, err = readAccount(s.cfg.Root, p.RepoID, c)
	}
	if err != nil {
		return err
	}
	if take {
		// 验证前绝不轮换旧版刷新令牌；换绑时仅允许原仓库，保留加密上下文和设备标识。
		if a.Expires <= time.Now().Unix()+300 {
			err = httpError(401)
		} else {
			err = a.scope()
		}
		if errors.Is(err, httpError(401)) || errors.Is(err, httpError(403)) {
			if !s.View().CanAuthorize {
				return errors.New("旧授权需要刷新，当前版本尚未配置新应用。请先使用独立版重新授权，再验证接管。")
			}
			if _, e := s.ask("confirm", "旧授权失效。是否用 ToolNest GitHub App 重新授权原仓库？"); e != nil {
				return e
			}
			err = s.authorize(a)
		}
		if err != nil {
			return err
		}
		if err = s.unlock(a, true, dicts); err != nil {
			return err
		}
	} else if a.ID == "" || op == "login" {
		if err = s.authorize(a); err != nil {
			return err
		}
		if _, err = s.ask("confirm", "确认使用私有仓库 "+a.RepoName+"？将在本机加密并同步"+dictionaryLabel(dicts)+"的个人词库。"); err != nil {
			return err
		}
		// 这次确认的范围就是本设备同意的方案，另一个方案以后要单独加入。
		p.setWanxiang(withWanxiang)
		if err = s.unlock(a, false, dicts); err != nil {
			return err
		}
	} else {
		if a.Expires <= time.Now().Unix()+300 {
			if err = a.grant(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.Refresh}}); err != nil {
				return err
			}
			if err = storeAccount(s.cfg.Root, a); err != nil {
				return err
			}
		}
		if err = a.scope(); err != nil {
			return err
		}
	}
	if err = c.ctx.Err(); err != nil {
		return err
	}
	p.RepoID, p.Repository = a.RepoID, a.RepoName
	if take {
		// 独立版只管理万象，接管时仍必须验证并备份原词库。
		if !available() {
			return errBusy
		}
		b, e := dicts[0].backup()
		if e != nil || !validDict(dictWanxiang, b) {
			return errors.New("旧版词库备份失败，未接管")
		}
		bk, e := os.MkdirTemp(s.cfg.Root, "before-takeover-")
		if e != nil {
			return e
		}
		protected, e := protect(binding(a.RepoID), b, true)
		if e != nil {
			return e
		}
		if e = core.AtomicWrite(filepath.Join(bk, "wanxiang.dpapi"), protected, false); e != nil {
			return e
		}
		old, e := os.ReadFile(filepath.Join(legacy, "account.dpapi"))
		if e != nil {
			return e
		}
		if e = core.AtomicWrite(filepath.Join(bk, "account.dpapi"), old, false); e != nil {
			return e
		}
		if _, e = s.ask("confirm", "已核对 "+p.Repository+" 的加密快照并备份本机词库。接管将停止独立版后台、移除其登录自启，保留原程序。是否接管？"); e != nil {
			return e
		}
		p.Migrated = true
	}
	p.Enabled = true
	askStartup := !p.Asked
	p.Asked = true
	if op != "sync" {
		commit := func() error {
			if e := c.ctx.Err(); e != nil {
				return e
			}
			if e := storeAccount(s.cfg.Root, a); e != nil {
				return e
			}
			if take {
				if _, e := syncDictionaries(c.ctx, a, dicts, func() error { return storeAccount(s.cfg.Root, a) }, available); e != nil {
					return e
				}
				p.LastSync = time.Now().Format("2006-01-02 15:04")
			}
			return s.save(p)
		}
		if take {
			err = handoff(legacy, commit)
		} else {
			err = commit()
		}
		if err != nil {
			return err
		}
		if askStartup {
			s.change(func(v *View) { v.AskStartup = true })
		}
	}
	if take {
		s.message("已接管同步并完成首次合并，旧程序和备份已保留")
		return nil
	}
	s.message("正在合并" + dictionaryLabel(dicts) + "个人词库")
	waiting, err := syncDictionaries(c.ctx, a, dicts, func() error { return storeAccount(s.cfg.Root, a) }, available)
	if err != nil {
		return err
	}
	p.LastSync = time.Now().Format("2006-01-02 15:04")
	if err = s.save(p); err != nil {
		return err
	}
	switch waiting {
	case dictRimeIce:
		s.message("万象已同步。雾凇拼音还没有词条，用它输入常用词后再同步。")
	case dictWanxiang:
		s.message("雾凇拼音已同步。万象还没有词条，用它输入常用词后再同步。")
	default:
		s.message(dictionaryLabel(dicts) + "个人词库同步完成")
	}
	return nil
}

func dictionaryLabel(dicts []dictionary) string {
	if len(dicts) == 2 {
		return "万象与雾凇拼音"
	}
	return schemeName(dicts[0].dictionaryName())
}

func schemeName(name string) string {
	if name == dictRimeIce {
		return "雾凇拼音"
	}
	return "万象"
}

// 两个方案只有一个有数据时，返回另一个方案名，界面单独提示。
func syncDictionaries(ctx context.Context, a *account, dicts []dictionary, save func() error, available func() bool) (string, error) {
	selected := schemeNames(dicts)
	files, basis, err := a.download(selected)
	if err != nil {
		return "", err
	}
	// 本次没有任何已选快照时，先解开另一方案的密文再允许首次写入，避免同一仓库写出第二套口令。
	if basis != "" {
		if _, err = a.open(basis, files[basis].data); err != nil {
			return "", errors.New("无法解密已有词库，请核对原口令和仓库。本机与云端词库均未改动。")
		}
	}
	// 同一仓库的方案共用口令。先验证全部所选密文，避免另一台空设备先上传时写出不同口令的第二份词库。
	remote := make(map[string]snapshots)
	for _, name := range selected {
		if files[name].data == nil {
			continue
		}
		remote[name], err = a.open(name, files[name].data)
		if err != nil {
			return "", fmt.Errorf("%s快照无效，%w", schemeName(name), err)
		}
	}
	var waiting string
	synced := false
	for _, d := range dicts {
		name := d.dictionaryName()
		snap := remote[name]
		if snap == nil {
			snap = snapshots{}
		}
		state := a.state(name)
		if len(snap) > 0 && !state.Seen {
			state.Seen = true
			if err = save(); err != nil {
				return "", err
			}
		}
		out, err := a.exchange(snap, d, save, func() bool { return ctx.Err() == nil && available() })
		if errors.Is(err, errNewDevice) {
			waiting = name
			continue
		}
		if err != nil {
			return "", fmt.Errorf("%s同步失败，%w", schemeName(name), err)
		}
		synced = true
		if out == nil {
			continue
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
		if err = a.upload(name, out, files[name].sha); err != nil {
			return "", fmt.Errorf("%s上传失败，%w", schemeName(name), err)
		}
		state.Seen = true
		if err = save(); err != nil {
			return "", err
		}
	}
	if !synced {
		return "", errNewDevice
	}
	return waiting, nil
}

// 仅操作本人当前会话、已识别目录中的独立版启动项。只发协作退出信号，不强杀。
const runKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
const runName = "RimeSyncGo"

func handoff(dir string, commit func() error) error {
	key, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer key.Close()
	cmd, _, e := key.GetStringValue(runName)
	if e != nil {
		return errors.New("无法确认旧版自启归属，未接管")
	}
	bin, e := legacyExecutable(cmd)
	if e != nil {
		return e
	}
	wasRunning, e := oldProcess(bin)
	if e != nil {
		return e
	}
	if e = core.AtomicWrite(filepath.Join(dir, "toolnest-previous-run.txt"), []byte(cmd), true); e != nil {
		return e
	}
	if wasRunning {
		ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windows.StringToUTF16Ptr("Local\\EndfieldWanxiangSync.Go.Stop"))
		if err != nil {
			return err
		}
		err = windows.SetEvent(ev)
		windows.CloseHandle(ev)
		if err != nil {
			return err
		}
		for i := 0; i < 100; i++ {
			alive, err := oldProcess(bin)
			if err != nil {
				return err
			}
			if !alive {
				break
			}
			if i == 99 {
				return errors.New("旧版仍在运行，未移除启动项")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return finishHandoff(dir, key, cmd, commit, func() error {
		if wasRunning {
			return restartOld(bin)
		}
		return nil
	})
}

type startupEntry interface {
	GetStringValue(string) (string, uint32, error)
	DeleteValue(string) error
	SetStringValue(string, string) error
}

// 每次写入前重新校验归属，失败恢复自启时不得覆盖别人刚设置的新值。
func finishHandoff(dir string, key startupEntry, cmd string, commit, resume func() error) error {
	removed := false
	e := func() error {
		h, err := lock(dir, "watch.lock")
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		if now, _, err := key.GetStringValue(runName); err != nil || now != cmd {
			return errors.New("旧版启动项已改变，已中止")
		}
		if err = key.DeleteValue(runName); err != nil {
			return err
		}
		removed = true
		return commit()
	}()
	if e != nil {
		if removed {
			if _, _, err := key.GetStringValue(runName); !errors.Is(err, registry.ErrNotExist) {
				return fmt.Errorf("启动项发生变化，请检查：%w", e)
			}
			e = errors.Join(e, key.SetStringValue(runName, cmd))
		}
		e = errors.Join(e, resume())
	}
	return e
}
