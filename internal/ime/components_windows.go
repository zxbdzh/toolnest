package ime

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"strings"
	"time"
	"toolnest/internal/core"
	"unsafe"
)

func productVersion(base string) string {
	name := filepath.Join(base, "WeaselDeployer.exe")
	n, e := windows.GetFileVersionInfoSize(name, nil)
	if e != nil || n == 0 || n > 8<<20 {
		return ""
	}
	b := make([]byte, n)
	p := unsafe.Pointer(&b[0])
	if windows.GetFileVersionInfo(name, 0, n, p) != nil {
		return ""
	}
	var info *windows.VS_FIXEDFILEINFO
	if windows.VerQueryValue(p, "\\", unsafe.Pointer(&info), &n) != nil || info == nil || n < uint32(unsafe.Sizeof(*info)) {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", info.ProductVersionMS>>16, info.ProductVersionMS&0xffff, info.ProductVersionLS>>16)
}
func (s *Service) components(c *client, action string, auto bool) error {
	p := s.prefs
	base, e := installation()
	upgrade := action == "upgrade"
	b := initial
	if action != "install" {
		if e != nil {
			return errors.New("请先安装终末地")
		}
		b, e = s.catalog(c)
		if e != nil {
			return e
		}
		if upgrade && b != p.Pending {
			return errors.New("可用版本已改变，请重新检查并确认")
		}
		p.Pending = b
		p.LastCheck = time.Now()
		if e = s.save(p); e != nil {
			return e
		}
	}
	if upgrade || errors.Is(e, registry.ErrNotExist) {
		if auto {
			return errBusy
		}
		if upgrade {
			if !s.View().ClientUpdate || !newerClient(b.Installer.Version, productVersion(base)) {
				return errors.New("请先检查客户端版本")
			}
			if _, e = s.ask("confirm", "升级终末地到 "+b.Installer.Version+" 会短暂停止输入法，并请求管理员权限。继续？"); e != nil {
				return e
			}
		}
		folder, e := s.fetch(c, b, true)
		if e != nil {
			return e
		}
		if e = c.ctx.Err(); e != nil {
			return e
		}
		s.message("请确认 Windows 管理员提示")
		if e = installEndfield(filepath.Join(folder, installer), b.Installer.Hash); e != nil {
			return e
		}
		base, e = installation()
		if e != nil || productVersion(base) != b.Installer.Version {
			return errors.New("终末地版本未通过回读校验，请重新检查")
		}
		if upgrade {
			s.message("终末地已升级，请重新检查万象组件")
			return nil
		}
	} else if e != nil {
		return e
	}
	profile, e := value(registry.CURRENT_USER, "RimeUserDir", 0)
	if e != nil {
		return errors.New("请先初始化终末地输入法")
	}
	if e = core.CheckDirectory(profile); e != nil {
		return e
	}
	if p.Managed && !strings.EqualFold(p.Profile, profile) {
		return errors.New("输入法用户目录已改变，暂停组件更新")
	}
	ver := productVersion(base)
	if ver != b.Installer.Version {
		return fmt.Errorf("当前终末地版本 %s 不匹配兼容版本 %s，未部署", ver, b.Installer.Version)
	}
	if action == "check" && p.Managed && p.Installed == b {
		s.message("已是验证过的兼容版本")
		return nil
	}
	if auto && !p.Managed {
		return errors.New("此设备没有组件基线，跳过更新")
	}
	for range 20 {
		if ready(true) {
			break
		}
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if !ready(true) {
		return errors.New("请启动终末地并关闭输入法设置窗口")
	}
	if action == "install" && p.Managed {
		return errors.New("已有托管方案，请使用检查更新")
	}
	files, e := s.fetch(c, b, false)
	if e != nil {
		return e
	}
	if e = c.ctx.Err(); e != nil {
		return e
	}
	if auto && !s.idle() {
		return errBusy
	}
	s.message("核对万象方案和本机配置")
	deploy := func() error { return deployInput(base) }
	old := p.Installed
	managed := p.Managed
	p.Managed = true
	p.Profile = profile
	p.Installed = b
	p.Pending = b
	if !managed {
		p.Auto = true
	}
	if action == "install" && !managed {
		if _, e = os.Stat(filepath.Join(profile, "build", "wanxiang.schema.yaml")); errors.Is(e, os.ErrNotExist) {
			// 只在用户主动安装且原先没有万象时接续。后台更新和回滚不能弹出人工步骤。
			if err := deployScheme(profile, files, deploy, func() error {
				return s.awaitDeployment(profile, imeProcesses)
			}); err != nil {
				return err
			}
		} else if e != nil {
			return e
		}
	}
	work, e := os.MkdirTemp(filepath.Dir(profile), "ToolNest-IME-backup-")
	if e != nil {
		return e
	}
	stage := filepath.Join(work, "staging")
	if e = os.Mkdir(stage, 0700); e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = stageScheme(files, stage, b); e != nil {
		return e
	}
	if !managed {
		d, err := detect()
		if err != nil {
			return err
		}
		if ok, err := d.deployed(dictWanxiang); err != nil {
			return err
		} else if !ok {
			return errors.New("未找到已部署的万象 Base，请运行安装入口")
		}
		hashes, e := managedFiles(stage)
		if e != nil {
			return e
		}
		if e = conflicts(profile, hashes, nil); e != nil {
			return e
		}
		if e = s.save(p); e != nil {
			return e
		}
		s.message("已验证万象 Base " + b.Version + "；个人词库同步可单独开启")
		return nil
	}
	// 重新获取基线必须匹配旧版摘要，不能把用户手改当成上游原件。
	prior, e := s.fetch(c, old, false)
	if e != nil {
		return e
	}
	baseline := filepath.Join(work, "baseline")
	if e = os.Mkdir(baseline, 0700); e != nil {
		return e
	}
	defer os.RemoveAll(baseline)
	if e = stageScheme(prior, baseline, old); e != nil {
		return e
	}
	if auto && !s.idle() {
		return errBusy
	}
	if e = c.ctx.Err(); e != nil {
		return e
	}
	s.message("部署前检查本机修改")
	if e = swapComponents(profile, baseline, stage, work, deploy, func() error { return s.save(p) }); e != nil {
		return e
	}
	s.message("万象组件已更新至 " + b.Version + "，保留上版备份")
	return nil
}
