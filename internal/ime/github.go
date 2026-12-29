package ime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"toolnest/internal/network"
)

const apiURL = "https://api.github.com"
const oauth = "https://github.com/login/"

type client struct {
	ctx  context.Context
	net  *network.Client
	send func(*http.Request) (*http.Response, error)
}

// 只发送到请求的原地址，不允许经过重定向；授权头仅由私人请求设置。
func (c *client) doExact(req *http.Request) (*http.Response, error) {
	if c.send != nil {
		return c.send(req)
	}
	endpoint := req.URL.String()
	return c.net.WithURLPolicy(func(u string) bool { return u == endpoint }).Do(req)
}

type httpError int

func (e httpError) Error() string {
	switch int(e) {
	case 401, 403:
		return "GitHub 未授权或权限已变更，请重新授权"
	case 409, 422:
		return "仓库内容已变化，下次同步将重新合并"
	}
	return fmt.Sprintf("GitHub 请求失败（%d）", e)
}
func (c *client) request(endpoint, token string, body any, out any) error {
	var input io.Reader
	method := "GET"
	kind := "application/json"
	if form, ok := body.(url.Values); ok {
		input = strings.NewReader(form.Encode())
		method = "POST"
		kind = "application/x-www-form-urlencoded"
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(b)
		method = "PUT"
	}
	ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, input)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", kind)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	// 私人请求与公共下载隔离，连 GitHub 内部也不跟随到不同地址。
	if !strings.HasPrefix(endpoint, apiURL+"/") && !strings.HasPrefix(endpoint, oauth) {
		return errData
	}
	res, err := c.doExact(req)
	if err != nil {
		return errors.New("连接 GitHub 失败")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 && !(method == "POST" && res.StatusCode == 400) {
		return httpError(res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 26<<20)).Decode(out) != nil {
		return errors.New("GitHub 返回格式错误")
	}
	return nil
}
func (a *account) get(path string, out any) error {
	return a.api.request(apiURL+path, a.Token, nil, out)
}

var repoName = regexp.MustCompile("^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$")

// 只接受当前个人账户中唯一一个显式选中的私有仓库。老授权在同一仓库内续用，不能改绑。
func (a *account) scope() error {
	var user struct{ Login string }
	if err := a.get("/user", &user); err != nil {
		return err
	}
	var data struct {
		Installations []struct {
			ID      int64
			App     int64 `json:"app_id"`
			Account struct {
				Login string
				Type  string
			}
			Selection string `json:"repository_selection"`
		}
	}
	if err := a.get("/user/installations", &data); err != nil {
		return err
	}
	if len(data.Installations) != 1 {
		return errors.New("请先点「安装应用」，只授权本人名下的一个私有词库仓库，再开启同步")
	}
	v := data.Installations[0]
	if v.App <= 0 || v.ID <= 0 || v.Selection != "selected" || v.Account.Type != "User" || user.Login == "" || !strings.EqualFold(v.Account.Login, user.Login) || (a.AppID != 0 && v.App != a.AppID) {
		return errors.New("授权范围不匹配：仅选择本人名下的一个仓库")
	}
	var allowed struct {
		Count        int `json:"total_count"`
		Repositories []struct {
			ID      int64
			Name    string `json:"full_name"`
			Private bool
			Branch  string `json:"default_branch"`
		}
	}
	if err := a.get(fmt.Sprintf("/user/installations/%d/repositories", v.ID), &allowed); err != nil {
		return err
	}
	if allowed.Count != 1 || len(allowed.Repositories) != 1 {
		return errors.New("请只授权一个专用私有仓库")
	}
	r := allowed.Repositories[0]
	// 安装列表可能只给出精简仓库信息。拿到完整信息后仍须匹配同一仓库 ID。
	if r.Private && r.ID > 0 && repoName.MatchString(r.Name) && r.Branch == "" {
		var full struct {
			ID      int64
			Private bool
			Branch  string `json:"default_branch"`
		}
		if err := a.get("/repos/"+r.Name, &full); err != nil {
			return err
		}
		if !full.Private || full.ID != r.ID {
			return errors.New("词库仓库信息已变化，请重新确认授权")
		}
		r.Branch = full.Branch
	}
	if !r.Private || r.ID <= 0 || !repoName.MatchString(r.Name) || !strings.EqualFold(strings.Split(r.Name, "/")[0], user.Login) || r.Branch == "" || (a.RepoID != 0 && a.RepoID != r.ID) || (a.Branch != "" && r.Branch != a.Branch) {
		return errors.New("只支持本人名下的私有词库仓库，已连接的设备必须沿用原仓库及默认分支")
	}
	a.AppID, a.RepoID, a.RepoName, a.Branch = v.App, r.ID, r.Name, r.Branch
	return nil
}

var blobID = regexp.MustCompile("^[a-f0-9]{40}$")

func (a *account) download() ([]byte, string, error) {
	repo := "/repos/" + a.RepoName
	var info struct {
		ID      int64
		Private bool
		Branch  string `json:"default_branch"`
	}
	if err := a.get(repo, &info); err != nil {
		return nil, "", err
	}
	if !info.Private || info.ID != a.RepoID || info.Branch != a.Branch {
		return nil, "", errors.New("仓库或可见性已变更")
	}
	var items []struct {
		Name, Type, SHA string
		Size            int
	}
	if err := a.get(repo+"/contents?ref="+url.QueryEscape(a.Branch), &items); err != nil {
		if !a.Seen && (errors.Is(err, httpError(404)) || errors.Is(err, httpError(409))) {
			return nil, "", errors.New("无法读取专用仓库，请确认已添加 README、默认分支可用且应用有内容读写权限")
		}
		return nil, "", err
	}
	for _, f := range items {
		if f.Name != "wanxiang.bin" {
			continue
		}
		if f.Type != "file" || !blobID.MatchString(f.SHA) || f.Size < 46 || f.Size > maxFile {
			return nil, "", errData
		}
		var b struct {
			SHA, Encoding string
			Content       []byte
		}
		if err := a.get(repo+"/git/blobs/"+f.SHA, &b); err != nil {
			return nil, "", err
		}
		if b.SHA != f.SHA || b.Encoding != "base64" || len(b.Content) != f.Size {
			return nil, "", errData
		}
		return b.Content, f.SHA, nil
	}
	// 旧设备曾见过快照时，远程缺失绝不能当成首次使用。
	if a.Seen || len(items) == 0 || len(items) >= 1000 {
		return nil, "", errors.New("远端快照缺失，已暂停写入")
	}
	return nil, "", nil
}
func (a *account) upload(data []byte, sha string) error {
	body := map[string]any{"message": "sync encrypted dictionary", "branch": a.Branch, "content": data}
	if sha != "" {
		body["sha"] = sha
	}
	var reply struct{ Content struct{ SHA string } }
	if err := a.api.request(apiURL+"/repos/"+a.RepoName+"/contents/wanxiang.bin", a.Token, body, &reply); err != nil {
		return err
	}
	if !blobID.MatchString(reply.Content.SHA) {
		return errors.New("未确认上传结果")
	}
	return nil
}
