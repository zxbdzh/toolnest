package browser

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	command           = 0x8001
	foregroundChanged = 0x8002
	wmTimer           = 0x113
	wmHotkey          = 0x312
)

var (
	peek       = user.NewProc("PeekMessageW")
	getMessage = user.NewProc("GetMessageW")
	dispatch   = user.NewProc("DispatchMessageW")
	post       = user.NewProc("PostThreadMessageW")
	register   = user.NewProc("RegisterHotKey")
	unregister = user.NewProc("UnregisterHotKey")
	setHook    = user.NewProc("SetWinEventHook")
	unhook     = user.NewProc("UnhookWinEvent")
	setTimer   = user.NewProc("SetTimer")
	killTimer  = user.NewProc("KillTimer")
	// OUTOFCONTEXT 回调在注册线程上运行，只投递句柄，不在系统回调内操作窗口。
	onForeground = syscall.NewCallback(func(hook, event, hwnd, object, child, thread, at uintptr) uintptr {
		post.Call(uintptr(windows.GetCurrentThreadId()), foregroundChanged, hwnd, 0)
		return 0
	})
)

type message struct {
	window         uintptr
	id             uint32
	wparam, lparam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type service struct {
	mu       sync.Mutex
	requests chan func(*worker)
	done     chan struct{}
	tid      uintptr
	status   atomic.Value
}

type worker struct {
	batch
	key, hook, timer uintptr
	paused, stop     bool
	failure          string
}

func New(config Config) Service {
	s := &service{requests: make(chan func(*worker), 1), done: make(chan struct{})}
	ready := make(chan struct{})
	go s.loop(ready, &desktop{})
	<-ready
	finish, err := s.Prepare(config)
	if err == nil {
		finish(true)
	}
	return s
}

func (s *service) Status() Status { return s.status.Load().(Status) }

func (s *service) invoke(f func(*worker)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		return errors.New("浏览器显隐已停止")
	default:
	}
	ack := make(chan struct{})
	s.requests <- func(w *worker) { f(w); s.publish(w); close(ack) }
	if ok, _, err := post.Call(s.tid, command, 0, 0); ok == 0 {
		<-s.requests
		return err
	}
	select {
	case <-ack:
		return nil
	case <-s.done:
		return errors.New("浏览器显隐已停止")
	}
}

func (s *service) publish(w *worker) {
	s.status.Store(Status{Running: w.key != 0, Hidden: len(w.hidden), Error: w.failure, Detail: w.detail})
	// 只在有隐藏项时核对自行重现和关闭，不做定时恢复。
	if len(w.hidden) > 0 && w.timer == 0 {
		w.timer, _, _ = setTimer.Call(0, 0, 800, 0)
	}
	if len(w.hidden) == 0 && w.timer != 0 {
		killTimer.Call(0, w.timer)
		w.timer = 0
	}
}

func (s *service) loop(ready chan struct{}, platform system) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)
	if hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2); int32(hr) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	}
	if d, ok := platform.(*desktop); ok {
		defer func() {
			if d.manager != nil {
				d.manager.release()
			}
		}()
	}
	w := &worker{batch: batch{system: platform}}
	var msg message
	peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	s.tid = uintptr(windows.GetCurrentThreadId())
	w.recover()
	s.publish(w)
	close(ready)
	for !w.stop {
		ok, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		if msg.window != 0 {
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
			continue
		}
		switch msg.id {
		case command:
			select {
			case f := <-s.requests:
				f(w)
			default:
			}
		case wmHotkey:
			if !w.paused && w.key != 0 && msg.wparam == w.key {
				w.toggle()
				s.publish(w)
			}
		case foregroundChanged:
			if w.hook != 0 {
				w.observe(identify(msg.wparam))
			}
		case wmTimer:
			if msg.wparam == w.timer {
				w.reconcile()
				if len(w.hidden) == 0 {
					w.detail = ""
				}
				s.publish(w)
			}
		}
	}
	if w.hook != 0 {
		unhook.Call(w.hook)
	}
	if w.key != 0 {
		unregister.Call(0, w.key)
	}
	if w.timer != 0 {
		killTimer.Call(0, w.timer)
	}
	for _, release := range w.unmute {
		release()
	}
}

func (s *service) Prepare(c Config) (func(bool), error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var next, hook uintptr
	var problem error
	err := s.invoke(func(w *worker) {
		w.reconcile()
		if w.paused {
			problem = errors.New("浏览器设置正在保存")
			return
		}
		if c.Enabled {
			mods, vk, _ := parseKey(c.Hotkey)
			oldMods, oldVK, _ := parseKey(w.config.Hotkey)
			next = w.key
			if next == 0 || mods != oldMods || vk != oldVK {
				// 两个 ID 交替使用，注册失败或配置落盘失败都不会松开原键。
				next = 1 + w.key%2
				if ok, _, _ := register.Call(0, next, mods|0x4000, vk); ok == 0 {
					w.failure = "快捷键已占用或不可用，请更换组合键。"
					problem = errors.New(w.failure)
					return
				}
			}
			hook = w.hook
			if hook == 0 {
				hook, _, _ = setHook.Call(3, 3, 0, onForeground, 0, 0, 0) // EVENT_SYSTEM_FOREGROUND
				if hook == 0 {
					if next != w.key {
						unregister.Call(0, next)
					}
					w.failure = "无法监听前台窗口，请重新启用。"
					problem = errors.New(w.failure)
					return
				}
			}
		}
		w.paused = true
	})
	if err != nil || problem != nil {
		return nil, errors.Join(err, problem)
	}
	return func(commit bool) {
		s.invoke(func(w *worker) {
			w.paused = false
			if commit {
				next, w.key = w.key, next
				hook, w.hook = w.hook, hook
				w.config = c
				w.failure = ""
				if !c.Enabled || !c.Recall {
					w.recent = nil
				}
				if !c.Enabled {
					w.previous = window{}
					if len(w.hidden) == 0 {
						w.detail = ""
					}
				} else {
					w.observe(w.foreground())
				}
			}
			if next != 0 && next != w.key {
				unregister.Call(0, next)
			}
			if hook != 0 && hook != w.hook {
				unhook.Call(hook)
			}
		})
	}, nil
}
func (s *service) Restore() error {
	var problem error
	err := s.invoke(func(w *worker) { problem = w.restore() })
	return errors.Join(err, problem)
}
func (s *service) Close() {
	if s.invoke(func(w *worker) { w.stop = true }) == nil {
		<-s.done
	}
}
