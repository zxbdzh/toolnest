package ime

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"time"
	"unicode/utf16"
)

func (a *account) grant(form url.Values) error {
	var v struct {
		Token   string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Seconds int64  `json:"expires_in"`
		Error   string
	}
	form.Set("client_id", a.Client)
	if err := a.api.request(oauth+"oauth/access_token", "", form, &v); err != nil {
		return err
	}
	switch v.Error {
	case "authorization_pending", "slow_down":
		return errors.New(v.Error)
	case "access_denied":
		return errors.New("已拒绝设备授权，请在需要时重新开启同步")
	case "expired_token":
		return errors.New("设备码已过期，请重新授权")
	}
	if v.Error != "" || v.Token == "" || v.Refresh == "" || v.Seconds < 60 {
		return errors.New("GitHub 授权已失效，请重新授权这台设备")
	}

	a.Token = v.Token
	a.Refresh = v.Refresh
	a.Expires = time.Now().Unix() + v.Seconds
	return nil
}
func (a *account) authorize(c *Service) error {
	var v struct {
		Code     string `json:"device_code"`
		User     string `json:"user_code"`
		Interval int
		Expiry   int `json:"expires_in"`
		Error    string
	}
	if err := a.api.request(oauth+"device/code", "", url.Values{"client_id": {a.Client}}, &v); err != nil {
		return err
	}
	if v.Error != "" || v.Code == "" || v.User == "" || v.Interval < 1 || v.Expiry < 1 {
		return errors.New("无法获取设备码，请检查 GitHub 设备流程")
	}
	cancelled := a.api.ctx.Done()
	c.change(func(view *View) {
		view.Code = v.User
		view.Message = "在 GitHub 输入下方设备码，核对应用为 ToolNest Dictionary Sync 后授权。请勿分享设备码。"
	})
	defer c.change(func(v *View) { v.Code = "" })
	until := time.Now().Add(time.Duration(v.Expiry) * time.Second)
	// 授权页和客户端是两条连接，网页已同意时客户端仍可能暂时收不到结果。
	failures := 0
	for time.Now().Before(until) {
		select {
		case <-cancelled:
			return a.api.ctx.Err()
		case <-time.After(min(time.Until(until), time.Duration(v.Interval)*time.Second)):
		}
		if !time.Now().Before(until) {
			break
		}
		err := a.grant(url.Values{"device_code": {v.Code}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}})
		// 授权请求在途时也可能取消，此时不要进入口令步骤或持久化新授权。
		select {
		case <-cancelled:
			return a.api.ctx.Err()
		default:
		}
		if err == nil {
			return nil
		}
		if transientGitHub(err) {
			failures++
			if failures >= 4 {
				return err
			}
			c.message("获取授权结果时网络中断，正在重试。网页已确认的话，无需重新输入设备码。")
			continue
		}
		if failures > 0 {
			c.message("等待 GitHub 授权，请在浏览器确认这台设备。")
			failures = 0
		}
		switch err.Error() {
		case "authorization_pending":
			continue
		case "slow_down":
			v.Interval += 5
		default:
			return err
		}
	}
	return errors.New("设备码已过期")
}
func (s *Service) authorize(a *account) error {
	if s.cfg.ClientID == "" || s.cfg.AppID <= 0 {
		return errors.New("ToolNest GitHub App 尚未配置，不影响本地输入法安装")
	}
	if a.ID == "" {
		var id [16]byte
		rand.Read(id[:])
		a.ID = hex.EncodeToString(id[:])
		a.Merged = map[string]string{}
	}
	a.Client, a.AppID = s.cfg.ClientID, s.cfg.AppID
	if err := a.authorize(s); err != nil {
		return err
	}
	if err := a.api.ctx.Err(); err != nil {
		return err
	}
	s.message("已收到 GitHub 授权，正在核对账号和词库仓库")
	return s.retryAuthorizedRead(a.scope)
}

// 仅交互式连接可等待用户恢复网络，复用本轮内存中的授权；取消后不留待用令牌。
func (s *Service) retryAuthorizedRead(read func() error) error {
	for {
		if err := s.runCtx.Err(); err != nil {
			return err
		}
		err := read()
		if !transientGitHub(err) {
			return err
		}
		s.message("已收到 GitHub 授权，尚未完成词库验证。")
		if _, err := s.ask("confirm", err.Error()+" 网络恢复后点「确认继续」重试读取。要修改代理，请先取消。"); err != nil {
			return err
		}
		s.message("正在重新核对词库仓库")
	}
}

func (s *Service) unlock(a *account, takeover bool) error {
	var files map[string]remoteFile
	err := s.retryAuthorizedRead(func() error {
		var err error
		files, err = a.download()
		return err
	})
	if err != nil {
		return err
	}
	data := files[dictWanxiang].data
	if data == nil && takeover {
		return errors.New("原仓库缺少万象快照，未接管")
	}
	if data == nil {
		data = files[dictRimeIce].data
	}
	// 两台空设备可能先后初始化，尚未合并的设备可重新输入另一台已使用的口令。
	if data != nil && !a.Seen && !a.Ice.Seen && len(a.Merged) == 0 && len(a.Ice.Merged) == 0 && !bytes.Equal(a.Salt, data[:16]) {
		a.Key = nil
	}
	if len(a.Key) == 0 {
		prompt := "为新词库设置加密口令（至少 16 个字符）。请妥善保存，其他设备也需要这个口令。"
		if data != nil {
			prompt = "已找到加密词库。请输入第一台设备使用的词库口令。"
		}
		pass, e := s.ask("passphrase", prompt)
		if e != nil {
			return e
		}
		if len(utf16.Encode([]rune(pass))) < 16 {
			pass = ""
			return errors.New("词库加密口令至少需要 16 个字符")
		}
		if data != nil {
			a.Salt = data[:16:16]
		} else {
			again, e := s.ask("passphrase", "请再次输入新词库的加密口令。")
			if e != nil {
				pass = ""
				return e
			}
			match := again == pass
			again = ""
			if !match {
				pass = ""
				return errors.New("口令不一致")
			}
			a.Salt = make([]byte, 16)
			rand.Read(a.Salt)
		}
		a.Key, err = derive(pass, a.Salt)
		pass = ""
		if err != nil {
			return err
		}
	}
	for name, file := range files {
		if _, err = a.open(name, file.data); err != nil {
			return errors.New("无法解密已有词库，请核对原口令和仓库。本机与云端词库均未改动。")
		}
		a.state(name).Seen = true
	}
	return nil
}
