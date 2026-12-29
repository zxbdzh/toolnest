package ime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type testWords struct{ data, merged string }

func (d *testWords) backup() ([]byte, error) {
	if d.data == "" {
		return nil, errNewDevice
	}
	return []byte(d.data), nil
}
func (d *testWords) merge(b []byte) error {
	d.merged += string(b)
	if d.data == "" {
		d.data = string(b)
	}
	return nil
}

type mockVault struct {
	blob                  []byte
	revision              string
	writes                int
	public, all, conflict bool
}

func (v *mockVault) send(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer test" {
		return nil, errors.New("unexpected network")
	}
	code := 200
	var body any
	sel := "selected"
	if v.all {
		sel = "all"
	}
	repo := map[string]any{"id": 42, "full_name": "example/dict", "private": !v.public, "default_branch": "sync"}
	switch req.URL.Path {
	case "/user":
		body = map[string]string{"login": "example"}
	case "/user/installations":
		body = map[string]any{"installations": []any{map[string]any{"id": 22, "app_id": 123, "repository_selection": sel, "account": map[string]string{"login": "example", "type": "User"}}}}
	case "/user/installations/22/repositories":
		delete(repo, "default_branch") // 精简列表缺少分支时必须再次检查仓库身份。
		body = map[string]any{"total_count": 1, "repositories": []any{repo}}
	case "/repos/example/dict":
		body = repo
	case "/repos/example/dict/contents":
		items := []map[string]any{{"name": "README.md"}}
		if v.blob != nil {
			items = append(items, map[string]any{"type": "file", "name": "wanxiang.bin", "sha": v.revision, "size": len(v.blob)})
		}
		body = items
	case "/repos/example/dict/git/blobs/" + v.revision:
		body = map[string]any{"encoding": "base64", "sha": v.revision, "content": v.blob}
	case "/repos/example/dict/contents/wanxiang.bin":
		var upload struct {
			Content     []byte
			Branch, SHA string
		}
		if req.Method != "PUT" || json.NewDecoder(req.Body).Decode(&upload) != nil || upload.Branch != "sync" {
			return nil, errData
		}
		if upload.SHA != v.revision || v.conflict {
			code = 409
			break
		}
		v.writes++
		v.revision = strings.Repeat(string(rune('a'+v.writes)), 40)
		v.blob = upload.Content
		body = map[string]any{"content": map[string]string{"sha": v.revision}}
	default:
		return nil, errors.New("unexpected path")
	}
	b, _ := json.Marshal(body)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}
func TestIMEExchange(t *testing.T) {
	v := &mockVault{}
	ctx := t.Context()
	api := &client{ctx: ctx, send: v.send}
	device := func(ch string) *account {
		return &account{api: api, AppID: 123, ID: strings.Repeat(ch, 32), Token: "test", Salt: make([]byte, 16), Key: make([]byte, 32)}
	}
	a, b := device("a"), device("b")
	for _, d := range []*account{a, b} {
		if err := d.scope(); err != nil || d.RepoID != 42 {
			t.Fatal(err)
		}
	}
	first := &testWords{data: "# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n常用词"}
	second := &testWords{}
	run := func(a *account, w *testWords) error {
		return syncDict(ctx, a, w, func() error { return nil }, func() bool { return true })
	}
	if err := run(a, first); err != nil || strings.Contains(string(v.blob), "常用词") {
		t.Fatal(err)
	}
	if err := run(b, second); err != nil || second.merged != first.data {
		t.Fatal(err)
	}
	if err := run(a, first); err != nil || first.merged != first.data {
		t.Fatal(err)
	}
	if err := run(a, first); err != nil || first.merged != first.data || v.writes != 2 {
		t.Fatal("duplicate merge")
	}
	v.conflict = true
	first.data += "新词"
	if !errors.Is(run(a, first), httpError(409)) || v.writes != 2 {
		t.Fatal("conflict")
	}
	v.conflict = false
	v.all = true
	if a.scope() == nil {
		t.Fatal("accepted all repos")
	}
	v.all = false
	v.public = true
	if a.scope() == nil || run(a, first) == nil {
		t.Fatal("public repo")
	}
	v.public = false
	v.blob = nil
	if run(a, first) == nil || v.writes != 2 {
		t.Fatal("deleted remote")
	}
}
func TestIMEFirstPassphrase(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	s := &Service{runCtx: ctx}
	v := &mockVault{}
	a := &account{api: &client{ctx: ctx, send: v.send}, Token: "test"}
	if e := a.scope(); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- s.unlock(a, false) }()
	for i := 1; i <= 2; i++ {
		for s.View().PromptID != uint64(i) && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		x := s.View()
		if x.Prompt != "passphrase" || s.Answer(x.PromptID+1, "bad") || !s.Answer(x.PromptID, "fixture-only-phrase") {
			t.Fatal("masked input and stale answer protection")
		}
	}
	if err := <-done; err != nil || len(a.Key) != 32 {
		t.Fatal(err)
	}
}
