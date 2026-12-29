package browser

import (
	"slices"
	"testing"
)

var (
	edge   = window{1, 11, Edge}
	other  = window{2, 11, Edge}
	chrome = window{3, 22, Chrome}
	remote = window{4, 33, Chrome}
	mini   = window{5, 44, Edge}
	app    = window{6, 55, 0}
)

type fake struct {
	front, focused, fail window
	hidden               map[window]bool
	muted                bool
}

func (f *fake) foreground() window    { return f.front }
func (f *fake) windows(bool) []window { return []window{app, edge, other, chrome, remote, mini} }
func (*fake) current(w window) bool   { return w != remote }
func (*fake) minimized(w window) bool { return w == mini }
func (f *fake) visible(w window) bool { return !f.hidden[w] }
func (f *fake) marked(w window) bool  { return f.hidden[w] }
func (f *fake) hide(w window) bool {
	if w == f.fail {
		return false
	}
	f.hidden[w] = true
	return true
}
func (f *fake) show(w window) bool {
	if w == f.fail {
		return false
	}
	delete(f.hidden, w)
	return true
}
func (f *fake) focus(w window) { f.focused = w }
func (f *fake) mute(w window) func() {
	if w != edge {
		return nil
	}
	f.muted = true
	return func() { f.muted = false }
}

func TestBrowserScopes(t *testing.T) {
	for scope, want := range map[string][]window{"current": {edge}, "same": {edge, other}, "all": {edge, other, chrome}} {
		f := &fake{front: edge, hidden: map[window]bool{}}
		b := batch{system: f, config: Default()}
		b.config.Scope = scope
		b.observe(app)
		b.toggle()
		if !slices.Equal(b.hidden, want) || f.focused != app {
			t.Fatalf("%s: %+v", scope, b)
		}
		b.config.Targets = Firefox
		f.front = app
		b.toggle()
		if len(b.hidden) != 0 || len(f.hidden) != 0 || f.focused != edge {
			t.Fatal("batch lost across settings change")
		}
	}
}

func TestBrowserPartialRetryAndSelfShow(t *testing.T) {
	f := &fake{front: edge, hidden: map[window]bool{}, fail: chrome}
	b := batch{system: f, config: Default()}
	b.config.Scope, b.config.Mute = "all", true
	b.toggle()
	if !f.muted || len(b.hidden) != 2 || b.detail == "" {
		t.Fatal(b)
	}
	delete(f.hidden, edge)
	b.reconcile()
	if f.muted || !slices.Equal(b.hidden, []window{other}) {
		t.Fatal("self show not reconciled")
	}
	f.fail = other
	if b.restore() == nil || len(b.hidden) != 1 {
		t.Fatal("lost failed restore")
	}
	f.fail = window{}
	b.toggle()
	if len(f.hidden) > 0 || f.focused != other {
		t.Fatal("retry failed")
	}
}

func TestBrowserRecoverAndRecall(t *testing.T) {
	f := &fake{front: app, hidden: map[window]bool{remote: true}}
	b := batch{system: f, config: Default()}
	b.recover()
	if len(b.hidden) != 1 || !f.hidden[remote] {
		t.Fatal("recovery changed visibility")
	}
	b.toggle()
	if f.focused.handle != 0 || len(f.hidden) != 0 || b.detail == "" {
		t.Fatal("cross desktop focus")
	}
	b.toggle()
	if f.focused.handle != 0 {
		t.Fatal("guessed a window")
	}
	b.recent = []window{chrome, mini, remote}
	b.config.Recall = false
	b.toggle()
	if f.focused.handle != 0 {
		t.Fatal("ignored recall preference")
	}
	b.config.Recall = true
	b.toggle()
	if f.focused != mini {
		t.Fatal("did not recall last local minimized window")
	}
}

func TestBrowserKey(t *testing.T) {
	for _, key := range []string{"Q", "Shift+Q", "Alt+Alt+Q", "Alt+F4", "Alt+", "Ctrl++Q"} {
		if _, _, err := parseKey(key); err == nil {
			t.Fatal(key)
		}
	}
	if m, k, err := parseKey("ctrl+Shift+9"); err != nil || m != 6 || k != '9' {
		t.Fatal(m, k, err)
	}
}
