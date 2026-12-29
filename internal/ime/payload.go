package ime

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	installer = "EndfieldIME-v1.0.3-windows-installer.exe"
	scheme    = "rime-wanxiang-base.zip"
	model     = "wanxiang-lts-zh-hans.gram"
)

var pins = map[string]string{
	installer: "667fe6383b5a206978244a9be5c49d4e3e1ba3b5d400bc3d5327ff18343eb526",
	scheme:    "c9c599ea24ae3e1711784d0e11ea77f1d8d541bde147e868e29909a635135439",
	model:     "f524299e34277883f36068ec2cd036bac91d16656c39f66279c91408aa0a742b",
}

func verifyFile(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != want {
		return fmt.Errorf("文件校验失败，请重新下载：%s", filepath.Base(path))
	}
	return nil
}
