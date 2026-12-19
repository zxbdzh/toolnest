//go:build windows

package desktopwheel

import (
	"golang.org/x/sys/windows"
	"syscall"
	"unsafe"
)

// 窗口只属于创建时所在的虚拟桌面，切换后不会跟过去。光带窗口用系统的虚拟桌面管理器
// （公开接口，Windows 10 起提供）把自己移到当前桌面。

var (
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	coInitializeEx   = ole32.NewProc("CoInitializeEx")
	coUninitialize   = ole32.NewProc("CoUninitialize")
	coCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidVirtualDesktopManager = windows.GUID{Data1: 0xAA509086, Data2: 0x5CA9, Data3: 0x4C25, Data4: [8]byte{0x8F, 0x95, 0x58, 0x9D, 0x3C, 0x07, 0xB4, 0x8A}}
	iidVirtualDesktopManager   = windows.GUID{Data1: 0xA5CD92FF, Data2: 0x29BE, Data3: 0x454C, Data4: [8]byte{0x8D, 0x04, 0xD8, 0x28, 0x79, 0xFB, 0x3F, 0x1B}}
)

const (
	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1
)

// IVirtualDesktopManager::MoveWindowToDesktop 的虚表下标（IUnknown 占 0–2，IsWindowOnCurrentVirtualDesktop 占 3）。
const desktopManagerMoveWindowToDesktop = 5

// initDesktops 初始化本线程的 COM 并取得虚拟桌面管理器；失败时光带留在创建时的桌面。
func (band *band) initDesktops() {
	if ole32.Load() != nil {
		return
	}
	// S_FALSE（线程已初始化）时不能再 CoUninitialize，否则会替别的调用多减一次计数。
	if result, _, _ := coInitializeEx.Call(0, coinitApartmentThreaded); result == 0 {
		band.comReady = true
	}
	var manager unsafe.Pointer
	if result, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidVirtualDesktopManager)), 0, clsctxInprocServer, uintptr(unsafe.Pointer(&iidVirtualDesktopManager)), uintptr(unsafe.Pointer(&manager))); result != 0 {
		return
	}
	band.desktops = manager
	// 窗口建在当前桌面上，初始桌面取注册表里的当前桌面。
	_, current := readDesktops()
	if len(current) != guidSize {
		return
	}
	copy((*[guidSize]byte)(unsafe.Pointer(&band.desktop))[:], current)
}

func (band *band) releaseDesktops() {
	if band.desktops != nil {
		release(band.desktops)
		band.desktops = nil
	}
	if band.comReady {
		coUninitialize.Call()
		band.comReady = false
	}
}

// followDesktop 在当前虚拟桌面变化时把光带窗口移过去。
func (band *band) followDesktop() {
	if band.desktops == nil {
		return
	}
	_, current := readDesktops()
	if len(current) != guidSize {
		return
	}
	var desktop windows.GUID
	copy((*[guidSize]byte)(unsafe.Pointer(&desktop))[:], current)
	if desktop == band.desktop {
		return
	}
	if moveWindowToDesktop(band.desktops, band.window, &desktop) == 0 {
		band.desktop = desktop
	}
}

// moveWindowToDesktop 把窗口移到指定虚拟桌面，返回 HRESULT。
// 指针参数只在调用表达式里转成 uintptr：转早了的话，中途一次垃圾回收移动栈，地址就失效。
func moveWindowToDesktop(manager unsafe.Pointer, window uintptr, desktop *windows.GUID) uintptr {
	methods := (*[64]uintptr)(*(*unsafe.Pointer)(manager))
	result, _, _ := syscall.SyscallN(methods[desktopManagerMoveWindowToDesktop], uintptr(manager), window, uintptr(unsafe.Pointer(desktop)))
	return result
}

// release 释放 COM 对象的引用（IUnknown::Release 是虚表第 3 个方法）。
func release(object unsafe.Pointer) {
	methods := (*[64]uintptr)(*(*unsafe.Pointer)(object))
	syscall.SyscallN(methods[2], uintptr(object))
}
