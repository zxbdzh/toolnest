package ime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"toolnest/internal/network"
)

func githubReply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestIMEPollInterrupted(t *testing.T) {
	s := &Service{}
	codes, polls := 0, 0
	api := &client{ctx: t.Context(), send: func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/login/device/code":
			codes++
			return githubReply(200, `{"user_code":"TEST-CODE","device_code":"test-device","interval":1,"expires_in":15}`), nil
		case "/login/oauth/access_token":
			polls++
			if req.FormValue("device_code") != "test-device" || s.View().Code != "TEST-CODE" {
				t.Fatal("lost device grant")
			}
			if polls == 1 {
				return nil, network.ErrNetwork
			}
			return githubReply(200, `{"access_token":"test","refresh_token":"test-refresh","expires_in":3600}`), nil
		}
		t.Fatal("unexpected endpoint")
		return nil, errData
	}}
	a := &account{api: api, Client: "test-client"}
	if err := a.authorize(s); err != nil || codes != 1 || polls != 2 || a.Token != "test" || s.View().Code != "" {
		t.Fatalf("codes=%d polls=%d err=%v", codes, polls, err)
	}
}

func TestIMEGitHubReadRetry(t *testing.T) {
	calls := 0
	c := &client{ctx: t.Context(), send: func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, context.DeadlineExceeded
		}
		if calls == 2 {
			return githubReply(503, ""), nil
		}
		return githubReply(200, `{"login":"test"}`), nil
	}}
	var user struct{ Login string }
	if err := c.request(apiURL+"/user", "test", nil, &user); err != nil || calls != 3 || user.Login != "test" {
		t.Fatal("account lookup failed after grant", calls, err)
	}
}

func TestIMEGitHubResumeAfterGrant(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Service{runCtx: ctx}
	attempts := 0
	done := make(chan error, 1)
	go func() {
		done <- s.retryAuthorizedRead(func() error {
			attempts++
			if attempts == 1 {
				return network.ErrNetwork
			}
			return nil
		})
	}()
	for range 500 {
		if v := s.View(); v.PromptID != 0 {
			if v.Code != "" || !s.Answer(v.PromptID, "") {
				t.Fatal("unexpected reauthorization")
			}
			if err := <-done; err != nil || attempts != 2 {
				t.Fatal(attempts, err)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no retry prompt")
}

func TestIMEGitHubNoReplay(t *testing.T) {
	for _, tc := range []struct {
		path string
		body any
		err  error
		want string
	}{
		{apiURL + "/repos/private/test/contents/wanxiang.bin", map[string]string{"content": "hidden-data"}, network.ErrNetwork, "上传"},
		{oauth + "oauth/access_token", url.Values{"grant_type": {"refresh_token"}}, network.ErrNetwork, "续期"},
		{apiURL + "/user/installations", nil, network.ErrProxy, "代理"},
		{apiURL + "/user", nil, network.ErrRedirect, "重定向"},
		{apiURL + "/user", nil, context.Canceled, ""},
	} {
		calls := 0
		c := &client{ctx: t.Context(), send: func(req *http.Request) (*http.Response, error) { calls++; return nil, tc.err }}
		err := c.request(tc.path, "hidden-token", tc.body, nil)
		if err == nil || calls != 1 || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private/test") || strings.Contains(err.Error(), "hidden-") {
			t.Fatal("unsafe retry or error", calls, err)
		}
		if tc.err == context.Canceled && !errors.Is(err, context.Canceled) {
			t.Fatal("cancel became a network error")
		}
	}
}
