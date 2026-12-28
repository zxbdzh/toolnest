package ghmirror

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

// 主线路卡住时才补发备用请求，成功后下次只需请求最近赢家。
func TestMirrorStaggerAndRemember(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pool Pool
		urls := URLs("https://github.com/example/project/releases/latest")
		start := time.Now()
		got, err := First(t.Context(), &pool, urls, func(ctx context.Context, u string) (string, error) {
			switch u {
			case urls[0], urls[1]:
				<-ctx.Done()
				return "", ctx.Err()
			case urls[2]:
				if time.Since(start) == 0 {
					t.Error("sent backup in first batch")
				}
				return u, nil
			default:
				t.Errorf("unused route %s", u)
				return "", errors.New("unexpected")
			}
		})
		if err != nil || got != urls[2] {
			t.Fatalf("backup: %q, %v", got, err)
		}
		_, err = First(t.Context(), &pool, urls, func(_ context.Context, u string) (string, error) {
			if u != got {
				t.Errorf("unnecessary request to %s", u)
			}
			return u, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Minute)
		if _, warm := pool.Order(urls); warm {
			t.Fatal("preference never expired")
		}
	})
}

// 刚恢复联网时无需等满冷却期，已明确限流的域名仍然跳过。
func TestMirrorOfflineRecovery(t *testing.T) {
	var pool Pool
	urls := URLs("https://github.com/example/project/releases/latest")
	for _, u := range urls {
		pool.Failure(u)
	}
	pool.Observe(urls[0], &http.Response{StatusCode: http.StatusTooManyRequests})
	got, err := First(t.Context(), &pool, urls, func(_ context.Context, u string) (string, error) {
		return u, nil
	})
	if err != nil || got != urls[1] {
		t.Fatalf("recovery route: %q, %v", got, err)
	}
	for _, u := range urls {
		pool.Observe(u, &http.Response{StatusCode: http.StatusTooManyRequests})
	}
	if _, err := First(t.Context(), &pool, urls, func(_ context.Context, u string) (string, error) {
		t.Errorf("requested limited route %s", u)
		return "", nil
	}); err == nil {
		t.Fatal("expected temporary failure")
	}
}
