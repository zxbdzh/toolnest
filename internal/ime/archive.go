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

const (
	dictWanxiang = "wanxiang"
	dictRimeIce  = "rime_ice"
)

func validDictName(name string) bool { return name == dictWanxiang || name == dictRimeIce }

// 保留旧版设备授权与万象快照的绑定值。
func binding(id int64) []byte { return dictionaryBinding(id, dictWanxiang) }
func dictionaryBinding(id int64, name string) []byte {
	return []byte(fmt.Sprintf("rime-sync-v1:%d/%s.bin", id, name))
}

type account struct {
	RepoID   int64
	RepoName string
	Branch   string
	AppID    int64
	api      *client
	ID       string `json:"id"`
	Client   string `json:"client"`
	Token    string `json:"token"`
	Refresh  string `json:"refresh"`
	Expires  int64  `json:"expires"`
	Salt     []byte `json:"salt"`
	Key      []byte `json:"key"`
	// 万象保留旧授权的顶层 seen / merged。雾凇按同一设备 ID 独立记录。
	dictState
	Ice dictState `json:"rime_ice,omitzero"`
}

type dictState struct {
	Seen   bool              `json:"seen"`
	Merged map[string]string `json:"merged"`
}

func (a *account) state(name string) *dictState {
	if name == dictRimeIce {
		return &a.Ice
	}
	return &a.dictState
}

type snapshots map[string][]byte

func derive(phrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, phrase, salt, 600000, 32)
}
func validDict(name string, b []byte) bool {
	if !validDictName(name) || len(b) > 8<<20 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	h := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	return bytes.HasPrefix(h, []byte("# Rime user dictionary\n")) &&
		bytes.Count(h, []byte("\n#@/db_name")) == 1 && bytes.Contains(h, []byte("\n#@/db_name\t"+name+"\n")) &&
		bytes.Count(h, []byte("\n#@/db_type")) == 1 && bytes.Contains(h, []byte("\n#@/db_type\tuserdb\n"))
}

// 刚启用的方案可能已经创建数据库，但导出的快照还只有元数据。
func hasEntries(data []byte) bool {
	for line := range bytes.Lines(data) {
		if line = bytes.TrimSpace(line); len(line) != 0 && line[0] != '#' {
			return true
		}
	}
	return false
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
func (a *account) seal(name string, entries snapshots) ([]byte, error) {
	if !validDictName(name) {
		return nil, errData
	}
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
	enc := g.Seal(nil, data[16:28], raw, dictionaryBinding(a.RepoID, name))
	copy(data[28:44], enc[len(raw):])
	copy(data[44:], enc[:len(raw)])
	return data, nil
}
func (a *account) open(name string, data []byte) (snapshots, error) {
	if !validDictName(name) || len(data) < 46 || len(data) > maxFile || !bytes.Equal(data[:16], a.Salt) {
		return nil, errData
	}
	g, err := a.gcm()
	if err != nil {
		return nil, err
	}
	enc := append(data[44:len(data):len(data)], data[28:44]...)
	raw, err := g.Open(nil, data[16:28], enc, dictionaryBinding(a.RepoID, name))
	if err != nil {
		return nil, errData
	}
	var s snapshots
	if json.Unmarshal(raw, &s) != nil || len(s) == 0 {
		return nil, errData
	}
	for id, b := range s {
		if !validID.MatchString(id) || !validDict(name, b) {
			return nil, errData
		}
	}
	return s, nil
}

var errNewDevice = errors.New("未发现受支持的个人词库，等待首次输入或云端快照")

type dictionary interface {
	dictionaryName() string
	backup() ([]byte, error)
	merge([]byte) error
}

// 先导出本机，再交给终末地合并。每台设备只写自己的快照。
func (a *account) exchange(s snapshots, d dictionary, save func() error, ready func() bool) ([]byte, error) {
	name := d.dictionaryName()
	if !validDictName(name) {
		return nil, errData
	}
	state := a.state(name)
	if !ready() {
		return nil, errBusy
	}
	mine, err := d.backup()
	if err != nil && !errors.Is(err, errNewDevice) {
		return nil, err
	}
	if err == nil && !validDict(name, mine) {
		return nil, errData
	}
	// 只允许新设备从云端初始化，防止空库覆盖已有词条。
	bootstrap := errors.Is(err, errNewDevice) || !hasEntries(mine)
	if bootstrap && (len(state.Merged) != 0 || hasEntries(s[a.ID])) {
		return nil, errors.New("本机词库为空，已保留远端快照，请检查终末地用户目录")
	}
	if state.Merged == nil {
		state.Merged = map[string]string{}
	}
	for id, b := range s {
		// 旧版可能上传过只有文件头的快照，跳过即可，不删远端记录。
		if id == a.ID || !hasEntries(b) {
			continue
		}
		hash := fmt.Sprintf("%X", sha256.Sum256(b))
		if state.Merged[id] == hash {
			continue
		}
		if !ready() {
			return nil, errBusy
		}
		if err = d.merge(b); err != nil {
			return nil, err
		}
		state.Merged[id] = hash
		if err = save(); err != nil {
			return nil, err
		}
	}
	if bootstrap {
		if len(state.Merged) == 0 {
			return nil, errNewDevice
		}
		if !ready() {
			return nil, errBusy
		}
		mine, err = d.backup()
		if errors.Is(err, errNewDevice) {
			return nil, errors.New("合并后未找到本机词库，已保留远端快照")
		}
		if err != nil {
			return nil, err
		}
		if !validDict(name, mine) || !hasEntries(mine) {
			return nil, errors.New("合并后没有可用词条，已保留远端快照")
		}
	}
	if bytes.Equal(mine, s[a.ID]) {
		return nil, nil
	}
	s[a.ID] = mine
	return a.seal(name, s)
}
