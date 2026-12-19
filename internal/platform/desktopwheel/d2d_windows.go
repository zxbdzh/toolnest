//go:build windows

package desktopwheel

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 光带用 Direct2D 画：线条和亮光在显卡上合成，CPU 每帧只发几条绘制指令。这里只包了用到的几个接口方法，
// 虚表下标按本机 Windows SDK 10.0.26100.0 的 d2d1.h 数出来，结构体大小在 layout 测试里核对。

var (
	d2d1              = windows.NewLazySystemDLL("d2d1.dll")
	d2d1CreateFactory = d2d1.NewProc("D2D1CreateFactory")
	iidD2D1Factory    = windows.GUID{Data1: 0x06152247, Data2: 0x6f50, Data3: 0x465a, Data4: [8]byte{0x92, 0x45, 0x11, 0x8b, 0xfd, 0x3b, 0x60, 0x07}}
)

// COM 对象虚表里 Release 的下标。
const comRelease = 2

// ID2D1Factory 的虚表下标：IUnknown 占 0–2，CreateHwndRenderTarget 是第 12 个方法。
const factoryCreateHwndRenderTarget = 14

// ID2D1RenderTarget 的虚表下标：IUnknown 占 0–2，ID2D1Object::GetFactory 占 3；
// HwndRenderTarget 继承它，Resize 排在它 53 个方法之后。
const (
	targetCreateSolidColorBrush        = 8
	targetCreateGradientStopCollection = 9
	targetCreateLinearGradientBrush    = 10
	targetFillRectangle                = 17
	targetClear                        = 47
	targetBeginDraw                    = 48
	targetEndDraw                      = 49
	targetResize                       = 58
)

// d2dErrRecreateTarget 表示显卡设备丢失，需要重建渲染目标。
const d2dErrRecreateTarget = 0x8899000C

// 以下结构体对应 d2d1.h 里的同名结构，字段顺序和大小必须一致。
type (
	d2dPixelFormat            struct{ Format, AlphaMode uint32 }
	d2dRenderTargetProperties struct {
		Type        uint32
		PixelFormat d2dPixelFormat
		AlphaMode   uint32
		DpiX, DpiY  float32
		Usage       uint32
		MinLevel    uint32
	}
	d2dHwndRenderTargetProperties struct {
		Window         uintptr
		Width, Height  uint32
		PresentOptions uint32
	}
	d2dSizeU        struct{ Width, Height uint32 }
	d2dColor        struct{ R, G, B, A float32 }
	d2dRect         struct{ Left, Top, Right, Bottom float32 }
	d2dGradientStop struct {
		Position float32
		Color    d2dColor
	}
	d2dLinearGradient struct{ StartX, StartY, EndX, EndY float32 }
)

// comCall 调用 COM 对象虚表里的第 index 个方法，this 作为第一个参数；返回 HRESULT。
// COM 对象第一个字段是虚表指针，接口指针统一用 unsafe.Pointer 保存。
func comCall(object unsafe.Pointer, index int, args ...uintptr) uintptr {
	methods := (*[64]uintptr)(*(*unsafe.Pointer)(object))
	all := append([]uintptr{methods[index], uintptr(object)}, args...)
	result, _, _ := syscall.SyscallN(all[0], all[1:]...)
	return result
}

// renderTarget 是光带窗口上的 Direct2D 渲染目标，底色画刷随它一起创建。
type renderTarget struct {
	target unsafe.Pointer
	brush  unsafe.Pointer
}

// newRenderTarget 在窗口上建渲染目标；Direct2D 不可用时返回零值，光带退回窗口类背景色。
func newRenderTarget(window uintptr, width, height int) renderTarget {
	if d2d1.Load() != nil {
		return renderTarget{}
	}
	var factory unsafe.Pointer
	if result, _, _ := d2d1CreateFactory.Call(0, uintptr(unsafe.Pointer(&iidD2D1Factory)), 0, uintptr(unsafe.Pointer(&factory))); result != 0 || factory == nil {
		return renderTarget{}
	}
	defer comCall(factory, comRelease)
	var created renderTarget
	properties := d2dRenderTargetProperties{}
	hwnd := d2dHwndRenderTargetProperties{Window: window, Width: uint32(width), Height: uint32(height)}
	if comCall(factory, factoryCreateHwndRenderTarget, uintptr(unsafe.Pointer(&properties)), uintptr(unsafe.Pointer(&hwnd)), uintptr(unsafe.Pointer(&created.target))) != 0 || created.target == nil {
		return renderTarget{}
	}
	color := d2dColor{R: bandRed, G: bandGreen, B: bandBlue, A: 1}
	if comCall(created.target, targetCreateSolidColorBrush, uintptr(unsafe.Pointer(&color)), 0, uintptr(unsafe.Pointer(&created.brush))) != 0 {
		created.brush = nil
	}
	return created
}

func (target renderTarget) release() {
	if target.brush != nil {
		comCall(target.brush, comRelease)
	}
	if target.target != nil {
		comCall(target.target, comRelease)
	}
}

// draw 画一帧：先铺满底色，再叠一道从左向右扫过的亮光。亮光两端不透明度为 0，和底色融为一体。
func (band *band) draw(width int, now time.Time) {
	if band.target.target == nil {
		band.target = newRenderTarget(band.window, width, bandHeight)
		band.targetWidth = width
	} else if width != band.targetWidth {
		size := d2dSizeU{Width: uint32(width), Height: bandHeight}
		comCall(band.target.target, targetResize, uintptr(unsafe.Pointer(&size)))
		band.targetWidth = width
	}
	if band.target.target == nil {
		return
	}
	comCall(band.target.target, targetBeginDraw)
	clear := d2dColor{}
	comCall(band.target.target, targetClear, uintptr(unsafe.Pointer(&clear)))
	full := d2dRect{Right: float32(width), Bottom: bandHeight}
	comCall(band.target.target, targetFillRectangle, uintptr(unsafe.Pointer(&full)), uintptr(band.target.brush))
	band.drawSweep(full, BandSweep(now.Sub(band.startedAt), width))
	if comCall(band.target.target, targetEndDraw, 0, 0) == d2dErrRecreateTarget {
		band.target.release()
		band.target = renderTarget{}
	}
}

// drawSweep 在横坐标 x 处画亮光：一条中间亮、两端透明的横向渐变。
func (band *band) drawSweep(full d2dRect, x float32) {
	var stops, brush unsafe.Pointer
	colors := [3]d2dGradientStop{
		{Position: 0, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue}},
		{Position: 0.5, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue, A: sweepPeak}},
		{Position: 1, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue}},
	}
	if comCall(band.target.target, targetCreateGradientStopCollection, uintptr(unsafe.Pointer(&colors[0])), uintptr(len(colors)), 0, 0, uintptr(unsafe.Pointer(&stops))) != 0 {
		return
	}
	defer comCall(stops, comRelease)
	line := d2dLinearGradient{StartX: x, EndX: x + bandSweepWidth}
	if comCall(band.target.target, targetCreateLinearGradientBrush, uintptr(unsafe.Pointer(&line)), 0, uintptr(stops), uintptr(unsafe.Pointer(&brush))) != 0 {
		return
	}
	defer comCall(brush, comRelease)
	comCall(band.target.target, targetFillRectangle, uintptr(unsafe.Pointer(&full)), uintptr(brush))
}
