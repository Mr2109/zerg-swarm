// resume_health_test.go —— 「续驻假成功」的判据。
//
// 病（实测 edge-node）：Start 回 ok ⇒ 日志写「续驻完成 port=9000」，但进程随后就死、`egg ls` 显示
// 「声明在但进程没了」、整机一个引擎都没有。根因：成功判据只看「受理」不看「活着」。
//
// 判据：
//  1. /health 返 200 才算探通；
//  2. /health 返 500 或连不上 ⇒ 探不通（不超时就返回 false）；
//  3. Start 回执里的 port 会被正确解析（float64 与 int 两种形态）；
//  4. 回执没端口 ⇒ 判 0（调用方据此当失败，✗ 不默认为 8000 之类）。
package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestResumeHealthy(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(ok.Close)
	port, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(ok.URL, "http://"), ":")[1])
	if !resumeHealthy(port, 3*time.Second) {
		t.Fatal("① /health 200 应判探通")
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	t.Cleanup(bad.Close)
	bp, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(bad.URL, "http://"), ":")[1])
	if resumeHealthy(bp, 1*time.Second) {
		t.Fatal("② /health 500 不许判探通")
	}
}

func TestResumePortOf(t *testing.T) {
	if got := resumePortOf(map[string]any{"port": float64(9400)}); got != 9400 {
		t.Fatalf("③ float64 端口应解成 9400，实得 %d", got)
	}
	if got := resumePortOf(map[string]any{"port": 9000}); got != 9000 {
		t.Fatalf("③ int 端口应解成 9000，实得 %d", got)
	}
	if got := resumePortOf(map[string]any{}); got != 0 {
		t.Fatalf("④ 无端口应判 0，实得 %d", got)
	}
}
