// 维护者手工签发已验证的输入法组合。发布程序和 CI 都不需要读取签名私钥。
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"toolnest/internal/ime"
)

func main() {
	initialize := flag.Bool("init", false, "创建专用密钥，拒绝覆盖已有身份")
	input := flag.String("input", "", "已核对版本、摘要和大小的组合 JSON")
	output := flag.String("out", "", "仓库外的全新输出目录")
	flag.Parse()
	if err := sign(*initialize, *input, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// 仅限当前 Windows 用户，专用密钥固定在用户配置目录，不接受仓库提供的密钥路径。
func secure(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 8192 {
		return nil, errors.New("密钥长度无效")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	raw := unsafe.Slice(out.Data, out.Size)
	defer clear(raw)
	return bytes.Clone(raw), nil
}

func sign(init bool, input, output string) error {
	if !filepath.IsAbs(output) || input == "" {
		return errors.New("请指定 -input 和全新绝对路径 -out")
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	var compact bytes.Buffer
	if len(raw) > 32768 || json.Compact(&compact, raw) != nil {
		return errors.New("输入必须是小于 32 KiB 的有效 JSON")
	}
	payload := compact.Bytes()
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".config", "toolnest", "release-keys", "ime-catalog-v1")
	keyPath := filepath.Join(dir, "signing.dpapi")
	if err = os.Mkdir(output, 0700); err != nil {
		return err
	}
	if init {
		if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			return err
		}
		if err = os.Mkdir(dir, 0700); err != nil {
			return fmt.Errorf("无法创建新的密钥目录，不会覆盖原身份：%w", err)
		}
		_, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return e
		}
		defer clear(priv)
		protected, e := secure(priv, true)
		if e != nil {
			return e
		}
		if e = os.WriteFile(keyPath, protected, 0600); e != nil {
			return e
		}
	}
	enc, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	key, err := secure(enc, false)
	if err != nil {
		return err
	}
	defer clear(key)
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("密钥长度无效")
	}
	priv := ed25519.PrivateKey(key)
	pub := priv.Public().(ed25519.PublicKey)
	public := base64.StdEncoding.EncodeToString(pub)
	var previous ime.Bundle
	if !init {
		stored, e := os.ReadFile(filepath.Join("internal", "ime", "catalog.pub"))
		if e != nil || strings.TrimSpace(string(stored)) != public {
			return errors.New("签名身份与程序内置公钥不匹配")
		}
		current, e := os.ReadFile(filepath.Join("components", "wanxiang.json"))
		if e != nil {
			return e
		}
		previous, err = ime.ParseCatalog(current, public, previous)
		if err != nil {
			return err
		}
	}
	sig := ed25519.Sign(priv, payload)
	envelope, err := json.MarshalIndent(struct{ Payload, Signature []byte }{payload, sig}, "", "  ")
	if err != nil {
		return err
	}
	check, err := ime.ParseCatalog(envelope, public, previous)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, "catalog.pub"), []byte(public+"\n"), 0644); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, "wanxiang.json"), append(envelope, '\n'), 0644); err != nil {
		return err
	}
	fmt.Printf("已签发万象 %s（序号 %d），签名自检通过\n", check.Version, check.Sequence)
	return nil
}
