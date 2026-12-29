package ime

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"toolnest/internal/core"
	"unsafe"
)

// 旧版不带 Authenticode 签名，只接受已核对发布摘要的版本。不能按名称运行注册表里的任意命令。
func legacyExecutable(cmd string) (string, error) {
	base := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "RimeSyncGo")
	for version, hash := range map[string]string{"1.3.0": "aaf9b797a5b0bd76ecc6a95a0cf7a357586b5e366382f0c6c7718cd779c67963", "1.3.1": "d0e4e36971190fdafbbe7d8a90d252b3dbe6ee02f0bb1be29a8734eac0a8889f", "1.4.0": "a8c4b633d74c78555944cd994afb275ffbf038f376ac37ffc019b9cc38eb6f96"} {
		path := filepath.Join(base, version, "RimeSync.exe")
		if !strings.EqualFold(cmd, "\""+path+"\" watch") {
			continue
		}
		if e := core.CheckDirectory(filepath.Dir(path)); e != nil {
			return "", e
		}
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() {
			break
		}
		return path, verifyFile(path, hash)
	}
	return "", errors.New("无法核实独立版的路径或版本，保留原有后台与自启")
}
func oldProcess(bin string) (bool, error) {
	h, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return false, e
	}
	defer windows.CloseHandle(h)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	count := 0
	for e = windows.Process32First(h, &pe); e == nil; e = windows.Process32Next(h, &pe) {
		if !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), "RimeSync.exe") {
			continue
		}
		var current, session uint32
		if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &current); err != nil {
			return false, err
		}
		if err := windows.ProcessIdToSessionId(pe.ProcessID, &session); err != nil {
			return false, err
		}
		if session != current {
			continue
		}
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if err != nil {
			return false, err
		}
		b := make([]uint16, 32768)
		n := uint32(len(b))
		err = windows.QueryFullProcessImageName(p, 0, &b[0], &n)
		windows.CloseHandle(p)
		if err != nil || !strings.EqualFold(windows.UTF16ToString(b[:n]), bin) || count != 0 {
			return false, errors.New("存在其他同步窗口或无法核对的进程，请先关闭独立版窗口")
		}
		count++
	}
	if !errors.Is(e, windows.ERROR_NO_MORE_FILES) {
		return false, e
	}
	return count == 1, nil
}
func restartOld(bin string) error {
	path, err := legacyExecutable("\"" + bin + "\" watch")
	if err != nil {
		return err
	}
	c := exec.Command(path, "watch")
	if err = c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
