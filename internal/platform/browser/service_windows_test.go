package browser

import "testing"

// 真实 Win32 消息循环，窗口替身。只向本测试的线程投递消息，不注册系统热键。
func TestBrowserNativeLoop(t *testing.T) {
	f := &fake{front: edge, hidden: map[window]bool{}}
	s := &service{requests: make(chan func(*worker), 1), done: make(chan struct{})}
	ready := make(chan struct{})
	go s.loop(ready, f)
	<-ready
	defer s.Close()
	if err := s.invoke(func(w *worker) { w.config = Default(); w.key = 1 }); err != nil {
		t.Fatal(err)
	}
	if ok, _, err := post.Call(s.tid, wmHotkey, 1, 0); ok == 0 {
		t.Fatal(err)
	}
	finish, err := s.Prepare(Default())
	if err != nil {
		t.Fatal(err)
	}
	if s.Status().Hidden != 1 {
		t.Fatal(s.Status())
	}
	finish(false)
	if !s.Status().Running || s.Status().Hidden != 1 {
		t.Fatal("cancel lost hotkey or window")
	}
	if err := s.Restore(); err != nil || s.Status().Hidden != 0 {
		t.Fatal(err, s.Status())
	}
}
