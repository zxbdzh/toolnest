package ime

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"
)

const maxFile = 16 << 20

var (
	validID = regexp.MustCompile("^[a-f0-9]{32}$")
	errData = errors.New("词典格式、密文或口令不匹配")
	errBusy = errors.New("等待输入法空闲")
)

func binding(id int64) []byte { return []byte(fmt.Sprintf("rime-sync-v1:%d/wanxiang.bin", id)) }

type account struct {
	RepoID   int64
	RepoName string
	Branch   string
	AppID    int64
	api      *client
	ID       string            "json:\"id\""
	Client   string            "json:\"client\""
	Token    string            "json:\"token\""
	Refresh  string            "json:\"refresh\""
	Expires  int64             "json:\"expires\""
	Salt     []byte            "json:\"salt\""
	Key      []byte            "json:\"key\""
	Seen     bool              "json:\"seen\""
	Merged   map[string]string "json:\"merged\""
}
type snapshots map[string][]byte

func derive(phrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, phrase, salt, 600000, 32)
}
func validDict(b []byte) bool {
	if len(b) > 8<<20 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	h := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	return bytes.HasPrefix(h, []byte("# Rime user dictionary\n")) && bytes.Count(h, []byte("\n#@/db_name")) == 1 && bytes.Contains(h, []byte("\n#@/db_name\twanxiang\n")) && bytes.Contains(h, []byte("\n#@/db_type\tuserdb\n"))
}
func (a *account) gcm() (cipher.AEAD, error) {
	if a.RepoID <= 0 || len(a.Key) != 32 || len(a.Salt) != 16 {
		return nil, errData
	}
	block, err := aes.NewCipher(a.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// 旧版把认证标签放在密文之前，Go 的 GCM 接口放在末尾。
func (a *account) seal(entries snapshots) ([]byte, error) {
	g, err := a.gcm()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(entries)
	if err != nil || len(raw)+44 > maxFile {
		return nil, errData
	}
	data := make([]byte, 44+len(raw))
	copy(data, a.Salt)
	rand.Read(data[16:28])
	enc := g.Seal(nil, data[16:28], raw, binding(a.RepoID))
	copy(data[28:44], enc[len(raw):])
	copy(data[44:], enc[:len(raw)])
	return data, nil
}
func (a *account) open(data []byte) (snapshots, error) {
	if len(data) < 46 || len(data) > maxFile || !bytes.Equal(data[:16], a.Salt) {
		return nil, errData
	}
	g, err := a.gcm()
	if err != nil {
		return nil, err
	}
	enc := append(data[44:len(data):len(data)], data[28:44]...)
	raw, err := g.Open(nil, data[16:28], enc, binding(a.RepoID))
	if err != nil {
		return nil, errData
	}
	var s snapshots
	if json.Unmarshal(raw, &s) != nil || len(s) == 0 {
		return nil, errData
	}
	for id, b := range s {
		if !validID.MatchString(id) || !validDict(b) {
			return nil, errData
		}
	}
	return s, nil
}

var errNewDevice = errors.New("未发现万象用户词典，等待首次输入或云端快照")

type dictionary interface {
	backup() ([]byte, error)
	merge([]byte) error
}

// 先导出本机，再交给终末地合并。每台设备只写自己的快照。
func (a *account) exchange(s snapshots, d dictionary, save func() error, ready func() bool) ([]byte, error) {
	if !ready() {
		return nil, errBusy
	}
	mine, err := d.backup()
	// 新电脑还没输入过时，用已验证的远端快照建立用户词典，不能用空文件覆盖云端。
	bootstrap := errors.Is(err, errNewDevice) && len(s) > 0 && s[a.ID] == nil && len(a.Merged) == 0
	if err != nil && !bootstrap {
		return nil, err
	}
	if !bootstrap && !validDict(mine) {
		return nil, errData
	}
	if a.Merged == nil {
		a.Merged = map[string]string{}
	}
	for id, b := range s {
		if id == a.ID {
			continue
		}
		hash := fmt.Sprintf("%X", sha256.Sum256(b))
		if a.Merged[id] == hash {
			continue
		}
		if !ready() {
			return nil, errBusy
		}
		if err = d.merge(b); err != nil {
			return nil, err
		}
		a.Merged[id] = hash
		if err = save(); err != nil {
			return nil, err
		}
	}
	if bootstrap {
		if !ready() {
			return nil, errBusy
		}
		mine, err = d.backup()
		if err != nil {
			return nil, err
		}
		if !validDict(mine) {
			return nil, errData
		}
	}
	if bytes.Equal(mine, s[a.ID]) {
		return nil, nil
	}
	s[a.ID] = mine
	return a.seal(s)
}
