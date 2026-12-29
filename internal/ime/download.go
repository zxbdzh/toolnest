package ime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"toolnest/internal/network"
)

var mirrors = []string{"https://github.com/", "https://gh-proxy.com/https://github.com/", "https://ghproxy.net/https://github.com/"}

// 万象项目文档列出的国内模型节点。与其他线路使用相同的固定大小及 SHA-256。
const modelURL = "https://cnb.cool/amzxyz/rime-wanxiang/-/releases/download/model/" + model

type lowRate int64

func (r lowRate) Error() string {
	return fmt.Sprintf("速度偏低（%d KiB/s），已保留进度，尝试换源", r/1024)
}

// 下载器仅用于固定的公开文件，不复用同步请求、身份头、Cookie 或私有仓库链接。
func publicURL(addr string) bool {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	switch u.Hostname() {
	case "cnb.cool", "asset.cnb.cool", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com", "ghproxy.net", "gh-proxy.com":
		return true
	}
	return false
}
func (s *Service) downloadProgress(file, source string, received, total int64, speed float64) {
	s.change(func(v *View) {
		v.Message = "正在下载 " + file
		v.Source = source
		v.Received = received
		v.Total = total
		v.Speed = speed
	})
}
func (s *Service) fetchPart(client *network.Client, link, part string, size int64, allowSwitch bool) error {
	var offset int64
	if st, err := os.Lstat(part); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("缓存路径异常")
		}
		if st.Size() < size {
			offset = st.Size()
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	ctx, cancel := context.WithTimeout(s.runCtx, 35*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	// 为首包和读停顿单独计时，持续有数据但很慢的情况用下方速度窗口处理。
	timer := time.AfterFunc(10*time.Second, cancel)
	defer timer.Stop()
	res, err := client.Do(req)
	if err != nil {
		return errors.New("连接失败或超时")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
		if offset > 0 && allowSwitch {
			return errors.New("当前源不支持续传，保留断点")
		}
		offset = 0
	case 206:
		if res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size) {
			return errors.New("分段范围错误")
		}
	default:
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if (res.ContentLength >= 0 && res.ContentLength != size-offset) || strings.HasPrefix(res.Header.Get("Content-Type"), "text/") {
		return errors.New("不是预期的安装文件")
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if offset > 0 {
		flags = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 128<<10)
	start := time.Now()
	last, window := start, start
	total, mark := offset, offset
	for {
		n, e := res.Body.Read(buf)
		if n > 0 {
			timer.Reset(15 * time.Second)
			total += int64(n)
			if total > size {
				return errors.New("文件超出大小限制")
			}
			if _, err = f.Write(buf[:n]); err != nil {
				return err
			}
			now := time.Now()
			if now.Sub(last) >= time.Second || total == size {
				elapsed := now.Sub(window)
				rate := float64(total-mark) / max(elapsed.Seconds(), 0.001)
				s.downloadProgress(strings.TrimSuffix(filepath.Base(part), ".part"), sourceName(link), total, size, rate)
				last = now
				if elapsed >= 12*time.Second {
					// 末尾不足 8 MiB 时避免重连；若所有源都慢，最后选最快的继续。
					if allowSwitch && size-total > 8<<20 && rate < 512<<10 {
						return lowRate(max(1, int64(rate)))
					}
					mark, window = total, now
				}
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return errors.New("网络中断，已保留进度")
		}
	}
	if total != size {
		return io.ErrUnexpectedEOF
	}
	return f.Close()
}

func sourceName(link string) string {
	if link == modelURL {
		return "万象官方 CNB"
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(link, "https://"), "/")
	return host
}
func (s *Service) obtain(client *network.Client, urls []string, dst string, size int64, hash string) error {
	if verifyFile(dst, hash) == nil {
		return nil
	}
	part := dst + ".part"
	best, fastest := "", lowRate(0)
	for i := 0; i < len(urls) || (i == len(urls) && best != ""); i++ {
		if s.runCtx.Err() != nil {
			return context.Canceled
		}
		u := best
		if i < len(urls) {
			u = urls[i]
		}
		allowSwitch := i+1 < len(urls) || (i < len(urls) && best != "")
		var received int64
		if info, e := os.Stat(part); e == nil && info.Size() < size {
			received = info.Size()
		}
		s.downloadProgress(filepath.Base(dst), sourceName(u), received, size, 0)
		if err := s.fetchPart(client, u, part, size, allowSwitch); err != nil {
			if speed, ok := err.(lowRate); ok && speed > fastest {
				best, fastest = u, speed
			}

			continue
		}

		if verifyFile(part, hash) != nil {
			// 可能是上一源的断点不可靠。清掉本工具的损坏分片，不能让下一源复用。
			if e := os.Remove(part); e != nil {
				return e
			}

			continue
		}
		return os.Rename(part, dst)
	}
	return fmt.Errorf("%s 下载未完成，请检查网络后重试", filepath.Base(dst))
}
