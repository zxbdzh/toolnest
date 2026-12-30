package ime

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 从设备码到合并都走发布版的授权路径，只有 GitHub 和本机词典由测试替身提供。
func TestIMEDeviceConnection(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	vault := &mockVault{}
	const phrase = "test-only-passphrase"
	const words = "# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n示例词条"
	device := func() *Service {
		cfg := Production(t.TempDir())
		cfg.AppID = 123 // mockVault 的安装记录
		return &Service{cfg: cfg}
	}
	run := func(s *Service, dict *testWords, op, pass string, prompts string) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		s.runCtx = ctx
		api := &client{ctx: ctx, send: func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "api.github.com" {
				return vault.send(req)
			}
			if req.URL.Host != "github.com" || req.Method != "POST" || req.Header.Get("Authorization") != "" || req.ParseForm() != nil || req.Form.Get("client_id") != s.cfg.ClientID || req.Form.Get("client_secret") != "" {
				return nil, errors.New("unexpected device request")
			}
			var body string
			switch req.URL.Path {
			case "/login/device/code":
				body = `{"device_code":"private-device-code","user_code":"TEST-CODE","interval":1,"expires_in":30}`
			case "/login/oauth/access_token":
				switch req.Form.Get("grant_type") {
				case "urn:ietf:params:oauth:grant-type:device_code":
					if req.Form.Get("device_code") != "private-device-code" {
						return nil, errData
					}
				case "refresh_token":
					if req.Form.Get("refresh_token") != "test-refresh" {
						return nil, errData
					}
				default:
					return nil, errData
				}
				body = `{"access_token":"test","refresh_token":"test-refresh","expires_in":28800}`
			default:
				return nil, errData
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}}
		done := make(chan error, 1)
		go func() { done <- s.syncPersonal(api, op, "", []dictionary{dict}, func() bool { return true }) }()
		var asked []string
		code := false
		for {
			select {
			case err := <-done:
				if strings.Join(asked, ",") != prompts || code != (prompts != "") || s.View().Code != "" {
					t.Fatalf("unexpected authorization sequence: %v, device=%v err=%v", asked, code, err)
				}
				return err
			case <-ctx.Done():
				t.Fatal("timed out waiting for device flow")
			case <-time.After(10 * time.Millisecond):
				v := s.View()
				if v.Code != "" {
					if v.Code != "TEST-CODE" {
						t.Fatal("internal code exposed")
					}
					code = true
				}
				if v.Prompt == "" {
					continue
				}
				if v.Prompt == "confirm" && !strings.Contains(v.Question, "example/dict") {
					t.Fatal("missing repository confirmation")
				}
				if !s.Answer(v.PromptID, pass) {
					t.Fatal("prompt not accepted")
				}
				asked = append(asked, v.Prompt)
			}
		}
	}
	first, second := device(), device()
	empty := device()
	if err := run(empty, &testWords{}, "enable", phrase, "confirm,passphrase,passphrase"); !errors.Is(err, errNewDevice) || !empty.prefs.Enabled || empty.prefs.LastSync != "" || vault.writes != 0 {
		t.Fatal("empty device must wait without writing an empty archive", err)
	}
	local := &testWords{data: words}
	if err := run(first, local, "enable", phrase, "confirm,passphrase,passphrase"); err != nil {
		t.Fatal(err)
	}
	if vault.writes != 1 || bytes.Contains(vault.files["wanxiang.bin"].data, []byte("示例词条")) || !first.prefs.Enabled || first.prefs.LastSync == "" {
		t.Fatal("initial encrypted upload failed")
	}
	other := &testWords{}
	if err := run(second, other, "enable", "incorrect-test-phrase", "confirm,passphrase"); err == nil || vault.writes != 1 || other.data != "" || second.prefs.Enabled {
		t.Fatal("wrong passphrase changed dictionary")
	}
	if _, err := os.Stat(filepath.Join(second.cfg.Root, "account.dpapi")); !os.IsNotExist(err) {
		t.Fatal("bad credentials saved")
	}
	if err := run(second, other, "enable", phrase, "confirm,passphrase"); err != nil || other.data != words || vault.writes != 2 {
		t.Fatalf("new device: %v", err)
	}
	a, err := readAccount(second.cfg.Root, 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.Expires = 1
	if err := storeAccount(second.cfg.Root, a); err != nil {
		t.Fatal(err)
	}
	other.data += "新词"
	if err := run(second, other, "sync", "", ""); err != nil || vault.writes != 3 {
		t.Fatal("refresh and sync", err)
	}
	if err := run(first, local, "sync", "", ""); err != nil || !strings.Contains(local.merged, "新词") {
		t.Fatal("reverse sync", err)
	}
	if err := first.do("pause", "", false); err != nil || first.prefs.Enabled {
		t.Fatal("pause", err)
	}
	if err := run(first, local, "sync", "", ""); err == nil {
		t.Fatal("paused sync accepted")
	}
	if err := run(first, local, "enable", "", ""); err != nil || !first.prefs.Enabled {
		t.Fatal("resume", err)
	}
	if vault.writes != 3 {
		t.Fatal("duplicate writes")
	}
	// 两台空设备可能各自生成了盐，第一份快照建立后允许未上传过的设备重新输入原口令。
	if err := run(empty, &testWords{}, "login", phrase, "confirm,passphrase"); err != nil || vault.writes != 4 {
		t.Fatal("second device could not reconnect after another device initialized the archive", err)
	}

	// 原设备继续只同步万象，主动加入雾凇时复用已保存的账号、口令与设备身份。
	old := vault.files["wanxiang.bin"]
	iceWords := strings.Replace(words, "wanxiang", "rime_ice", 1)
	ice := &testWords{name: dictRimeIce}
	api := &client{ctx: t.Context(), send: vault.send}
	both := []dictionary{local, ice}
	if err := first.syncPersonal(api, "sync", "", both, func() bool { return true }); err != nil || first.prefs.SyncIce || vault.writes != 4 {
		t.Fatal("upgrade silently expanded synchronization", err)
	}
	if err := first.syncPersonal(api, "add-ice", "", both, func() bool { return true }); err != nil || !first.prefs.SyncIce || vault.writes != 4 || !strings.Contains(first.View().Message, "雾凇拼音还没有词条") {
		t.Fatal("empty dictionary was reported as synced", err)
	}
	ice.data = iceWords
	if err := first.syncPersonal(api, "sync", "", both, func() bool { return true }); err != nil || vault.writes != 5 {
		t.Fatal("existing device could not add rime_ice", err)
	}
	if !bytes.Equal(old.data, vault.files["wanxiang.bin"].data) || bytes.Contains(vault.files["rime_ice.bin"].data, []byte("示例词条")) {
		t.Fatal("unexpected write or plaintext")
	}
	// 只有雾凇的仓库也必须用原口令解锁，错误口令不能写设备授权。
	vault = &mockVault{}
	sender, receiver := device(), device()
	if err := run(sender, ice, "enable", phrase, "confirm,passphrase,passphrase"); err != nil || vault.writes != 1 || len(vault.files["rime_ice.bin"].data) == 0 {
		t.Fatal("rime_ice only", err)
	}
	fresh := &testWords{name: dictRimeIce}
	if err := run(receiver, fresh, "enable", "wrong-ice-passphrase", "confirm,passphrase"); err == nil || fresh.data != "" || receiver.prefs.Enabled || vault.writes != 1 {
		t.Fatal("wrong passphrase accepted for rime_ice")
	}
	if err := run(receiver, fresh, "enable", phrase, "confirm,passphrase"); err != nil || fresh.data != iceWords || !receiver.prefs.SyncIce || vault.writes != 2 {
		t.Fatal("rime_ice bootstrap", err)
	}
	fresh.data += "新词"
	if err := run(receiver, fresh, "sync", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := run(sender, ice, "sync", "", ""); err != nil || !strings.Contains(ice.merged, "新词") || vault.writes != 3 {
		t.Fatal("reverse rime_ice sync", err)
	}
}

func TestIMEWanxiangConsent(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s := &Service{cfg: Production(t.TempDir())}
	v := &mockVault{}
	api := &client{ctx: t.Context(), send: v.send}
	owner := &account{RepoID: 42, RepoName: "example/dict", Branch: "sync", AppID: 123, ID: strings.Repeat("a", 32),
		Client: "test-client", Token: "test", Refresh: "test-refresh", Expires: time.Now().Add(time.Hour).Unix(), Salt: make([]byte, 16), Key: make([]byte, 32)}
	if err := storeAccount(s.cfg.Root, owner); err != nil {
		t.Fatal(err)
	}
	no := false
	s.prefs = prefs{Enabled: true, RepoID: 42, Repository: "example/dict", SyncIce: true, SyncWanxiang: &no}
	ice := &testWords{name: dictRimeIce, data: "# Rime user dictionary\n#@/db_name\trime_ice\n#@/db_type\tuserdb\n雾凇词"}
	wan := &testWords{data: "# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n万象词"}
	both := []dictionary{wan, ice}
	run := func(op string) error { return s.syncPersonal(api, op, "", both, func() bool { return true }) }
	// 只同意雾凇的设备，装上万象后后台同步也不能替用户上传。
	if err := run("sync"); err != nil || v.files["rime_ice.bin"].data == nil || v.files["wanxiang.bin"].data != nil || s.prefs.wanxiangAllowed() {
		t.Fatal("unconsented wanxiang was synced", err)
	}
	// 明确点「加入万象」后才纳入同一仓库。
	if err := run("add-wanxiang"); err != nil || v.files["wanxiang.bin"].data == nil || !s.prefs.wanxiangAllowed() {
		t.Fatal("加入万象 must sync and record consent", err)
	}
}
