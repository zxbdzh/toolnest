//go:build !windows

package desktopwheel

import "errors"

// Hook 在非 Windows 平台上不可用；保留类型让应用层无需区分平台。
type Hook struct{}

func Start() (*Hook, error)       { return nil, errors.New("桌面切换只在 Windows 上可用") }
func (*Hook) Stop()               {}
func (*Hook) LoopAvailable() bool { return false }

func (*Hook) SetHint(bool) {}
