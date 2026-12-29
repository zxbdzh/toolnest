package ime

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"toolnest/internal/network"
)

func TestIMEPublishedSync(t *testing.T) {
	cfg := Production(t.TempDir())
	if cfg.AppID != 6450253 || cfg.ClientID != "Iv23liFAwGXfuwg0tEmD" || cfg.AppURL != "https://github.com/apps/toolnest-dictionary-sync/installations/new" {
		t.Fatal("发布包没有接入已注册的 ToolNest Dictionary Sync")
	}
}

// 只请求公开资料并验证未授权状态，不显示设备码或访问个人仓库。
func TestIMELiveDeviceCode(t *testing.T) {
	if os.Getenv("TOOLNEST_IME_LIVE_DEVICE") != "1" {
		t.Skip("explicit public endpoint check only")
	}
	m, err := network.New(t.Context(), network.Config{Mode: network.System}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{ctx: t.Context(), net: m.Snapshot()}
	cfg := Production("")
	var app struct {
		ID          int64
		Client      string `json:"client_id"`
		Permissions map[string]string
		Owner       struct{ Login string }
	}
	if err := c.request(apiURL+"/apps/toolnest-dictionary-sync", "", nil, &app); err != nil {
		t.Fatal(err)
	}
	if app.ID != cfg.AppID || app.Client != cfg.ClientID || app.Owner.Login != "zxbdzh" || app.Permissions["contents"] != "write" || app.Permissions["metadata"] != "read" || len(app.Permissions) != 2 {
		t.Fatal("public GitHub registration does not match this build")
	}
	var response struct {
		User     string `json:"user_code"`
		Device   string `json:"device_code"`
		Interval int
	}
	if err := c.request(oauth+"device/code", "", url.Values{"client_id": {cfg.ClientID}}, &response); err != nil {
		t.Fatal(err)
	}
	if response.User == "" || response.Device == "" || response.Interval < 1 {
		t.Fatal("device flow unavailable")
	}
	if response.Interval > 60 {
		t.Fatal("invalid poll interval")
	}
	time.Sleep(time.Duration(response.Interval) * time.Second)
	a := account{Client: cfg.ClientID, api: c}
	err = a.grant(url.Values{"device_code": {response.Device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}})
	if err == nil || err.Error() != "authorization_pending" {
		t.Fatal("expected the new unapproved device to be pending", err)
	}
}
func TestIMEPublishedCatalog(t *testing.T) {
	cfg := Production(t.TempDir())
	cfg.Network = func() *network.Client { return nil }
	cfg.Acquire = func(string) (func(), error) { t.Fatal("检查清单不应启动安装或同步"); return nil, nil }
	// 0.0.8 已记录的用户偏好必须保留，包括主动关闭的情况。
	for _, enabled := range []bool{true, false} {
		state := prefs{Installed: initial, Pending: initial, Managed: true, Auto: enabled, Enabled: true, Migrated: true}
		if err := (&Service{cfg: cfg}).save(state); err != nil {
			t.Fatal(err)
		}
		s := New(t.Context(), cfg)
		v := s.View()
		if !v.Available || !v.CanUpdate || !v.Managed || v.Auto != enabled || !v.Enabled || v.Legacy {
			t.Fatal("升级后开关或个人同步状态异常", v)
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "components", "wanxiang.json"))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ParseCatalog(data, cfg.PublicKey, initial)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		calls int
		fail  bool
	}{
		{"direct", 1, false}, {"fallback", 2, false}, {"offline", 2, true}, {"invalid-signature", 1, true}, {"oversize", 1, true}, {"rollback", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{cfg: cfg, view: View{CanUpdate: true}, prefs: prefs{Installed: initial}}
			if tc.name == "rollback" {
				s.prefs.Installed.Sequence = expected.Sequence + 1
			}
			calls := 0
			c := &client{ctx: t.Context(), send: func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Method != "GET" {
					t.Fatal("公开清单不能附带个人凭据")
				}
				if calls == 1 && req.URL.String() != manifestURL || calls == 2 && (req.URL.String() != manifestFallback || req.Header.Get("Accept") != "application/vnd.github.raw+json") {
					t.Fatal("清单请求不符合约定", calls)
				}
				body := data
				code := http.StatusOK
				switch tc.name {
				case "fallback":
					if calls == 1 {
						code = http.StatusBadGateway
					}
				case "offline":
					return nil, errors.New("offline")
				case "invalid-signature":
					body = bytes.Replace(data, []byte(`"Signature": "`), []byte(`"Signature": "AAAA`), 1)
				case "oversize":
					body = bytes.Repeat([]byte{' '}, 65537)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body))}, nil
			}}
			before := s.prefs
			got, err := s.catalog(c)
			if (err != nil) != tc.fail || calls != tc.calls || !tc.fail && got != expected || s.prefs != before {
				t.Fatalf("requests=%d, err=%v", calls, err)
			}
		})
	}
}

// 仅在公开清单落地后显式启用，检查两条真实匿名线路，不调用部署接口。
func TestIMELiveCatalog(t *testing.T) {
	if os.Getenv("TOOLNEST_IME_LIVE_CATALOG") != "1" {
		t.Skip("explicit release check only")
	}
	m, err := network.New(t.Context(), network.Config{Mode: network.System}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{ctx: t.Context(), net: m.Snapshot()}
	local, err := os.ReadFile(filepath.Join("..", "..", "components", "wanxiang.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{manifestURL, manifestFallback} {
		t.Run(endpoint, func(t *testing.T) {
			data, err := readManifest(c, endpoint)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(bytes.TrimSpace(data), bytes.TrimSpace(local)) {
				t.Fatal("远程清单与当前提交不符")
			}
			if _, err = ParseCatalog(data, Production("").PublicKey, initial); err != nil {
				t.Fatal(err)
			}
		})
	}
}
