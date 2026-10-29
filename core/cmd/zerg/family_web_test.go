// family_web_test.go —— `zerg web search` **三态**判据（设计 v0.4 · 任务单 W1）。
//
// 为什么必须钉这三态：本机实测 SearXNG 曾 HTTP 200 但引擎全挂 ⇒ results 空。
// 若把空一律当「无结果」，对话会理直气壮地说「网上没有」—— 那是最坏的一种错。
//
//	全挂（不可用数 ≥ 名册分母）⇒ 8 不给结论
//	部分挂 + 空结果           ⇒ 0（确有引擎应答 ⇒ 真无结果）
//	有结果                    ⇒ 0
//	服务不可达                ⇒ 8
package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func webSearchStub(t *testing.T, searchBody, configBody string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, searchBody)
	})
	mux.HandleFunc("/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, configBody)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func webSearchRun(t *testing.T, baseURL string) (int, string, string) {
	t.Helper()
	t.Setenv("ZERG_SEARXNG_URL", baseURL)
	inv := &invocation{path: []string{"web", "search"}, args: []string{"测试查询"}}
	var out, errb bytes.Buffer
	rc := cmdWebSearch(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// 名册分母 2 · 不可用 2 ⇒ 全挂 ⇒ **8**（✗ 不许当成"无结果"）
func TestWebSearchAllEnginesDownIsBlocked(t *testing.T) {
	srv := webSearchStub(t,
		`{"results":[],"unresponsive_engines":[["brave","timeout"],["duckduckgo","CAPTCHA"]]}`,
		`{"engines":[{"enabled":true,"categories":["general"]},{"enabled":true,"categories":["general"]}]}`)
	rc, out, errb := webSearchRun(t, srv.URL)
	if rc != exitBlocked {
		t.Fatalf("全挂应退 %d（不给结论），实得 %d · stderr=%q", exitBlocked, rc, errb)
	}
	if !strings.Contains(errb, "搜不了") {
		t.Errorf("该明写「搜不了」，实得 stderr=%q", errb)
	}
	if strings.Contains(out, "无结果") {
		t.Errorf("全挂时**不许**在 stdout 写「无结果」，实得 %q", out)
	}
}

// 名册分母 3 · 不可用 1 ⇒ 还有引擎应答 ⇒ 空就是**真无结果** ⇒ 0
func TestWebSearchPartialDownEmptyIsOK(t *testing.T) {
	srv := webSearchStub(t,
		`{"results":[],"unresponsive_engines":[["brave","timeout"]]}`,
		`{"engines":[{"enabled":true,"categories":["general"]},{"enabled":true,"categories":["general"]},{"enabled":true,"categories":["general"]}]}`)
	rc, out, errb := webSearchRun(t, srv.URL)
	if rc != exitOK {
		t.Fatalf("部分挂 + 空结果应退 0，实得 %d · stderr=%q", rc, errb)
	}
	if !strings.Contains(out, "无结果") {
		t.Errorf("该写「无结果」，实得 %q", out)
	}
}

// 有结果 ⇒ 0，且 JSON 面按点名字段投影
func TestWebSearchHitsIsOKAndProjectsFields(t *testing.T) {
	srv := webSearchStub(t,
		`{"results":[{"url":"https://example.com/a","title":"标题","content":"片断内容"}],"unresponsive_engines":[]}`,
		`{"engines":[]}`)
	t.Setenv("ZERG_SEARXNG_URL", srv.URL)
	inv := &invocation{path: []string{"web", "search"}, args: []string{"q"}, jsonGiven: true, fields: []string{"url", "title"}}
	var out, errb bytes.Buffer
	if rc := cmdWebSearch(inv, &out, &errb); rc != exitOK {
		t.Fatalf("有结果应退 0，实得 %d · stderr=%q", rc, errb)
	}
	got := out.String()
	if !strings.Contains(got, "https://example.com/a") || !strings.Contains(got, "标题") {
		t.Fatalf("JSON 面缺字段：%q", got)
	}
	if strings.Contains(got, "snippet") {
		t.Errorf("没点名 snippet，不该出现（字段表投影）：%q", got)
	}
}

// 服务不可达 ⇒ 8（**不许**回落成 0 + 空结果）
func TestWebSearchUnreachableIsBlocked(t *testing.T) {
	srv := webSearchStub(t, `{}`, `{}`)
	base := srv.URL
	srv.Close() // 立刻关掉 ⇒ 连接拒绝
	rc, _, errb := webSearchRun(t, base)
	if rc != exitBlocked {
		t.Fatalf("不可达应退 %d，实得 %d · stderr=%q", exitBlocked, rc, errb)
	}
}

// 用法错 ⇒ 2（越界/非数字）
func TestWebSearchBadLimitIsUsage(t *testing.T) {
	srv := webSearchStub(t, `{"results":[]}`, `{"engines":[]}`)
	t.Setenv("ZERG_SEARXNG_URL", srv.URL)
	for _, bad := range []string{"abc", "0", "-1", "51"} {
		inv := &invocation{path: []string{"web", "search"}, args: []string{"q"}}
		inv.setValueFlag("--limit", bad)
		var out, errb bytes.Buffer
		if rc := cmdWebSearch(inv, &out, &errb); rc != exitUsage {
			t.Fatalf("--limit %q 应退 %d，实得 %d · stderr=%q", bad, exitUsage, rc, errb)
		}
	}
}

// W3 聚合面：点名才出、不点一字不多（本机真机 answers/infoboxes 全空 ⇒ 判据必须用桩 · 设计 §2.7 R3）
func TestWebSearchFacesOnlyWhenNamed(t *testing.T) {
	body := `{"results":[{"url":"https://e.com/a","title":"标题","content":"片断"}],
	          "answers":["四十二"],"suggestions":["换个说法"],"corrections":["拼写"],
	          "infoboxes":[{"infobox":"条目","content":"知识卡正文"}]}`
	srv := webSearchStub(t, body, `{"engines":[]}`)

	// 不点名 ⇒ 聚合面一个字都不许出现
	rc, out, errb := webSearchRun(t, srv.URL)
	if rc != exitOK {
		t.Fatalf("应退 0，实得 %d · %q", rc, errb)
	}
	for _, bad := range []string{"四十二", "换个说法", "拼写", "知识卡正文"} {
		if strings.Contains(out, bad) {
			t.Fatalf("没点名 %q 却出现在输出里：%q", bad, out)
		}
	}

	// 点名 answers ⇒ 只出 answers
	t.Setenv("ZERG_SEARXNG_URL", srv.URL)
	inv := &invocation{path: []string{"web", "search"}, args: []string{"q"}}
	inv.setValueFlag("--faces", "answers")
	var out2, errb2 bytes.Buffer
	if rc := cmdWebSearch(inv, &out2, &errb2); rc != exitOK {
		t.Fatalf("--faces answers 应退 0，实得 %d · %q", rc, errb2.String())
	}
	if !strings.Contains(out2.String(), "四十二") {
		t.Fatalf("点名 answers 却没出答案：%q", out2.String())
	}
	if strings.Contains(out2.String(), "知识卡正文") {
		t.Fatalf("只点名 answers，却把 infobox 也带出来了：%q", out2.String())
	}

	// 闭集外 ⇒ 2
	inv2 := &invocation{path: []string{"web", "search"}, args: []string{"q"}}
	inv2.setValueFlag("--faces", "nosuch")
	var out3, errb3 bytes.Buffer
	if rc := cmdWebSearch(inv2, &out3, &errb3); rc != exitUsage {
		t.Fatalf("--faces nosuch 应退 %d，实得 %d", exitUsage, rc)
	}
}
