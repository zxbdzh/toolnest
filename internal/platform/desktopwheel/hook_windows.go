//go:build windows

package desktopwheel

import (
	"errors"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	whMouseLL               = 14
	hcAction                = 0
	wmMouseWheel            = 0x020A
	wmQuit                  = 0x0012
	llmhfInjected           = 0x00000001
	monitorDefaultToNearest = 2
	inputKeyboard           = 1
	keyEventKeyUp           = 0x0002
	vkLWin, vkLControl      = 0x5B, 0xA2
	vkLeft, vkRight         = 0x25, 0x27
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	setWindowsHookEx    = user32.NewProc("SetWindowsHookExW")
	unhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	callNextHookEx      = user32.NewProc("CallNextHookEx")
	getMessage          = user32.NewProc("GetMessageW")
	translateMessage    = user32.NewProc("TranslateMessage")
	dispatchMessage     = user32.NewProc("DispatchMessageW")
	postThreadMessage   = user32.NewProc("PostThreadMessageW")
	monitorFromPoint    = user32.NewProc("MonitorFromPoint")
	getMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	sendInput           = user32.NewProc("SendInput")
	getCurrentThreadId  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentThreadId")
	// 回调槽位有限且不回收，只创建一次。
	mouseCallback = syscall.NewCallback(mouseProc)
	active        atomic.Pointer[Hook]
)

type point struct{ X, Y int32 }

type mouseHookStruct struct {
	Point     point
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type keyboardInput struct {
	Vk, Scan  uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// input 对应 Win32 INPUT：x64 下固定 40 字节，按键内容从 8 字节对齐处开始。
type input struct {
	Type uint32
	_    uint32
	Keys keyboardInput
	_    [8]byte
}

type message struct {
	Window  uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	_       uint32
	Point   point
}

// Hook 是已安装的滚轮钩子；Stop 之前一直在后台接管顶部触发区的滚轮。
type Hook struct {
	events chan int
	done   chan struct{}
	thread uint32
	loop   atomic.Bool
	band   *band
}

// Start 在独立线程安装低级鼠标钩子。MyGo 占用主线程，钩子不能装在主线程。
func Start() (*Hook, error) {
	hook := &Hook{events: make(chan int, 1), done: make(chan struct{})}
	ready := make(chan error, 1)
	go hook.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	desktops, current := readDesktops()
	hook.loop.Store(LoopAvailable(desktops, current))

	hook.band = &band{ready: make(chan struct{}), stopped: make(chan struct{})}
	go hook.band.run()
	<-hook.band.ready
	go hook.worker()
	return hook, nil
}

// Stop 退出钩子线程并卸载钩子。
func (hook *Hook) Stop() {
	postThreadMessage.Call(uintptr(hook.thread), wmQuit, 0, 0)
	<-hook.done
	postThreadMessage.Call(uintptr(hook.band.thread), wmQuit, 0, 0)
	<-hook.band.stopped
}

// LoopAvailable 报告最近一次读取是否拿到了可循环的桌面列表。
func (hook *Hook) LoopAvailable() bool { return hook.loop.Load() }

// SetHint 开关触发区光带；关掉后光带淡出，滚轮切换不受影响。
func (hook *Hook) SetHint(on bool) {
	if hook != nil && hook.band != nil {
		hook.band.hint.Store(on)
	}
}
func (hook *Hook) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	active.Store(hook)
	handle, _, err := setWindowsHookEx.Call(whMouseLL, mouseCallback, 0, 0)
	if handle == 0 {
		active.Store(nil)
		if err == nil {
			err = errors.New("鼠标钩子安装失败")
		}
		ready <- err
		return
	}
	id, _, _ := getCurrentThreadId.Call()
	hook.thread = uint32(id)
	ready <- nil
	var msg message
	for {
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
	unhookWindowsHookEx.Call(handle)
	active.Store(nil)
	close(hook.done)
}

// mouseProc 是系统回调：只判定是否吞掉事件并投递滚轮方向，耗时工作交给工作协程，避免超过钩子时限被系统卸载。
func mouseProc(code int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	if code == hcAction && wParam == wmMouseWheel {
		event := (*mouseHookStruct)(lParam)
		if event.Flags&llmhfInjected == 0 && inZone(event.Point) {
			if hook := active.Load(); hook != nil {
				select {
				case hook.events <- int(int16(event.MouseData >> 16)):
				default:
				}
			}
			return 1
		}
	}
	result, _, _ := callNextHookEx.Call(0, uintptr(code), wParam, uintptr(lParam))
	return result
}

// worker 在钩子线程之外读注册表并模拟按键。
func (hook *Hook) worker() {
	var last time.Time
	for {
		select {
		case <-hook.done:
			return
		case delta := <-hook.events:
			desktops, current := readDesktops()

			hook.band.activeAt.Store(time.Now().UnixNano())
			hook.loop.Store(LoopAvailable(desktops, current))
			presses := Decide(delta, time.Since(last), desktops, current)
			if presses == 0 {
				continue
			}
			last = time.Now()
			for range max(presses, -presses) {
				sendDesktopKey(presses > 0)
			}
		}
	}
}

// readDesktops 读取资源管理器写入的桌面列表和当前桌面；读不到时返回 nil，由 Decide 退回不循环。
func readDesktops() (desktops, current []byte) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\VirtualDesktops`, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer key.Close()
	desktops, _, _ = key.GetBinaryValue("VirtualDesktopIDs")
	current, _, _ = key.GetBinaryValue("CurrentVirtualDesktop")
	return desktops, current
}

// inZone 判断光标是否在所在屏幕顶部 ZoneHeight 像素内。
// inZone 判断光标是否在所在屏幕顶部 ZoneHeight 像素内。
func inZone(cursor point) bool {
	info, ok := monitorAt(cursor)
	return ok && cursor.Y-info.Monitor.Top < ZoneHeight
}

// monitorAt 返回光标所在屏幕的信息；取不到时 ok 为 false。
func monitorAt(cursor point) (monitorInfo, bool) {
	packed := uintptr(uint32(cursor.X)) | uintptr(uint32(cursor.Y))<<32
	monitor, _, _ := monitorFromPoint.Call(packed, monitorDefaultToNearest)
	if monitor == 0 {
		return monitorInfo{}, false
	}
	var info monitorInfo
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return monitorInfo{}, false
	}
	return info, true
}

// sendDesktopKey 模拟一次 Ctrl+Win+→（right）或 Ctrl+Win+←。
func sendDesktopKey(right bool) {
	arrow := uint16(vkLeft)
	if right {
		arrow = vkRight
	}
	events := [6]input{
		keyInput(vkLWin, 0), keyInput(vkLControl, 0), keyInput(arrow, 0),
		keyInput(arrow, keyEventKeyUp), keyInput(vkLControl, keyEventKeyUp), keyInput(vkLWin, keyEventKeyUp),
	}
	sendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
}

func keyInput(vk uint16, flags uint32) input {
	return input{Type: inputKeyboard, Keys: keyboardInput{Vk: vk, Flags: flags}}
}
