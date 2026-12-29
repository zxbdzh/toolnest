package ime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"toolnest/internal/core"
)

// 只在有正式配置时注入公开标识和验签公钥，不随程序编入某个用户的仓库。
var GitHubClientID, GitHubAppID, GitHubSlug, ManifestURL, ManifestPublicKey string

func Production(root string) Config {
	appID, _ := strconv.ParseInt(GitHubAppID, 10, 64)
	appURL := ""
	if regexp.MustCompile("^[a-z0-9-]+$").MatchString(GitHubSlug) {
		appURL = "https://github.com/apps/" + GitHubSlug + "/installations/new"
	}
	return Config{Root: root, ClientID: GitHubClientID, AppID: appID, AppURL: appURL, Feed: ManifestURL, PublicKey: ManifestPublicKey}
}

type Asset struct {
	Version, Path, Hash string
	Size                int64
}
type Bundle struct {
	Sequence                 uint64
	Version                  string
	Installer, Scheme, Model Asset
}

var initial = Bundle{Sequence: 1, Version: "18.4.3", Installer: Asset{"1.0.3", "Murchey/EndfieldIME/releases/download/v1.0.3/" + installer, pins[installer], 23442053}, Scheme: Asset{"18.4.3", "amzxyz/rime-wanxiang/releases/download/v18.4.3/" + scheme, pins[scheme], 26349839}, Model: Asset{"LTS", "amzxyz/rime-wanxiang-data/releases/download/LTS/" + model, pins[model], 383997996}}
var digest = regexp.MustCompile("^[0-9a-f]{64}$")
var version = regexp.MustCompile("^[0-9]+[.][0-9]+[.][0-9]+$")

func newerClient(candidate, current string) bool {
	if !version.MatchString(candidate) || !version.MatchString(current) {
		return false
	}
	left, right := strings.Split(candidate, "."), strings.Split(current, ".")
	for i := range left {
		a, e := strconv.Atoi(left[i])
		b, f := strconv.Atoi(right[i])
		if e != nil || f != nil {
			return false
		}
		if a != b {
			return a > b
		}
	}
	return false
}

func (b Bundle) valid() bool {
	if b.Sequence == 0 || b.Version != b.Scheme.Version || !version.MatchString(b.Version) || !version.MatchString(b.Installer.Version) {
		return false
	}
	for _, a := range []Asset{b.Scheme, b.Model, b.Installer} {
		if !digest.MatchString(a.Hash) || a.Size <= 0 || a.Size > 1<<30 || strings.Contains(a.Path, "..") || !regexp.MustCompile("^[A-Za-z0-9./_-]+$").MatchString(a.Path) {
			return false
		}
	}
	return strings.HasPrefix(b.Installer.Path, "Murchey/EndfieldIME/releases/download/") && strings.HasSuffix(b.Installer.Path, "-windows-installer.exe") && strings.HasPrefix(b.Scheme.Path, "amzxyz/rime-wanxiang/releases/download/") && strings.HasSuffix(b.Scheme.Path, "/"+scheme) && strings.HasPrefix(b.Model.Path, "amzxyz/rime-wanxiang-data/releases/download/") && strings.HasSuffix(b.Model.Path, "/"+model)
}

// 签名覆盖原始载荷字节，避免依赖 JSON 字段排序和格式化。与软件更新密钥分开。
func parseCatalog(data []byte, key string, prev Bundle) (Bundle, error) {
	var env struct{ Payload, Signature []byte }
	var b Bundle
	pub, e := base64.StdEncoding.DecodeString(key)
	if e != nil || len(pub) != ed25519.PublicKeySize || json.Unmarshal(data, &env) != nil || !ed25519.Verify(pub, env.Payload, env.Signature) {
		return b, errors.New("兼容清单签名无效，未更改组件")
	}
	d := json.NewDecoder(bytes.NewReader(env.Payload))
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || d.Decode(&struct{}{}) != io.EOF || !b.valid() || b.Sequence < prev.Sequence || (b.Sequence == prev.Sequence && b != prev) {
		return Bundle{}, errors.New("清单版本、来源或内容不符合要求")
	}
	return b, nil
}
func (s *Service) catalog(c *client) (Bundle, error) {
	if !s.View().CanUpdate {
		return Bundle{}, errors.New("兼容清单尚未配置，不会自动部署未知版本")
	}
	if !strings.HasPrefix(s.cfg.Feed, "https://") {
		return Bundle{}, errData
	}
	ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", s.cfg.Feed, nil)
	if e != nil {
		return Bundle{}, errData
	}
	resp, e := c.net.WithURLPolicy(func(u string) bool { return u == s.cfg.Feed || publicURL(u) }).Do(req)
	if e != nil {
		return Bundle{}, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Bundle{}, fmt.Errorf("兼容清单 HTTP %d", resp.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if e != nil || len(data) > 65536 {
		return Bundle{}, errData
	}
	prev := s.prefs.Pending
	if prev.Sequence == 0 {
		prev = initial
	}
	return parseCatalog(data, s.cfg.PublicKey, prev)
}
func (s *Service) fetch(c *client, b Bundle, clientOnly bool) (string, error) {
	if !b.valid() {
		return "", errData
	}
	cache := s.path(fmt.Sprintf("components-%d", b.Sequence))
	if err := core.CheckDirectory(cache); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return "", err
	}
	files := map[string]Asset{scheme: b.Scheme, model: b.Model}
	if clientOnly {
		files = map[string]Asset{installer: b.Installer}
	}
	for _, name := range []string{installer, scheme, model} {
		a, ok := files[name]
		if !ok {
			continue
		}
		var urls []string
		if name == model {
			urls = append(urls, modelURL)
		}
		for _, prefix := range mirrors {
			urls = append(urls, prefix+a.Path)
		}
		dst := filepath.Join(cache, name)
		for _, n := range []string{dst, dst + ".part"} {
			if st, e := os.Lstat(n); e == nil && !st.Mode().IsRegular() {
				return "", errData
			}
		}
		if err := s.obtain(c.net.WithURLPolicy(publicURL), urls, dst, a.Size, a.Hash); err != nil {
			return "", err
		}
	}
	return cache, nil
}
