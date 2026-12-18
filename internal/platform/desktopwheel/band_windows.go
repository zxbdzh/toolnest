//go:build windows

package desktopwheel

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	bandPoll     = 30 * time.Millisecond
	bandFadeStep = 16 * time.Millisecond
	bandHeight   = 2

	// bandTimer 是光带窗口的定时器编号，wmTimer 是它的消息。
	bandTimer = 1
	wmTimer   = 0x0113
	// bandColor 是 #718da8 的 COLORREF（0x00BBGGRR），bandOpacity 约 70%。
	bandColor   = 0x00A88D71
	bandOpacity = 0.7

	wsPopup          = 0x80000000
	wsCaption        = 0x00C00000
	wsExTopmost      = 0x00000008
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	wsExToolWindow   = 0x00000080
	wsExTransparent  = 0x00000020
	swHide           = 0
	swShowNoActivate = 4
	swpNoActivate    = 0x0010
	lwaAlpha         = 0x02
	vkLButton        = 1
	vkRButton        = 2
	vkMButton        = 4
)

var (
	registerClassEx          = user32.NewProc("RegisterClassExW")
	createWindowEx           = user32.NewProc("CreateWindowExW")
	destroyWindow            = user32.NewProc("DestroyWindow")
	defWindowProc            = user32.NewProc("DefWindowProcW")
	setWindowPos             = user32.NewProc("SetWindowPos")
	showWindow               = user32.NewProc("ShowWindow")
	setLayeredWindowAttrs    = user32.NewProc("SetLayeredWindowAttributes")
	getCursorPos             = user32.NewProc("GetCursorPos")
	getAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	getForegroundWindow      = user32.NewProc("GetForegroundWindow")
	getWindowRect            = user32.NewProc("GetWindowRect")
	getWindowLong            = user32.NewProc("GetWindowLongPtrW")
	getWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	getClassName             = user32.NewProc("GetClassNameW")
	createSolidBrush         = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
	// 回调槽位有限且不回收，只创建一次。
	bandCallback = syscall.NewCallback(bandProc)
	bandClass    sync.Once
	bandBrush    uintptr

	setTimer   = user32.NewProc("SetTimer")
	activeBand atomic.Pointer[band]
)

// windowClass 对应 Win32 WNDCLASSEXW。
type windowClass struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// band 是光标所在屏幕顶部的提示线：轮询光标，判定后在分层窗口里显示。
type band struct {
	hint     atomic.Bool
	activeAt atomic.Int64  // 最近一次进入、移动或滚动的时刻（Unix 纳秒）
	ready    chan struct{} // 线程号确定后关闭，Stop 才知道往哪个线程发退出消息
	stopped  chan struct{}

	// 以下只在轮询线程里读写。
	window     uintptr
	thread     uint32
	shown      bool
	want       bool
	from       float64
	changedAt  time.Time
	last       point
	wasInZone  bool
	foreground uintptr
	elevated   bool
}

// run 在独立线程上建窗口并跑消息循环：窗口线程必须自己处理消息，背景色才会画出来；
// 定时器到点时轮询一次。ready 在线程号确定后关闭。
func (band *band) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(band.stopped)
	id, _, _ := getCurrentThreadId.Call()
	band.thread = uint32(id)
	close(band.ready)
	// 建不出窗口就没有光带，不影响滚轮切换。
	band.window = bandWindow()
	if band.window == 0 {
		return
	}
	activeBand.Store(band)
	defer func() {
		activeBand.Store(nil)
		destroyWindow.Call(band.window)
	}()
	setTimer.Call(band.window, bandTimer, uintptr(bandPoll.Milliseconds()), 0)
	var msg message
	for {
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			return
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// step 轮询一次并返回下一次轮询间隔。
func (band *band) step() time.Duration {
	now := time.Now()
	var cursor point
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); ok == 0 {
		return bandPoll
	}
	monitor, ok := monitorAt(cursor)
	inZone := ok && cursor.Y-monitor.Monitor.Top < ZoneHeight
	want := false
	if inZone && band.hint.Load() {
		if cursor != band.last || !band.wasInZone {
			band.activeAt.Store(now.UnixNano())
		}
		want = BandVisible(BandState{
			Hint:    true,
			InZone:  true,
			Button:  buttonHeld(),
			Blocked: band.blocked(monitor.Monitor),
			Idle:    time.Duration(now.UnixNano() - band.activeAt.Load()),
		})
	}
	band.last, band.wasInZone = cursor, inZone
	return band.apply(want, monitor.Monitor, now)
}

// apply 把光带推向目标状态并返回下一次轮询间隔；淡入淡出期间加密轮询。
func (band *band) apply(want bool, monitor rect, now time.Time) time.Duration {
	if want != band.want {
		band.from, band.want, band.changedAt = BandAlpha(band.from, band.want, now.Sub(band.changedAt)), want, now
	}
	alpha := BandAlpha(band.from, band.want, now.Sub(band.changedAt))
	if alpha <= 0 {
		if band.shown {
			showWindow.Call(band.window, swHide)
			band.shown = false
		}
		return bandPoll
	}
	if want {
		setWindowPos.Call(band.window, ^uintptr(0), uintptr(int(monitor.Left)), uintptr(int(monitor.Top)), uintptr(monitor.Right-monitor.Left), bandHeight, swpNoActivate)
	}
	setLayeredWindowAttrs.Call(band.window, 0, uintptr(alpha*bandOpacity*255), lwaAlpha)
	if !band.shown {
		showWindow.Call(band.window, swShowNoActivate)
		band.shown = true
	}
	if alpha < 1 {
		return bandFadeStep
	}
	return bandPoll
}

// blocked 判断此刻滚轮不会触发：前台窗口全屏盖住光标所在屏幕，或属于管理员进程。
func (band *band) blocked(monitor rect) bool {
	hwnd, _, _ := getForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}
	var bounds rect
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
	style, _, _ := getWindowLong.Call(hwnd, ^uintptr(15)) // GWL_STYLE = -16
	if style&wsCaption == 0 && covers(bounds, monitor) && !isDesktop(hwnd) {
		return true
	}
	if hwnd != band.foreground {
		band.foreground, band.elevated = hwnd, elevatedProcess(hwnd)
	}
	return band.elevated
}

// bandWindow 创建一个透明、置顶、鼠标穿透、不抢焦点的弹出窗口；内容由类背景色绘制。
func bandWindow() uintptr {
	name, _ := windows.UTF16PtrFromString("ToolNestDesktopBand")
	bandClass.Do(func() {
		bandBrush, _, _ = createSolidBrush.Call(bandColor)
		class := windowClass{Size: uint32(unsafe.Sizeof(windowClass{})), WndProc: bandCallback, Background: bandBrush, ClassName: name}
		registerClassEx.Call(uintptr(unsafe.Pointer(&class)))
		runtime.KeepAlive(class)
	})
	hwnd, _, _ := createWindowEx.Call(wsExLayered|wsExTransparent|wsExNoActivate|wsExToolWindow|wsExTopmost,
		uintptr(unsafe.Pointer(name)), 0, wsPopup, 0, 0, 0, 0, 0, 0, 0, 0)
	runtime.KeepAlive(name)
	return hwnd
}

// bandProc 在窗口线程上处理消息：定时器到点就轮询一次并重设间隔，其余交给系统默认处理，背景色也由它画出。
func bandProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if message == wmTimer {
		if band := activeBand.Load(); band != nil {
			setTimer.Call(hwnd, bandTimer, uintptr(band.step().Milliseconds()), 0)
		}
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func covers(window, monitor rect) bool {
	return window.Left <= monitor.Left && window.Top <= monitor.Top && window.Right >= monitor.Right && window.Bottom >= monitor.Bottom
}

// isDesktop 排除桌面窗口：它也没有标题栏且盖满屏幕，但用户点桌面时不该算全屏。
func isDesktop(hwnd uintptr) bool {
	var buffer [32]uint16
	n, _, _ := getClassName.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if n == 0 {
		return false
	}
	name := windows.UTF16ToString(buffer[:n])
	return name == "Progman" || name == "WorkerW"
}

func elevatedProcess(hwnd uintptr) bool {
	var pid uint32
	getWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false
	}
	// 打不开进程或令牌就按更高权限处理：光带不能在没有管理员权限的地方亮起来。
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return true
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return true
	}
	defer token.Close()
	var elevated, returned uint32
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), uint32(unsafe.Sizeof(elevated)), &returned); err != nil {
		return true
	}
	return elevated != 0
}

func buttonHeld() bool {
	for _, key := range []uintptr{vkLButton, vkRButton, vkMButton} {
		state, _, _ := getAsyncKeyState.Call(key)
		if int16(state) < 0 {
			return true
		}
	}
	return false
}
