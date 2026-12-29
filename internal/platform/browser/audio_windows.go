package browser

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole              = windows.NewLazySystemDLL("ole32.dll")
	coCreateInstance = ole.NewProc("CoCreateInstance")
	deviceEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidDevices       = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidManager       = windows.GUID{Data1: 0x77AA99A0, Data2: 0x1BD6, Data3: 0x484F, Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidControl       = windows.GUID{Data1: 0xBFB7FF88, Data2: 0x7239, Data3: 0x4FC9, Data4: [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D}}
	iidVolume        = windows.GUID{Data1: 0x87CE5498, Data2: 0x68D6, Data3: 0x44E5, Data4: [8]byte{0x92, 0x15, 0x6D, 0xA4, 0x7E, 0xF8, 0x83, 0xD8}}
)

type comObject struct{ methods *[16]uintptr }

func createCOM(class, iid *windows.GUID) *comObject {
	var obj *comObject
	coCreateInstance.Call(uintptr(unsafe.Pointer(class)), 0, 1, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	return obj
}

// 传给 COM 的输出指针在调用期间必须保持地址稳定。
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(o.methods[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hr
}
func (o *comObject) release() { o.call(2) }
func (o *comObject) query(iid *windows.GUID) *comObject {
	var obj *comObject
	o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	return obj
}

// 仅认默认输出设备上直接归属该 PID 的独占会话。多窗口、音频子进程、
// 跨进程会话和用户已静音的会话都不猜测归属，不改系统主音量。
func (d *desktop) mute(w window) func() {
	peers := 0
	for _, other := range d.windows(false) {
		if other.pid == w.pid {
			peers++
		}
	}
	if peers != 1 || !d.marked(w) {
		return nil
	}
	devices := createCOM(&deviceEnumerator, &iidDevices)
	if devices == nil {
		return nil
	}
	defer devices.release()
	var device, manager, sessions *comObject
	if devices.call(4, 0, 1, uintptr(unsafe.Pointer(&device))) != 0 {
		return nil
	} // GetDefaultAudioEndpoint
	defer device.release()
	if device.call(3, uintptr(unsafe.Pointer(&iidManager)), 23, 0, uintptr(unsafe.Pointer(&manager))) != 0 {
		return nil
	}
	defer manager.release()
	if manager.call(5, uintptr(unsafe.Pointer(&sessions))) != 0 {
		return nil
	} // GetSessionEnumerator
	defer sessions.release()
	var count uint32
	if sessions.call(3, uintptr(unsafe.Pointer(&count))) != 0 {
		return nil
	}
	var owned []*comObject
	for i := range count {
		var session *comObject
		if sessions.call(4, uintptr(i), uintptr(unsafe.Pointer(&session))) != 0 {
			continue
		}
		control := session.query(&iidControl)
		session.release()
		if control == nil {
			continue
		}
		var pid, state uint32
		if control.call(14, uintptr(unsafe.Pointer(&pid))) == 0 && pid == w.pid && control.call(3, uintptr(unsafe.Pointer(&state))) == 0 && state == 1 {
			if vol := control.query(&iidVolume); vol != nil {
				var muted int32
				if vol.call(6, uintptr(unsafe.Pointer(&muted))) == 0 && muted == 0 && vol.call(5, 1, 0) == 0 {
					owned = append(owned, vol)
				} else {
					vol.release()
				}
			}
		}
		control.release()
	}
	if len(owned) == 0 {
		return nil
	}
	return func() {
		for _, vol := range owned {
			vol.call(5, 0, 0)
			vol.release()
		}
	}
}
