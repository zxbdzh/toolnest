package app

import (
	"context"
	"errors"
	"testing"

	"toolnest/internal/platform/browser"
)

type fakeBrowser struct {
	state                  browser.Status
	fail, conflict, paused bool
}

func (f *fakeBrowser) Status() browser.Status { return f.state }
func (f *fakeBrowser) Close()                 {}
func (f *fakeBrowser) Restore() error {
	if f.fail {
		return errors.New("restore failed")
	}
	f.state.Hidden = 0
	return nil
}
func (f *fakeBrowser) Prepare(c browser.Config) (func(bool), error) {
	if f.conflict {
		return nil, errors.New("conflict")
	}
	f.paused = true
	return func(commit bool) {
		f.paused = false
		if commit {
			f.state.Running = c.Enabled
		}
	}, nil
}

func TestBrowserConfirmBeforeExit(t *testing.T) {
	for _, intent := range []string{"restart", "quit", "disable"} {
		t.Run(intent, func(t *testing.T) {
			c := testController(t)
			f := &fakeBrowser{state: browser.Status{Running: true, Hidden: 2}}
			c.StartBrowser(f)
			c.config.Settings.Browser.Enabled = true
			confirmed, quit, restarted := false, false, false
			c.hooks.ConfirmRestore = func(count int, action string) (bool, error) {
				if !f.paused || count != 2 || action == "" {
					t.Fatal("unguarded confirmation")
				}
				return confirmed, nil
			}
			c.hooks.Quit = func() { quit = true }
			c.hooks.RestartUpdate = func() error { restarted = true; return nil }
			attempt := func() {
				if intent != "disable" {
					c.requestExit(intent)
					return
				}
				s := c.View().Settings
				s.Browser.Enabled = false
				_ = c.saveSettings(context.Background(), s)
			}
			for _, confirmed = range []bool{false, true} {
				f.fail = confirmed
				attempt()
				if quit || restarted || f.paused || !f.state.Running || f.state.Hidden != 2 || c.View().PendingExit != "" || !c.View().Settings.Browser.Enabled {
					t.Fatal("cancel/failure lost batch")
				}
			}
			f.fail = false
			attempt()
			if f.state.Hidden != 0 || f.state.Running || quit != (intent != "disable") || restarted != (intent == "restart") {
				t.Fatal("confirmed exit failed")
			}
		})
	}
}

func TestBrowserSettingsAndConflict(t *testing.T) {
	c := testController(t)
	f := &fakeBrowser{}
	c.StartBrowser(f)
	s := c.View().Settings
	if s.Browser != browser.Default() {
		t.Fatal(s.Browser)
	}
	s.Browser.Enabled = true
	s.Browser.Scope = "same"
	s.Browser.Targets = browser.Chrome
	if err := c.saveSettings(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	f.conflict = true
	s.Browser.Hotkey = "Ctrl+Alt+X"
	if c.saveSettings(context.Background(), s) == nil {
		t.Fatal("accepted conflicting hotkey")
	}
	loaded, err := loadConfig(c.root)
	if err != nil || loaded.Settings.Browser.Hotkey != "Alt+Q" || loaded.Settings.Browser != c.View().Settings.Browser || !f.state.Running {
		t.Fatal(err, loaded.Settings.Browser)
	}
}
