package ime

import (
	"bytes"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

func protect(aad, raw []byte, seal bool) ([]byte, error) {
	if len(raw) == 0 || len(raw) > maxFile {
		return nil, errData
	}
	input := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	extra := windows.DataBlob{Size: uint32(len(aad)), Data: &aad[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&input, nil, &extra, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&input, nil, &extra, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return bytes.Clone(unsafe.Slice(out.Data, out.Size)), nil
}
func lock(root, name string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(filepath.Join(root, name))
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
}

type rime struct{ exe, profile, syncDir, name string }

func (d rime) dictionaryName() string { return d.name }

// 雾凇随终末地提供，个人同步与万象组件的安装、验证分开判断。
func (d rime) deployed(name string) (bool, error) {
	if !validDictName(name) {
		return false, errData
	}
	for _, suffix := range []string{".schema.yaml", ".table.bin"} {
		info, err := os.Stat(filepath.Join(d.profile, "build", name+suffix))
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return false, errors.New("输入方案文件异常，请检查终末地部署结果")
		}
	}
	return true, nil
}

func (d rime) dictionaries() ([]dictionary, error) {
	var dicts []dictionary
	for _, name := range []string{dictWanxiang, dictRimeIce} {
		ok, err := d.deployed(name)
		if err != nil {
			return nil, err
		}
		if ok {
			d.name = name
			dicts = append(dicts, d)
		}
	}
	return dicts, nil
}
func value(key registry.Key, name string, flags uint32) (string, error) {
	k, e := registry.OpenKey(key, "SOFTWARE\\Murchey\\EndfieldIME", registry.QUERY_VALUE|flags)
	if e != nil {
		return "", e
	}
	defer k.Close()
	v, _, e := k.GetStringValue(name)
	if e != nil {
		return "", e
	}
	if !filepath.IsAbs(v) {
		return "", errors.New("终末地目录无效")
	}
	return v, nil
}
func installation() (string, error) {
	return resolveInstallation(func(view uint32) (string, error) {
		return value(registry.LOCAL_MACHINE, "WeaselRoot", view)
	})
}

func resolveInstallation(lookup func(uint32) (string, error)) (string, error) {
	// 卸载后可能只剩登记项。仅在明确缺文件时尝试另一视图；拒绝访问不能触发重装。
	for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		base, err := lookup(view)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, name := range []string{"WeaselDeployer.exe", "EndfieldIMEServer.exe"} {
			var info os.FileInfo
			info, err = os.Lstat(filepath.Join(base, name))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if err != nil {
				return "", err
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return "", fmt.Errorf("终末地程序文件异常：%s", name)
			}
		}
		if err == nil {
			return base, nil
		}
	}
	return "", registry.ErrNotExist
}

func detect() (rime, error) {
	base, err := installation()
	if err != nil {
		return rime{}, errors.New("请先安装终末地输入法")
	}
	dir, err := value(registry.CURRENT_USER, "RimeUserDir", 0)
	if err != nil {
		return rime{}, err
	}
	exe := filepath.Join(base, "WeaselDeployer.exe")
	meta, err := os.ReadFile(filepath.Join(dir, "installation.yaml"))
	if err != nil {
		return rime{}, err
	}
	match := regexp.MustCompile("(?m)^installation_id:[ \\t]*\"?([a-zA-Z0-9_-]+)\"?[ \\t]*\\r?$").FindSubmatch(meta)
	if match == nil {
		return rime{}, errors.New("无法识别终末地设备目录")
	}
	return rime{exe: exe, profile: dir, syncDir: filepath.Join(dir, "sync", string(match[1]))}, nil
}
func (d rime) run(action, arg string) error {
	c := exec.Command(d.exe, "/dict", action, arg)
	c.Dir = filepath.Dir(d.exe)
	// 词典命令是控制台入口，GUI 父进程没有可继承的控制台。
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := c.Run(); err != nil {
		if deployerInitFailed(err) {
			return fmt.Errorf("终末地词典工具未能启动（%s）。请关闭终末地设置，确认输入服务运行后点「立即同步」。未确认的词库不会记为同步成功。%w", action, err)
		}
		return fmt.Errorf("词典工具 %s 失败：%w", action, err)
	}
	return nil
}
func (d rime) backup() ([]byte, error) {
	if !validDictName(d.name) {
		return nil, errData
	}
	// 仅确认为不存在才走新设备恢复。锁冲突、权限错误等绝不能当成空词库。
	if _, err := os.Stat(filepath.Join(d.profile, d.name+".userdb")); errors.Is(err, os.ErrNotExist) {
		return nil, errNewDevice
	} else if err != nil {
		return nil, err
	}
	path := filepath.Join(d.syncDir, d.name+".userdb.txt")
	old, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := d.run("backup", d.name); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > 8<<20 || (old != nil && old.ModTime().Equal(info.ModTime())) {
		return nil, errors.New("未找到新快照，请检查默认 sync 目录")
	}
	return os.ReadFile(path)
}
func (d rime) merge(data []byte) error {
	if !validDict(d.name, data) {
		return errData
	}
	dir, err := os.MkdirTemp(d.profile, "import-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	p := filepath.Join(dir, d.name+".userdb.txt")
	defer os.Remove(p)
	if err = os.WriteFile(p, data, 0600); err != nil {
		return err
	}
	return d.run("restore", p)
}
func imeProcesses() (server, deploying bool) {
	snap, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return false, true
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	err := windows.Process32First(snap, &pe)
	for ; err == nil; err = windows.Process32Next(snap, &pe) {
		switch strings.ToLower(windows.UTF16ToString(pe.ExeFile[:])) {
		case "weaseldeployer.exe":
			return server, true
		case "endfieldimeserver.exe":
			server = true
		}
	}
	// 未能读完进程列表时不能认定部署器已退出。
	return server, !errors.Is(err, windows.ERROR_NO_MORE_FILES)
}

func ready(manual bool) bool {
	server, deploying := imeProcesses()
	if !server || deploying || manual {
		return server && !deploying
	}
	var info = [2]uint32{8, 0}
	v, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&info[0])))
	now, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount").Call()
	return v != 0 && uint32(now)-info[1] >= 60000
}
