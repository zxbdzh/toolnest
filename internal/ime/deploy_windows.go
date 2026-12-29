package ime

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 只对校验通过的官方安装器申请 UAC。等待安装器本身，不等待其常驻输入服务。
func installEndfield(path, want string) error {
	if err := verifyFile(path, want); err != nil {
		return err
	}

	type shellExecuteInfo struct {
		Size, Mask            uint32
		Wnd                   windows.Handle
		Verb, File, Args, Dir *uint16
		Show                  int32
		Instance              windows.Handle
		IDList                uintptr
		Class                 *uint16
		Key                   windows.Handle
		HotKey                uint32
		Icon, Process         windows.Handle
	}
	var s shellExecuteInfo
	s.Size = uint32(unsafe.Sizeof(s))
	s.Mask = 0x40 | 0x100 // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
	s.Verb = windows.StringToUTF16Ptr("runas")
	s.File = windows.StringToUTF16Ptr(path)
	s.Dir = windows.StringToUTF16Ptr(filepath.Dir(path))
	s.Args = windows.StringToUTF16Ptr("/S")
	s.Show = windows.SW_SHOWNORMAL
	ok, _, err := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 || s.Process == 0 {
		return fmt.Errorf("无法启动终末地安装器：%w", err)
	}
	defer windows.CloseHandle(s.Process)
	if _, err = windows.WaitForSingleObject(s.Process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err = windows.GetExitCodeProcess(s.Process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("终末地安装退出码 %d", code)
	}
	return nil
}

func deployInput(base string) error {
	if !ready(true) {
		return errBusy
	}
	c := exec.Command(filepath.Join(base, "WeaselDeployer.exe"), "/deploy")
	c.Dir = base
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Run()
}

// 加载器初始化失败时，部署器还没进入部署流程，不需要再次部署旧方案。
func deploymentFailure(backup string, cause, rollback error, attempted bool, deploy func() error) error {
	if attempted && deployerInitFailed(cause) {
		cause = fmt.Errorf("终末地部署器 WeaselDeployer.exe 初始化失败，请先检查终末地能否独立部署：%w", cause)
		attempted = false
	}
	// 文件恢复不完整时不能再拿新旧混合的配置编译。恢复错误不能被“等待空闲”状态吞掉。
	if rollback == nil && attempted && !errors.Is(cause, errBusy) {
		rollback = deploy()
	}
	if rollback != nil {
		return fmt.Errorf("部署失败，恢复未完成。请保留备份目录 %s。原因：%v；恢复：%v", backup, cause, rollback)
	}
	return fmt.Errorf("部署未完成，已撤回本次文件改动。备份目录 %s：%w", backup, cause)
}

func defaultPatch(old []byte) ([]byte, error) {
	// 只接管新装的标准列表。用户自行写的其他 YAML 规则必须保留。
	clean := strings.TrimPrefix(strings.ReplaceAll(string(old), "\r\n", "\n"), "\uFEFF")
	layout := regexp.MustCompile("^\\s*(?:customization:\\s*\\n(?:[ \\t]+[^\\n]*\\n)*)?patch:\\s*schema_list:\\s*(?:-\\s*\\{schema:\\s*[a-zA-Z0-9_]+\\}\\s*)+$")
	if strings.TrimSpace(clean) != "" && !layout.MatchString(clean) {
		return nil, errors.New("已有自定义方案设置，未覆盖；请先手动导入万象 Base")
	}
	list := regexp.MustCompile("\\{schema:\\s*([a-zA-Z0-9_]+)\\}").FindAllStringSubmatch(clean, -1)
	patch := "patch:\n  \"menu/page_size\": 6\n  schema_list:\n    - {schema: wanxiang}\n"
	if len(list) == 0 {
		patch += "    - {schema: rime_ice}\n"
	}
	for _, v := range list {
		if v[1] != "wanxiang" {
			patch += "    - {schema: " + v[1] + "}\n"
		}
	}
	return []byte(patch), nil
}
func stageScheme(dir, stage string, b Bundle) error {
	arc := filepath.Join(dir, scheme)
	if err := verifyFile(arc, b.Scheme.Hash); err != nil {
		return err
	}
	z, err := zip.OpenReader(arc)
	if err != nil {
		return err
	}
	defer z.Close()
	var expanded uint64
	for _, entry := range z.File {
		if entry.UncompressedSize64 > 256<<20 || expanded+entry.UncompressedSize64 > 512<<20 {
			return errData
		}
		expanded += entry.UncompressedSize64
		if entry.FileInfo().IsDir() {
			continue
		}
		name, err := filepath.Localize(entry.Name)
		if err != nil || !filepath.IsLocal(name) || !entry.Mode().IsRegular() {
			return errData
		}
		head, _, nested := strings.Cut(entry.Name, "/")
		if head != "dicts" && head != "opencc" && head != "lua" && (nested || !(head == "version.txt" || head == "custom_phrase.dict.yaml" || (strings.HasPrefix(head, "wanxiang") && strings.HasSuffix(head, ".yaml")))) {
			continue
		}
		path := filepath.Join(stage, name)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		err = copyNew(path, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	src, err := os.Open(filepath.Join(dir, model))
	if err != nil {
		return err
	}
	defer src.Close()
	path := filepath.Join(stage, model)
	if err = copyNew(path, src); err != nil {
		return err
	}
	return verifyFile(path, b.Model.Hash)
}
func copyNew(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}
func deployerInitFailed(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && uint32(exit.ExitCode()) == uint32(windows.STATUS_DLL_INIT_FAILED)
}

var errDeploying = errors.New("终末地仍在部署，未移动正在使用的文件。请等部署结束后验证组件")

// 由用户从开始菜单部署。按钮只检查实际产物，不会再启动出错的进程。
func (s *Service) awaitDeployment(profile string, processes func() (bool, bool)) error {
	s.message("自动部署未能启动（0xc0000142），万象文件已就位。")
	const guide = "按 Win 搜索并打开【终末地】重新部署。等维护结束后，回来检查部署结果。"
	question := guide
	for {
		_, err := s.ask("deploy", question)
		server, busy := processes()
		if busy {
			if err != nil {
				return errDeploying
			}
			question = "请等终末地部署结束，并关闭输入法设置窗口，再检查结果。"
			continue
		}
		// 用户可能在官方部署已经完成后退出工具箱，不再拆掉已生效的方案。
		check := verifyDeployment(profile)
		if err != nil {
			if check == nil {
				return nil
			}
			return err
		}
		if !server {
			question = "请先启动终末地输入服务，再检查结果。"
		} else if check != nil {
			question = check.Error() + "。" + guide
		} else {
			return nil
		}
	}
}
func deployScheme(profile, dir string, deploy, manual func() error) error {
	at := func(n string) string { return filepath.Join(profile, n) }
	if _, err := os.Stat(at("installation.yaml")); err != nil {
		return err
	}
	cfg := at("default.custom.yaml")
	old, err := os.ReadFile(cfg)
	exists := err == nil
	if !exists && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	patch, err := defaultPatch(old)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(profile), "RimeSync-backup-")
	if err != nil {
		return err
	}
	stage := filepath.Join(work, "stage")
	if err = os.Mkdir(stage, 0700); err != nil {
		return err
	}
	// 仅移除空目录，失败后仍可检查暂存文件。
	defer os.Remove(stage)
	if err = stageScheme(dir, stage, initial); err != nil {
		return err
	}
	if _, err = os.Stat(at("endfield.appearance.yaml")); errors.Is(err, os.ErrNotExist) {
		if err = os.WriteFile(filepath.Join(stage, "endfield.appearance.yaml"), []byte("version: 1\nmotion: 0\ncandidate_count: 6\n"), 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, "wanxiang.custom.yaml"), []byte("patch:\n  \"switches/@3/reset\": 0\n"), 0600); err != nil {
		return err
	}
	return applyFiles(profile, work, stage, old, patch, exists, deploy, manual)
}
func moveNew(src, dst string) error {
	return windows.MoveFile(windows.StringToUTF16Ptr(src), windows.StringToUTF16Ptr(dst))
}
func applyFiles(profile, work, stage string, old, patch []byte, exists bool, deploy, manual func() error) (err error) {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	cfg := filepath.Join(profile, "default.custom.yaml")
	backup := filepath.Join(work, "default.custom.yaml")
	// 回滚只撤回这一次成功移入的文件，用户词库始终不参与移动。
	var moved []string
	swapped, saved, external := false, false, false
	defer func() {
		if err == nil {
			return
		}
		if external {
			// 等待期间可能有其他写入；不能覆盖新配置或在外部部署尚未结束时撤走文件。
			if errors.Is(err, errDeploying) {
				err = fmt.Errorf("%w。备份目录：%s", err, work)
				return
			}
			current, readErr := os.ReadFile(cfg)
			if readErr != nil || string(current) != string(patch) {
				err = fmt.Errorf("等待部署期间配置发生变化或无法读取，未覆盖当前文件。备份目录：%s", work)
				return
			}
		}
		var rollback error
		if swapped {
			rollback = moveNew(cfg, filepath.Join(work, "failed.yaml"))
		}
		if saved {
			rollback = errors.Join(rollback, moveNew(backup, cfg))
		}
		for _, name := range moved {
			rollback = errors.Join(rollback, moveNew(filepath.Join(profile, name), filepath.Join(stage, name)))
		}
		err = deploymentFailure(work, err, rollback, swapped && !external, deploy)
	}()
	for _, f := range entries {
		name := f.Name()
		if err = moveNew(filepath.Join(stage, name), filepath.Join(profile, name)); err != nil {
			return fmt.Errorf("不能覆盖已有文件 %s：%w", name, err)
		}
		moved = append(moved, name)
	}
	next := filepath.Join(work, "new.yaml")
	if err = os.WriteFile(next, patch, 0600); err != nil {
		return err
	}
	if exists {
		if err = moveNew(cfg, backup); err != nil {
			return err
		}
		saved = true
		b, e := os.ReadFile(backup)
		if e != nil || string(b) != string(old) {
			return errors.New("部署期间配置已变化")
		}
	}
	if err = moveNew(next, cfg); err != nil {
		return err
	}
	swapped = true
	if err = deploy(); err != nil {
		if manual != nil && deployerInitFailed(err) {
			external = true
			return manual()
		}
		return err
	}
	return verifyDeployment(profile)
}

func verifyDeployment(profile string) error {
	for _, n := range []string{"wanxiang.schema.yaml", "wanxiang.table.bin"} {
		info, e := os.Lstat(filepath.Join(profile, "build", n))
		if e != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return errors.New("没有生成万象方案或词典")
		}
	}
	b, e := os.ReadFile(filepath.Join(profile, "build", "default.yaml"))
	if e != nil || !regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]*)?\{?[ \t]*schema:[ \t]*["']?wanxiang["']?[ \t]*(?:[,}#]|\r?$)`).Match(b) {
		return errors.New("未启用万象")
	}

	return nil
}
