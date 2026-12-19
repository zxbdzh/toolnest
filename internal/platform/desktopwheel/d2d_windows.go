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
	targetCreateGradientStopCollection = 9
	targetCreateLinearGradientBrush    = 10
	targetFillRectangle                = 17
	targetClear                        = 47
	targetBeginDraw                    = 48
	targetEndDraw                      = 49
	targetGetDpi                       = 52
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

// rainbowStops 是光带从左到右的颜色：红、橙、黄、绿、青、蓝、紫，等距排开、不流动。
var rainbowStops = [...]d2dGradientStop{
	{Position: 0, Color: d2dColor{R: 1, A: 1}},
	{Position: 1.0 / 6, Color: d2dColor{R: 1, G: 0.5, A: 1}},
	{Position: 2.0 / 6, Color: d2dColor{R: 1, G: 1, A: 1}},
	{Position: 3.0 / 6, Color: d2dColor{G: 1, A: 1}},
	{Position: 4.0 / 6, Color: d2dColor{G: 1, B: 1, A: 1}},
	{Position: 5.0 / 6, Color: d2dColor{B: 1, A: 1}},
	{Position: 1, Color: d2dColor{R: 0.5, B: 1, A: 1}},
}

// sweepStops 是亮光的颜色：两端透明，中间是近白带蓝的亮色。
var sweepStops = [...]d2dGradientStop{
	{Position: 0, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue}},
	{Position: 0.5, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue, A: sweepPeak}},
	{Position: 1, Color: d2dColor{R: sweepRed, G: sweepGreen, B: sweepBlue}},
}

// newRenderTarget 在窗口上建渲染目标；Direct2D 不可用时返回 nil，光带退回窗口类背景色。
func newRenderTarget(window uintptr, width, height int) unsafe.Pointer {
	if d2d1.Load() != nil {
		return nil
	}
	var factory unsafe.Pointer
	if result, _, _ := d2d1CreateFactory.Call(0, uintptr(unsafe.Pointer(&iidD2D1Factory)), 0, uintptr(unsafe.Pointer(&factory))); result != 0 || factory == nil {
		return nil
	}
	defer comCall(factory, comRelease)
	properties := d2dRenderTargetProperties{}
	hwnd := d2dHwndRenderTargetProperties{Window: window, Width: uint32(width), Height: uint32(height)}
	var target unsafe.Pointer
	if comCall(factory, factoryCreateHwndRenderTarget, uintptr(unsafe.Pointer(&properties)), uintptr(unsafe.Pointer(&hwnd)), uintptr(unsafe.Pointer(&target))) != 0 {
		return nil
	}
	return target
}

// draw 画一帧：整条线铺一道彩虹，再叠一道从左向右扫过的亮光。亮光两端不透明度为 0，和底色融为一体。
func (band *band) draw(width int, now time.Time) {
	if band.target == nil {
		band.target = newRenderTarget(band.window, width, bandHeight)
		band.targetWidth = width
	} else if width != band.targetWidth {
		size := d2dSizeU{Width: uint32(width), Height: bandHeight}
		comCall(band.target, targetResize, uintptr(unsafe.Pointer(&size)))
		band.targetWidth = width
	}
	if band.target == nil {
		return
	}
	comCall(band.target, targetBeginDraw)
	clear := d2dColor{}
	comCall(band.target, targetClear, uintptr(unsafe.Pointer(&clear)))
	// Direct2D 按窗口的 DPI 画，坐标单位不一定是像素；换算后彩虹才正好铺满窗口宽度。
	scale := band.dipScale()
	full := d2dRect{Right: float32(width) / scale, Bottom: bandHeight / scale}
	band.fillGradient(full, 0, float32(width)/scale, rainbowStops[:])
	x := BandSweep(now.Sub(band.startedAt), width) / scale
	band.fillGradient(full, x, x+bandSweepWidth/scale, sweepStops[:])
	if comCall(band.target, targetEndDraw, 0, 0) == d2dErrRecreateTarget {
		comCall(band.target, comRelease)
		band.target = nil
	}
}

// dipScale 返回渲染目标一个坐标单位对应的像素数：100% 缩放下是 1。读不到合理值时按 1 处理。
func (band *band) dipScale() float32 {
	dpiX, dpiY := float32(96), float32(96)
	comCall(band.target, targetGetDpi, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
	if scale := dpiY / 96; scale >= 0.5 && scale <= 4 {
		return scale
	}
	return 1
}

// fillGradient 用 stops 描述的横向渐变铺满 full，渐变从 fromX 画到 toX。
func (band *band) fillGradient(full d2dRect, fromX, toX float32, stops []d2dGradientStop) {
	var collection, brush unsafe.Pointer
	if comCall(band.target, targetCreateGradientStopCollection, uintptr(unsafe.Pointer(&stops[0])), uintptr(len(stops)), 0, 0, uintptr(unsafe.Pointer(&collection))) != 0 {
		return
	}
	defer comCall(collection, comRelease)
	line := d2dLinearGradient{StartX: fromX, EndX: toX}
	if comCall(band.target, targetCreateLinearGradientBrush, uintptr(unsafe.Pointer(&line)), 0, uintptr(collection), uintptr(unsafe.Pointer(&brush))) != 0 {
		return
	}
	defer comCall(brush, comRelease)
	comCall(band.target, targetFillRectangle, uintptr(unsafe.Pointer(&full)), uintptr(brush))
}
