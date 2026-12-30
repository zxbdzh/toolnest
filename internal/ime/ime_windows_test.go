package ime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

type fakeStartup struct{ cmd string }

func (k *fakeStartup) GetStringValue(string) (string, uint32, error) {
	if k.cmd == "" {
		return "", 0, registry.ErrNotExist
	}
	return k.cmd, registry.SZ, nil
}
func (k *fakeStartup) DeleteValue(string) error                { k.cmd = ""; return nil }
func (k *fakeStartup) SetStringValue(_ string, v string) error { k.cmd = v; return nil }

func TestIMEHandoff(t *testing.T) {
	for _, mode := range []string{"success", "rollback", "changed"} {
		t.Run(mode, func(t *testing.T) {
			entry := &fakeStartup{"old"}
			resumed := false
			err := finishHandoff(t.TempDir(), entry, "old", func() error {
				if entry.cmd != "" {
					t.Fatal("两个自启同时存在")
				}
				if mode == "success" {
					return nil
				}
				if mode == "changed" {
					entry.cmd = "other"
				}
				return errors.New("模拟首次合并失败")
			}, func() error { resumed = true; return nil })
			want := map[string]string{"success": "", "rollback": "old", "changed": "other"}
			if (err == nil) != (mode == "success") || entry.cmd != want[mode] || resumed != (mode == "rollback") {
				t.Fatalf("unexpected handoff: %v %q %v", err, entry.cmd, resumed)
			}
		})
	}
}

func signed(t *testing.T, b Bundle, priv ed25519.PrivateKey) []byte {
	t.Helper()
	p, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	data, e := json.Marshal(map[string][]byte{"Payload": p, "Signature": ed25519.Sign(priv, p)})
	if e != nil {
		t.Fatal(e)
	}
	return data
}
func TestIMEManifest(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	key := base64.StdEncoding.EncodeToString(pub)
	next := initial
	next.Sequence++
	data := signed(t, next, priv)
	if got, e := ParseCatalog(data, key, initial); e != nil || got != next {
		t.Fatal(e)
	}
	if _, e = ParseCatalog(signed(t, initial, priv), key, next); e == nil {
		t.Fatal("rollback accepted")
	}
	// 同序号即使重新签名，也不能替换原清单内容。
	changed := next
	changed.Model.Size++
	if _, err := ParseCatalog(signed(t, changed, priv), key, next); err == nil {
		t.Fatal("same sequence accepted different content")
	}
	next.Model.Path = "evil/other"
	if _, e = ParseCatalog(signed(t, next, priv), key, initial); e == nil {
		t.Fatal("untrusted origin")
	}
	if _, e = ParseCatalog(data, base64.StdEncoding.EncodeToString(make([]byte, 32)), initial); e == nil {
		t.Fatal("wrong key")
	}
	if !newerClient("1.0.10", "1.0.9") || newerClient("1.0.3", "1.0.4") {
		t.Fatal("downgrade")
	}
}
func TestIMEComponentTransaction(t *testing.T) {
	for _, mode := range []string{"success", "changed", "rollback", "saveFailure", "initFailure"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			profile := filepath.Join(dir, "home")
			stage := filepath.Join(dir, "stage")
			base := filepath.Join(dir, "base")
			put := func(folder, name, data string) {
				t.Helper()
				if e := os.MkdirAll(folder, 0700); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(filepath.Join(folder, name), []byte(data), 0600); e != nil {
					t.Fatal(e)
				}
			}
			read := func(folder, name string) string {
				b, e := os.ReadFile(filepath.Join(folder, name))
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			for _, p := range []string{profile, base, stage} {
				put(p, "wanxiang.schema.yaml", "old")
				put(p, "custom_phrase.dict.yaml", "default")
			}
			put(profile, "custom_phrase.dict.yaml", "personal")
			put(stage, "wanxiang.schema.yaml", "new")
			put(stage, "extra", "extra")
			want := "old"
			if mode == "changed" {
				want = "user"
				put(profile, "wanxiang.schema.yaml", want)
			}
			calls := 0
			err := swapComponents(profile, base, stage, dir, func() error {
				calls++
				if mode == "initFailure" {
					return loaderFailure(t)
				}
				if mode == "rollback" && calls == 1 {
					return errors.New("deploy")
				}
				return nil
			}, func() error {
				if mode == "saveFailure" {
					return errors.New("save")
				}
				return nil
			})
			if mode == "success" {
				want = "new"
				if read(filepath.Join(dir, "previous"), "wanxiang.schema.yaml") != "old" {
					t.Fatal("backup")
				}
			} else if _, e := os.Stat(filepath.Join(profile, "extra")); !os.IsNotExist(e) {
				t.Fatal("partial update")
			}
			if mode == "initFailure" && calls != 1 || (mode == "saveFailure" || mode == "rollback") && calls != 2 {
				t.Fatalf("unexpected deployment count: %d", calls)
			}
			if (mode == "success") != (err == nil) || read(profile, "wanxiang.schema.yaml") != want || read(profile, "custom_phrase.dict.yaml") != "personal" || mode == "changed" && calls != 0 {
				t.Fatalf("%v (%d)", err, calls)
			}
		})
	}
}
func TestIMEPersonal(t *testing.T) {
	dir := t.TempDir()
	a := &account{ID: strings.Repeat("b", 32), Client: "test", RepoID: 1234, Key: make([]byte, 32), Salt: make([]byte, 16), Token: "test", Refresh: "mock"}
	if e := storeAccount(dir, a); e != nil {
		t.Fatal(e)
	}
	got, e := readAccount(dir, a.RepoID, nil)
	if e != nil || got.ID != a.ID {
		t.Fatal(e)
	}
	if _, e = readAccount(dir, 1235, nil); e == nil {
		t.Fatal("wrong repo")
	}
	raw := []byte("# Rime user dictionary\n#@/db_name\twanxiang\n#@/db_type\tuserdb\n测试")
	sealed, e := a.seal(dictWanxiang, snapshots{a.ID: raw})
	if e != nil || bytes.Contains(sealed, raw) {
		t.Fatal(e)
	}
	records, e := got.open(dictWanxiang, sealed)
	if e != nil || !bytes.Equal(records[a.ID], raw) {
		t.Fatal(e)
	}
	got.RepoID++
	if _, e = got.open(dictWanxiang, sealed); e == nil {
		t.Fatal("invalid archive binding")
	}
	if _, e = legacyExecutable("untrusted.exe watch"); e == nil {
		t.Fatal("unowned executable")
	}
}
func TestIMEPrompt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Service{runCtx: ctx, ctx: ctx}
	done := make(chan error, 1)
	go func() { _, e := s.ask("confirm", "接管"); done <- e }()
	deadline := time.Now().Add(time.Second)
	for s.View().PromptID == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if s.Answer(42, "bad") {
		t.Fatal("stale")
	}
	cancel()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("pending request did not cancel")
	}
}
func TestIMEOffline(t *testing.T) {
	src := os.Getenv("TOOLNEST_IME_FIXTURES")
	if src == "" {
		t.Skip("no local assets")
	}
	dir := t.TempDir()
	if err := verifyFile(filepath.Join(src, installer), pins[installer]); err != nil {
		t.Fatal(err)
	}
	if e := os.WriteFile(filepath.Join(dir, "installation.yaml"), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if err := deployScheme(dir, src, func() error {
		build := filepath.Join(dir, "build")
		if e := os.MkdirAll(build, 0700); e != nil {
			return e
		}
		for _, n := range []string{"wanxiang.schema.yaml", "wanxiang.table.bin", "default.yaml"} {
			if e := os.WriteFile(filepath.Join(build, n), []byte("schema: wanxiang"), 0600); e != nil {
				return e
			}
		}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := verifyFile(filepath.Join(dir, model), pins[model]); err != nil {
		t.Fatal(err)
	}
}
