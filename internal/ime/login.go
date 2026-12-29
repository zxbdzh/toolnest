package ime

import (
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
	if v.Error == "authorization_pending" || v.Error == "slow_down" {
		return errors.New(v.Error)
	}
	if v.Error != "" || v.Token == "" || v.Refresh == "" || v.Seconds < 60 {
		return errors.New("授权失效，请重新登录并确认开启令牌过期")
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
	c.change(func(view *View) { view.Code = v.User; view.Message = "在 GitHub 输入设备码并确认授权" })
	defer c.change(func(v *View) { v.Code = "" })
	until := time.Now().Add(time.Duration(v.Expiry) * time.Second)
	for time.Now().Before(until) {
		select {
		case <-cancelled:
			return errors.New("已取消授权")
		case <-time.After(time.Duration(v.Interval) * time.Second):
		}
		err := a.grant(url.Values{"device_code": {v.Code}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}})
		// 授权请求在途时也可能取消，此时不要进入口令步骤或持久化新授权。
		select {
		case <-cancelled:
			return errors.New("已取消授权")
		default:
		}
		if err == nil {
			return nil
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
	return a.scope()
}
func (s *Service) unlock(a *account, requireArchive bool) error {
	data, sha, err := a.download()
	if err != nil {
		return err
	}
	if sha == "" && requireArchive {
		return errors.New("原仓库缺少快照，未接管")
	}
	if len(a.Key) == 0 {
		pass, e := s.ask("passphrase", "输入加密口令（至少 16 个字符）：")
		if e != nil {
			return e
		}
		if len(utf16.Encode([]rune(pass))) < 16 {
			pass = ""
			return errors.New("口令太短")
		}
		if sha != "" {
			a.Salt = data[:16]
		} else {
			again, e := s.ask("passphrase", "请再次输入加密口令：")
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
	if sha != "" {
		if _, err = a.open(data); err != nil {
			return err
		}
		a.Seen = true
	}
	return nil
}
