package browser

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user       = windows.NewLazySystemDLL("user32.dll")
	isVisible  = user.NewProc("IsWindowVisible")
	isIconic   = user.NewProc("IsIconic")
	hung       = user.NewProc("IsHungAppWindow")
	getWindow  = user.NewProc("GetWindow")
	getLong    = user.NewProc("GetWindowLongW")
	showWindow = user.NewProc("ShowWindow")
	activate   = user.NewProc("SetForegroundWindow")
	getProp    = user.NewProc("GetPropW")
	setProp    = user.NewProc("SetPropW")
	removeProp = user.NewProc("RemovePropW")
	marker, _  = windows.UTF16PtrFromString("ToolNest.Browser.Hidden.v1")
	// 未启用时只查询窗口标记，不查其他应用的进程路径。
	markedCallback = syscall.NewCallback(func(hwnd uintptr, data unsafe.Pointer) uintptr {
		if pid, _, _ := getProp.Call(hwnd, uintptr(unsafe.Pointer(marker))); pid != 0 {
			appendBrowser(hwnd, data)
		}
		return 1
	})
	enumCallback = syscall.NewCallback(appendBrowser)
)

func appendBrowser(hwnd uintptr, data unsafe.Pointer) uintptr {
	if w := identify(hwnd); w.kind != 0 {
		list := (*[]window)(data)
		*list = append(*list, w)
	}
	return 1
}

func pidOf(hwnd uintptr) uint32 {
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return pid
}

func identify(hwnd uintptr) window {
	w := window{handle: hwnd, pid: pidOf(hwnd)}
	if w.pid == 0 {
		return w
	}
	var class [80]uint16
	n, _ := windows.GetClassName(windows.HWND(hwnd), &class[0], int32(len(class)))
	name := windows.UTF16ToString(class[:n])
	if name != "Chrome_WidgetWin_1" && name != "MozillaWindowClass" {
		return w
	}
	// 过滤有主人的对话框、工具浮窗和浏览器后台消息窗。
	owner, _, _ := getWindow.Call(hwnd, 4)          // GW_OWNER
	style, _, _ := getLong.Call(hwnd, ^uintptr(15)) // GWL_STYLE
	ex, _, _ := getLong.Call(hwnd, ^uintptr(19))    // GWL_EXSTYLE
	if owner != 0 || style&0x00080000 == 0 || ex&0x80 != 0 {
		return w
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, w.pid)
	if err != nil {
		return w
	}
	defer windows.CloseHandle(process)
	var path [1024]uint16
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(process, 0, &path[0], &size) != nil {
		return w
	}
	exe := strings.ToLower(filepath.Base(windows.UTF16ToString(path[:size])))
	if name == "MozillaWindowClass" {
		if exe == "firefox.exe" {
			w.kind = Firefox
		}
	} else {
		w.kind = map[string]Kind{"msedge.exe": Edge, "chrome.exe": Chrome, "brave.exe": Brave}[exe]
	}
	return w
}

type desktop struct{ manager *comObject }

func (*desktop) foreground() window { return identify(uintptr(windows.GetForegroundWindow())) }
func (*desktop) windows(onlyMarked bool) []window {
	var list []window
	callback := enumCallback
	if onlyMarked {
		callback = markedCallback
	}
	windows.EnumWindows(callback, unsafe.Pointer(&list))
	return list
}

func (*desktop) visible(w window) bool {
	v, _, _ := isVisible.Call(w.handle)
	return v != 0 && w.pid != 0 && w.pid == pidOf(w.handle)
}
func (*desktop) minimized(w window) bool {
	v, _, _ := isIconic.Call(w.handle)
	return v != 0
}

// 只读公开的 IVirtualDesktopManager；不能确认归属时不抢焦点，也不跨桌面批量操作。
func (d *desktop) current(w window) bool {
	if d.manager == nil {
		var (
			clsidVirtualDesktopManager = windows.GUID{Data1: 0xAA509086, Data2: 0x5CA9, Data3: 0x4C25, Data4: [8]byte{0x8F, 0x95, 0x58, 0x9D, 0x3C, 0x07, 0xB4, 0x8A}}
			iidVirtualDesktopManager   = windows.GUID{Data1: 0xA5CD92FF, Data2: 0x29BE, Data3: 0x454C, Data4: [8]byte{0x8D, 0x04, 0xD8, 0x28, 0x79, 0xFB, 0x3F, 0x1B}}
		)
		d.manager = createCOM(&clsidVirtualDesktopManager, &iidVirtualDesktopManager)
		if d.manager == nil {
			return false
		}
	}
	var current int32
	if d.manager.call(3, w.handle, uintptr(unsafe.Pointer(&current))) != 0 {
		d.manager.release()
		d.manager = nil
		return false
	}
	return current != 0
}

// 标记跟随 HWND 的生命周期。必须同时匹配浏览器、进程及标记，不能只凭旧句柄恢复。
func (d *desktop) marked(w window) bool {
	pid, _, _ := getProp.Call(w.handle, uintptr(unsafe.Pointer(marker)))
	if w.kind == 0 || pid != uintptr(w.pid) || pid == 0 || w.pid != pidOf(w.handle) {
		return false
	}
	if d.visible(w) {
		removeProp.Call(w.handle, uintptr(unsafe.Pointer(marker)))
		return false
	}
	return true
}

func responsive(w window) bool {
	v, _, _ := hung.Call(w.handle)
	return v == 0
}

func (d *desktop) hide(w window) bool {
	if w.kind == 0 || !d.visible(w) || d.minimized(w) || !d.current(w) || !responsive(w) || identify(w.handle) != w {
		return false
	}
	ok, _, _ := setProp.Call(w.handle, uintptr(unsafe.Pointer(marker)), uintptr(w.pid))
	if ok == 0 {
		return false
	}
	showWindow.Call(w.handle, 0) // SW_HIDE 不改变窗口位置及最大化状态
	return d.marked(w)
}
func (d *desktop) show(w window) bool {
	if !d.marked(w) || !responsive(w) || identify(w.handle) != w {
		return false
	}
	showWindow.Call(w.handle, 8) // SW_SHOWNA
	return d.visible(w)
}
func (d *desktop) focus(w window) {
	if !d.visible(w) || !d.current(w) || !responsive(w) {
		return
	}
	if d.minimized(w) {
		showWindow.Call(w.handle, 9)
	}
	activate.Call(w.handle)
}
