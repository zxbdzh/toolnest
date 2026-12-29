package ime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"toolnest/internal/core"
)

// 仅枚举已经过验签和解压校验的组件目录，绝不将用户目录整体视为可替换数据。
func managedFiles(dir string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(dir, path)
		if e != nil || !filepath.IsLocal(rel) {
			return errData
		}
		if rel == "custom_phrase.dict.yaml" || strings.HasSuffix(rel, ".custom.yaml") || strings.HasPrefix(filepath.Base(rel), "Custom_") {
			return nil
		}
		hash, e := hashFile(path)
		if e != nil {
			return e
		}
		files[rel] = hash
		return nil
	})
	return files, err
}
func hashFile(path string) (string, error) {
	if e := core.CheckDirectory(filepath.Dir(path)); e != nil {
		return "", e
	}
	st, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if !st.Mode().IsRegular() {
		return "", errData
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func conflicts(profile string, old, next map[string]string) error {
	var changed []string
	for name, want := range old {
		got, e := hashFile(filepath.Join(profile, name))
		if e != nil || got != want {
			changed = append(changed, name)
		}
	}
	for name := range next {
		if old[name] != "" {
			continue
		}
		if _, e := os.Lstat(filepath.Join(profile, name)); !os.IsNotExist(e) {
			changed = append(changed, name)
		}
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		return fmt.Errorf("%w，以下文件与原版不同：%s", errConflict, strings.Join(changed, "、"))
	}
	return nil
}
func swapComponents(profile, baseline, stage, work string, deploy, commit func() error) (err error) {
	old, e := managedFiles(baseline)
	if e != nil {
		return e
	}
	next, e := managedFiles(stage)
	if e != nil {
		return e
	}
	if e = conflicts(profile, old, next); e != nil {
		return e
	}
	saved := filepath.Join(work, "previous")
	var backed, added []string
	attempted := false
	move := func(from, to, name string) error {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		if e := core.CheckDirectory(filepath.Dir(dst)); e != nil {
			return e
		}
		if e := os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
			return e
		}
		return moveNew(src, dst)
	}
	defer func() {
		if err == nil {
			return
		}
		for _, n := range added {
			err = errors.Join(err, move(profile, stage, n))
		}
		for _, n := range backed {
			err = errors.Join(err, move(saved, profile, n))
		}
		if attempted {
			err = errors.Join(err, deploy())
		}
		err = fmt.Errorf("更新中止，已尝试恢复，备份在 %s：%w", saved, err)
	}()
	for n, h := range old {
		if next[n] == h {
			continue
		}
		if err = move(profile, saved, n); err != nil {
			return err
		}
		backed = append(backed, n)
		if err = verifyFile(filepath.Join(saved, n), h); err != nil {
			return err
		}
	}
	for n, h := range next {
		if old[n] == h {
			continue
		}
		if err = move(stage, profile, n); err != nil {
			return err
		}
		added = append(added, n)
	}
	attempted = true
	if err = deploy(); err != nil {
		return err
	}
	if err = conflicts(profile, next, nil); err != nil {
		return err
	}
	return commit()
}
