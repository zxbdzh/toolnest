package ime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type testWords struct{ name, data, merged string }

func (d *testWords) dictionaryName() string {
	if d.name == "" {
		return dictWanxiang
	}
	return d.name
}
func (d *testWords) backup() ([]byte, error) {
	if d.data == "" {
		return nil, errNewDevice
	}
	return []byte(d.data), nil
}
func (d *testWords) merge(b []byte) error {
	d.merged += string(b)
	if !hasEntries([]byte(d.data)) {
		d.data = string(b)
	}
	return nil
}

type mockFile struct {
	data     []byte
	revision string
}

type mockVault struct {
	files                 map[string]mockFile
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
	switch {
	case req.URL.Path == "/user":
		body = map[string]string{"login": "example"}
	case req.URL.Path == "/user/installations":
		body = map[string]any{"installations": []any{map[string]any{"id": 22, "app_id": 123, "repository_selection": sel, "account": map[string]string{"login": "example", "type": "User"}}}}
	case req.URL.Path == "/user/installations/22/repositories":
		delete(repo, "default_branch") // 精简列表缺少分支时必须再次检查仓库身份。
		body = map[string]any{"total_count": 1, "repositories": []any{repo}}
	case req.URL.Path == "/repos/example/dict":
		body = repo
	case req.URL.Path == "/repos/example/dict/contents":
		items := []map[string]any{{"name": "README.md"}}
		for name, file := range v.files {
			if file.data != nil {
				items = append(items, map[string]any{"type": "file", "name": name, "sha": file.revision, "size": len(file.data)})
			}
		}
		body = items
	case strings.HasPrefix(req.URL.Path, "/repos/example/dict/git/blobs/"):
		sha := strings.TrimPrefix(req.URL.Path, "/repos/example/dict/git/blobs/")
		for _, file := range v.files {
			if file.revision == sha {
				body = map[string]any{"encoding": "base64", "sha": sha, "content": file.data}
				break
			}
		}
		if body == nil {
			return nil, errors.New("unknown blob")
		}
	case strings.HasPrefix(req.URL.Path, "/repos/example/dict/contents/"):
		name := strings.TrimPrefix(req.URL.Path, "/repos/example/dict/contents/")
		var upload struct {
			Content     []byte
			Branch, SHA string
		}
		if req.Method != "PUT" || json.NewDecoder(req.Body).Decode(&upload) != nil || upload.Branch != "sync" {
			return nil, errData
		}
		if name != "wanxiang.bin" && name != "rime_ice.bin" {
			return nil, errors.New("unexpected filename")
		}
		if v.files == nil {
			v.files = make(map[string]mockFile)
		}
		current := v.files[name]
		if upload.SHA != current.revision || v.conflict {
			code = 409
			break
		}
		v.writes++
		revision := fmt.Sprintf("%040x", v.writes)
		v.files[name] = mockFile{data: upload.Content, revision: revision}
		body = map[string]any{"content": map[string]string{"sha": revision}}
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
		_, err := syncDictionaries(ctx, a, []dictionary{w}, func() error { return nil }, func() bool { return true })
		return err
	}
	if err := run(a, first); err != nil || strings.Contains(string(v.files["wanxiang.bin"].data), "常用词") {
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
	delete(v.files, "wanxiang.bin")
	if run(a, first) == nil || v.writes != 2 {
		t.Fatal("deleted remote")
	}
}

func TestIMETwoDictionaries(t *testing.T) {
	v := &mockVault{}
	device := func(ch string) *account {
		return &account{api: &client{ctx: t.Context(), send: v.send}, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat(ch, 32), Token: "test", Salt: make([]byte, 16), Key: make([]byte, 32)}
	}
	run := func(a *account, dicts ...dictionary) error {
		_, err := syncDictionaries(t.Context(), a, dicts, func() error { return nil }, func() bool { return true })
		return err
	}
	a, b := device("a"), device("b")
	w := &testWords{data: "# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n万象词"}
	i := &testWords{name: dictRimeIce, data: "# Rime user dictionary\n#@/db_name\trime_ice\n#@/db_type\tuserdb\n雾凇词"}
	if err := run(a, w, i); err != nil || v.writes != 2 {
		t.Fatal("two initial uploads", err)
	}
	secondW, secondI := &testWords{}, &testWords{name: dictRimeIce}
	if err := run(b, secondW, secondI); err != nil || secondW.data != w.data || secondI.data != i.data || v.writes != 4 {
		t.Fatal("bootstrap must be independent", err)
	}
	for range 2 {
		if err := run(a, w, i); err != nil || w.merged != w.data || i.merged != i.data || v.writes != 4 {
			t.Fatal("duplicate merge or cross-dictionary import", err)
		}
	}
	if len(a.Merged) != 1 || len(a.Ice.Merged) != 1 || !a.Seen || !a.Ice.Seen {
		t.Fatal("missing independent sync state")
	}
	i.data += "新词"
	previous := v.files["wanxiang.bin"].revision
	if err := run(a, w, i); err != nil || v.writes != 5 || previous != v.files["wanxiang.bin"].revision {
		t.Fatal("updating rime_ice rewrote wanxiang", err)
	}
	if err := run(b, secondW, secondI); err != nil || !strings.Contains(secondI.merged, "新词") || secondW.merged != w.data {
		t.Fatal("wrong merge target", err)
	}
	if err := run(a, w, &testWords{name: dictRimeIce}); err == nil || v.writes != 5 {
		t.Fatal("previously synced local dictionary missing")
	}

	// 第二个文件异常时，连第一个文件也不能先合并或写出。
	w.data += "待上传"
	iceFile := v.files["rime_ice.bin"]
	for _, bad := range []mockFile{{}, v.files["wanxiang.bin"]} {
		v.files["rime_ice.bin"] = bad
		if err := run(a, w, i); err == nil || v.writes != 5 {
			t.Fatal("accepted missing or swapped archive")
		}
	}
	v.files["rime_ice.bin"] = iceFile
	delete(v.files, "wanxiang.bin")
	empty := device("c")
	empty.Salt[0]++
	// 仓库只剩另一方案时先借它的密文核对口令；不同盐的后台同步不能写出第二套口令。
	if err := run(empty, w); err == nil || v.writes != 5 {
		t.Fatal("stale initialization wrote to repository", err)
	}
}

func TestIMELegacyEmptySnapshot(t *testing.T) {
	v := &mockVault{files: make(map[string]mockFile)}
	a := &account{api: &client{ctx: t.Context(), send: v.send}, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat("a", 32), Token: "test", Salt: make([]byte, 16), Key: make([]byte, 32)}
	header := []byte("# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n")
	data, err := a.seal(dictWanxiang, snapshots{a.ID: header})
	if err != nil {
		t.Fatal(err)
	}
	v.files["wanxiang.bin"] = mockFile{data: data, revision: strings.Repeat("d", 40)}
	ice := &testWords{name: dictRimeIce, data: "# Rime user dictionary\n#@/db_name\trime_ice\n#@/db_type\tuserdb\n常用词"}
	waiting, err := syncDictionaries(t.Context(), a, []dictionary{&testWords{}, ice}, func() error { return nil }, func() bool { return true })
	if err != nil || waiting != dictWanxiang || v.writes != 1 || v.files["rime_ice.bin"].data == nil {
		t.Fatal("empty legacy archive blocked rime_ice", waiting, err)
	}
}

func TestIMEEmptyDictionary(t *testing.T) {
	a := &account{RepoID: 42, ID: strings.Repeat("b", 32), Key: make([]byte, 32), Salt: make([]byte, 16)}
	ice := &testWords{name: dictRimeIce, data: "# Rime user dictionary\n#@/db_name\trime_ice\n#@/db_type\tuserdb\n"}
	exchange := func(s snapshots) error {
		_, err := a.exchange(s, ice, func() error { return nil }, func() bool { return true })
		return err
	}
	if err := exchange(snapshots{}); !errors.Is(err, errNewDevice) {
		t.Fatal("empty archive created", err)
	}
	if err := exchange(snapshots{a.ID: []byte(ice.data + "常用词")}); err == nil || errors.Is(err, errNewDevice) {
		t.Fatal("empty local snapshot replaced a previously uploaded dictionary")
	}
	other := ice.data + "新设备词条"
	if err := exchange(snapshots{strings.Repeat("a", 32): []byte(other)}); err != nil || ice.data != other {
		t.Fatal("failed to bootstrap an empty database", err)
	}
}

func TestIMEArchiveCompatibility(t *testing.T) {
	var a account
	if err := json.Unmarshal([]byte(`{"seen":true,"merged":{"device":"hash"}}`), &a); err != nil || !a.Seen || a.Merged["device"] != "hash" || a.Ice.Seen || len(a.Ice.Merged) != 0 {
		t.Fatal("legacy state changed", err)
	}
	if string(binding(42)) != "rime-sync-v1:42/wanxiang.bin" || string(dictionaryBinding(42, dictRimeIce)) != "rime-sync-v1:42/rime_ice.bin" {
		t.Fatal("incompatible repository binding")
	}
	data := []byte("# Rime user dictionary\r\n#@/db_name\trime_ice\r\n#@/db_type\tuserdb\r\n测试")
	if !validDict(dictRimeIce, data) || validDict(dictWanxiang, data) || validDict("../other", data) || validDict(dictRimeIce, append(data, []byte("\n#@/db_name\twanxiang\n")...)) {
		t.Fatal("invalid dictionary identity")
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
	go func() { done <- s.unlock(a, false, []dictionary{&testWords{}}) }()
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

func TestIMESelectedSchemeIsolation(t *testing.T) {
	v := &mockVault{}
	a := &account{api: &client{ctx: t.Context(), send: v.send}, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat("a", 32), Token: "test", Salt: make([]byte, 16), Key: make([]byte, 32)}
	w := &testWords{data: "# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n万象词"}
	run := func(dev *account, dicts ...dictionary) (string, error) {
		return syncDictionaries(t.Context(), dev, dicts, func() error { return nil }, func() bool { return true })
	}
	if _, err := run(a, w); err != nil || v.writes != 1 {
		t.Fatal("initial upload", err)
	}
	// 只有 ".bin" 的垃圾文件既不是已选方案，也不能被当成借用的口令依据。
	v.files[".bin"] = mockFile{data: []byte("junk"), revision: strings.Repeat("f", 40)}
	// 只选万象时，仓库中损坏的另一方案不能被下载、解密，也不能拦住合并。
	v.files["rime_ice.bin"] = mockFile{data: []byte("broken"), revision: strings.Repeat("e", 40)}
	a.Ice.Seen = true
	w.data += "新词"
	if _, err := run(a, w); err != nil || v.writes != 2 || string(v.files["rime_ice.bin"].data) != "broken" {
		t.Fatal("unselected broken file blocked the selected scheme", err)
	}
	fresh := &account{api: &client{ctx: t.Context(), send: v.send}, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat("b", 32), Token: "test", Salt: make([]byte, 16), Key: make([]byte, 32)}
	delete(v.files, "rime_ice.bin")
	if _, err := run(fresh, w); err != nil || !fresh.Seen || fresh.Ice.Seen {
		t.Fatal("unselected scheme must not be marked seen", err)
	}
	if waiting, err := run(fresh, w, &testWords{name: dictRimeIce}); err != nil || waiting != dictRimeIce {
		t.Fatal("selected scheme without local dictionary must wait", waiting, err)
	}
}

func TestIMEInheritedPassphrase(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	v := &mockVault{}
	api := &client{ctx: ctx, send: v.send}
	owner := &account{api: api, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat("a", 32), Token: "test", Salt: make([]byte, 16)}
	owner.Key, _ = derive("fixture-only-phrase", owner.Salt)
	sealed, err := owner.seal(dictWanxiang, snapshots{owner.ID: []byte("# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n万象词")})
	if err != nil {
		t.Fatal(err)
	}
	v.files = map[string]mockFile{"wanxiang.bin": {data: sealed, revision: strings.Repeat("d", 40)}}
	s := &Service{runCtx: ctx}
	unlock := func(dev *account, pass string) error {
		done := make(chan error, 1)
		go func() { done <- s.unlock(dev, false, []dictionary{&testWords{name: dictRimeIce}}) }()
		for {
			select {
			case err := <-done:
				return err
			case <-ctx.Done():
				return errors.New("timed out waiting for passphrase prompt")
			case <-time.After(time.Millisecond):
			}
			if x := s.View(); x.Prompt == "passphrase" && !s.Answer(x.PromptID, pass) {
				return errors.New("prompt not accepted")
			}
		}
	}
	device := func(ch string) *account {
		return &account{api: api, RepoID: 42, RepoName: "example/dict", Branch: "sync", ID: strings.Repeat(ch, 32), Token: "test"}
	}
	// 仓库只有万象时，新建雾凇快照必须沿用原口令和盐，不能写出第二套口令。
	fresh := device("b")
	if err := unlock(fresh, "fixture-only-phrase"); err != nil || !bytes.Equal(fresh.Salt, owner.Salt) || len(fresh.Key) != 32 {
		t.Fatal("passphrase and salt must be inherited", err)
	}
	if fresh.Seen || len(fresh.Merged) != 0 || fresh.Ice.Seen || len(fresh.Ice.Merged) != 0 {
		t.Fatal("borrowed snapshot must not be marked seen or imported")
	}
	wrong := device("c")
	if err := unlock(wrong, "another-phrase-long-enough"); err == nil || wrong.Ice.Seen {
		t.Fatal("wrong passphrase inherited the repository", err)
	}
}
