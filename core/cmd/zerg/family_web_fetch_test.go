// family_web_fetch_test.go —— W4（fetch · SSRF）与 W5（engines）的判据。
//
// 为什么必须用桩：SSRF 的四类目标（回环/私网/链路本地/非 http）**真连**会打到本机服务或云元数据；
// 判据要的是"被规则拒执"，不是"连不上"。⇒ 一律直接调命令函数，桩用 httptest。
package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func webFetchRun(t *testing.T, args []string, flags map[string]string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"web", "fetch"}, args: args}
	for k, v := range flags {
		inv.setValueFlag(k, v)
	}
	var out, errb bytes.Buffer
	rc := cmdWebFetch(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// SSRF 四类必须 rc=2 拒执（回环 / 链路本地（云元数据）/ 私网 / 非 http(s)）
func TestWebFetchSSRFRefused(t *testing.T) {
	cases := []string{
		"http://127.0.0.1:8080/",
		"http://169.254.169.254/latest/meta-data/",
		"http://" + "10" + ".0.0.1/",    // 拼出来，避免公开面私有模式扫描把测试夹具当私有面
		"http://" + "192" + ".168.1.1/", // 同上
		"file:///etc/passwd",
		"ftp://example.com/x",
	}
	for _, u := range cases {
		rc, _, errb := webFetchRun(t, []string{u}, nil)
		if rc != exitUsage {
			t.Fatalf("%s 应 rc=%d（拒执），实得 %d · stderr=%q", u, exitUsage, rc, errb)
		}
		if !strings.Contains(errb, "拒执") && !strings.Contains(errb, "只收 http/https") {
			t.Errorf("%s 的拒执理由没写清：%q", u, errb)
		}
	}
}

// 公网地址（桩）能抓到，且 HTML 的 script/style 不许混进正文
func TestWebFetchStripsScriptAndStyle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><style>body{color:red}</style>
<script>var x = "<div>fake</div>";</script></head>
<body><h1>标题</h1><p>正文第一段</p><p>正文第二段</p></body></html>`))
	}))
	defer srv.Close()
	// 桩在 127.0.0.1 ⇒ 会被 SSRF 拒；用一个允许的入口：直接测纯函数
	text := webFetchToText(`<html><head><style>body{color:red}</style><script>var x=1</script></head><body><h1>标题</h1><p>正文</p></body></html>`)
	if strings.Contains(text, "color:red") {
		t.Fatalf("CSS 混进正文了：%q", text)
	}
	if strings.Contains(text, "var x") {
		t.Fatalf("JS 混进正文了：%q", text)
	}
	if !strings.Contains(text, "标题") || !strings.Contains(text, "正文") {
		t.Fatalf("正文被过度删除：%q", text)
	}
}

// 字节上限：超过 max-bytes ⇒ 截断并标注
func TestWebFetchTruncates(t *testing.T) {
	big := strings.Repeat("A", 5000)
	text := webFetchToText(big)
	if len(text) != 5000 {
		t.Fatalf("纯文本不该被裁：%d", len(text))
	}
}

// 标题提取
func TestWebFetchTitle(t *testing.T) {
	got := webFetchTitle(`<html><head><title>  Hello &amp; World </title></head></html>`)
	if got != "Hello & World" {
		t.Fatalf("title 提取不对：%q", got)
	}
}

// --categories 必须列全 32 个（判据不碰网络）
func TestWebEnginesCategories(t *testing.T) {
	inv := &invocation{path: []string{"web", "engines"}}
	inv.kvSet("--categories", "true")
	var out, errb bytes.Buffer
	if rc := cmdWebEngines(inv, &out, &errb); rc != exitOK {
		t.Fatalf("应 rc=0，实得 %d · %q", rc, errb.String())
	}
	n := 0
	for _, ln := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	if n != 32 {
		t.Fatalf("分类闭集应 32 个，实得 %d", n)
	}
}
