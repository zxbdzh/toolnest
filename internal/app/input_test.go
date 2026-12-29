package app

import (
	"testing"
	"time"
)

func TestIMEIsolationAndExit(t *testing.T) {
	c := testController(t)
	if c.InputTool() != nil {
		t.Fatal("测试模式接入了真实输入法")
	}
	release, e := c.TryAcquire("输入法更新")
	if e != nil {
		t.Fatal(e)
	}
	if unlock, e := c.TryAcquire("恢复 PATH"); e == nil {
		unlock()
		t.Fatal("未串行化写入")
	}
	c.Quit()
	if c.View().PendingExit == "" {
		t.Fatal("退出未等待写入")
	}
	release()
	select {
	case <-c.ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("未完成退出")
	}
}
