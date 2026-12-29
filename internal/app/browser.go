package app

import (
	"errors"

	"toolnest/internal/platform/browser"
)

var errRestoreCancelled = errors.New("已取消恢复浏览器")

func (c *Controller) RestoreBrowsers() {
	if b := c.hooks.Browser; b != nil {
		go func() {
			if err := b.Restore(); err != nil {
				c.setError(err)
			}
		}()
	}
}

// 仅在主窗口就绪、后台任务启动前接入，更新助手和隔离测试不注册热键。
func (c *Controller) StartBrowser(b browser.Service) {
	c.mu.Lock()
	c.hooks.Browser = b
	c.mu.Unlock()
}
func (c *Controller) CloseBrowser() {
	if b := c.hooks.Browser; b != nil {
		b.Close()
	}
}

// 先冻结快捷键再询问，避免确认框打开后又收起一批未确认的窗口。
func (c *Controller) prepareBrowser(next browser.Config, action string) (func(bool), error) {
	b := c.hooks.Browser
	if b == nil {
		return func(bool) {}, nil
	}
	finish, err := b.Prepare(next)
	if err != nil {
		return nil, err
	}
	if count := b.Status().Hidden; !next.Enabled && count > 0 {
		var yes bool
		if confirm := c.hooks.ConfirmRestore; confirm != nil {
			yes, err = confirm(count, action)
		}
		if err == nil && !yes {
			err = errRestoreCancelled
		}
		if err == nil {
			err = b.Restore()
		}
		if err != nil {
			finish(false)
			return nil, err
		}
	}
	return finish, nil
}
