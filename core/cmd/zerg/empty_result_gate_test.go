package main

// empty_result_gate_test.go —— 空结果闸门（**三态**）的判据件。
//
// 三态口径（A 形态）：
//
//	① 真空集 / ② 查询没命中 ⇒ rc=0 · stdout **0 字节** · stderr **一行**「空结果：<条件摘要> · 共 0 条（非错）」
//	③ 空转（命令没干活）  ⇒ rc=8 · stdout 0 字节 · stderr「空转：… 不装成空结果」（fail-closed）
//
// 另有两条不变量：非空结果**一个字都不提**「空结果」（零回归）；`--json` 的 stdout 不被提示污染。
// 全部走 `run()`（与 `main()` 同一条入口）＋ 合成主控（`newSyntheticMaster` · 真 http 面），零真网。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ergMaster —— 合成主控（真 http 面 · 端口经 `ZERG_PORT` 指给 `newClient`）：零真网、零外部状态。
func ergMaster(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for p, body := range routes {
		b := body
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, b)
		})
	}
	srv := httptest.NewServer(mux)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	return srv
}

// ergHasEmptyResultLine —— stderr 里有没有一行**以** `空结果：` 开头（A 形态的判据，不看句中出现的字）。
func ergHasEmptyResultLine(stderr string) bool {
	for _, ln := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(ln, "空结果：") {
			return true
		}
	}
	return false
}

// ergRun 进程内跑一条命令，收回 (rc, stdout, stderr)。
func ergRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := run(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

// ergEmptyLineOK —— A 形态的一行判据：前缀 + 计数 + 「非错」，且**只有一行**。
// 只滤掉**会话环境**自带的那行根来源告警（`ZERG_STATE_DIR`/`TMPDIR` 非默认根点名）——
// 它不属于本命令的输出，且与本判据无关。
func ergEmptyLineOK(t *testing.T, stderr string) {
	t.Helper()
	lines := []string{}
	for _, ln := range strings.Split(strings.TrimSuffix(stderr, "\n"), "\n") {
		if strings.Contains(ln, "非默认根来源点名") {
			continue
		}
		lines = append(lines, ln)
	}
	if len(lines) != 1 {
		t.Errorf("空结果必须只给**一行** stderr，实得 %d 行：%q", len(lines), stderr)
		return
	}
	if !strings.HasPrefix(lines[0], "空结果：") ||
		!strings.Contains(lines[0], "· 共 0 条（非错）") {
		t.Errorf("空结果提示不是 A 形态：%q", lines[0])
	}
}

// ── ① 真空集：`{"models":[]}` ⇒ rc=0 · stdout 空 · stderr 一行 ─────────────────────────
func TestEmptyResultVacuousSet(t *testing.T) {
	srv := ergMaster(t, map[string]string{"/api/fleet/models": `{"models":[]}`})
	defer srv.Close()

	rc, out, errb := ergRun(t, "model", "ls")
	if rc != 0 {
		t.Errorf("真空集必须 rc=0（不得当成错），实得 rc=%d · stderr=%q", rc, errb)
	}
	if out != "" {
		t.Errorf("空结果不得在 stdout 留字节（表头也不行），实得 %q", out)
	}
	ergEmptyLineOK(t, errb)
}

// ── ② 查询没命中：条件摘要要如实带进那句话 ───────────────────────────────────────────
func TestEmptyResultFilterNoHit(t *testing.T) {
	srv := ergMaster(t, map[string]string{
		"/api/tasks": `{"tasks":[{"id":"task-1","status":"queued","issue_status":"queued","artifact_present":"no","model":"m","machine":"edge-node","priority":"P1","created_at":"2026-11-05T00:00:00+08:00","description":"d","slice_id":"s"}]}`,
	})
	defer srv.Close()

	rc, out, errb := ergRun(t, "task", "ls", "--where", "status=__nope__")
	if rc != 0 {
		t.Fatalf("过滤无命中仍是「确凿的空」⇒ rc=0，实得 rc=%d · stderr=%q", rc, errb)
	}
	if out != "" {
		t.Errorf("stdout 必须 0 字节，实得 %q", out)
	}
	ergEmptyLineOK(t, errb)
	if !strings.Contains(errb, "--where status=__nope__") {
		t.Errorf("条件摘要没带上 `--where` 谓词：%q", errb)
	}
}

// ── ③ 真结果：提示一个字节都不出现（零回归）────────────────────────────────────────
func TestNonEmptyResultNoNotice(t *testing.T) {
	srv := ergMaster(t, map[string]string{
		"/api/fleet/models": `{"models":[{"id":"m1","host":"edge-node","backend":"llama","modality":"text","mem_gb":"8","file":"/p"}]}`,
	})
	defer srv.Close()

	rc, out, errb := ergRun(t, "model", "ls")
	if rc != 0 {
		t.Fatalf("真结果 rc=%d · stderr=%q", rc, errb)
	}
	if !strings.Contains(out, "m1") {
		t.Errorf("真结果没出现在 stdout：%q", out)
	}
	if strings.Contains(errb, "空结果") || strings.Contains(errb, "空转") {
		t.Errorf("非空结果不得出现空结果/空转提示：%q", errb)
	}
}

// ── ③ 单字输入：族路由（动作列表 + `help --find` 指路）· rc=0 ────────────────────────
func TestSingleWordFamilyRoute(t *testing.T) {
	for _, word := range []string{"task", "model"} {
		rc, out, errb := ergRun(t, word)
		if rc != 0 {
			t.Errorf("单字 %q 必须 rc=0（不得当作错误），实得 rc=%d · stderr=%q", word, rc, errb)
			continue
		}
		if !strings.Contains(out, "族级用法") || !strings.Contains(out, "help --find") {
			t.Errorf("单字 %q 没走族路由（缺动作列表/指路）：stdout=%q", word, out)
		}
		if !strings.Contains(out, "zerg "+word+" ") {
			t.Errorf("单字 %q 的动作列表里没有族内动作：stdout=%q", word, out)
		}
		if strings.Contains(errb, "族名/中间节点") || strings.Contains(errb, "未知命令") {
			t.Errorf("单字 %q 不得再判成族名/未知命令：stderr=%q", word, errb)
		}
	}
}

// 两态契约（T69 2026-11-06 统一后）：`<族> --help` 退 **0**（中间节点帮助），面在 stdout；
// 改前那一格是 rc=2 + 判词落 stderr —— 那次改判**只动退码与去处**，动作清单/三条可照抄一字未变。
func TestFamilyHelpTwoStateUnchanged(t *testing.T) {
	rc, out, errb := ergRun(t, "model", "--help")
	if rc != 0 {
		t.Errorf("`zerg model --help` 应 rc=0（中间节点吃 --help 一律 0 · T69），实得 rc=%d · stderr=%q", rc, errb)
	}
	if !strings.Contains(out, "下可用动作") || !strings.Contains(out, "可照抄（三条") {
		t.Errorf("动作清单/可照抄那两条不见了：stdout=%q", out)
	}
	if strings.Contains(errb, "族名/中间节点") {
		t.Errorf("帮助面不该在 stderr 留判词：%q", errb)
	}
}

// ── ④ 空转：载荷缺键（`{}`）⇒ rc=8 fail-closed，不装成空结果 ───────────────────────
func TestNotRunPayloadMissingKey(t *testing.T) {
	srv := ergMaster(t, map[string]string{"/api/fleet/models": `{}`})
	defer srv.Close()

	rc, out, errb := ergRun(t, "model", "ls")
	if rc != 8 {
		t.Errorf("命令没干活必须 rc=8 fail-closed，实得 rc=%d · stderr=%q", rc, errb)
	}
	if out != "" {
		t.Errorf("空转不得在 stdout 留字节，实得 %q", out)
	}
	if !strings.Contains(errb, "空转") || !strings.Contains(errb, "rc=8") {
		t.Errorf("空转提示不成形：%q", errb)
	}
	if ergHasEmptyResultLine(errb) {
		t.Errorf("空转不得被装成空结果（不得出现 `空结果：` 行）：%q", errb)
	}
}

// ── ⑤ 机器可读：`--json` 的 stdout 只出 JSON，提示只进 stderr ───────────────────────
func TestJSONStdoutNotPolluted(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"空集", `{"models":[]}`},
		{"真结果", `{"models":[{"id":"m1","host":"edge-node","backend":"llama","modality":"text","mem_gb":"8","file":"/p"}]}`},
	}
	for _, c := range cases {
		srv := ergMaster(t, map[string]string{"/api/fleet/models": c.body})
		rc, out, errb := ergRun(t, "model", "ls", "--json", "id")
		srv.Close()
		if rc != 0 {
			t.Errorf("%s：rc=%d · stderr=%q", c.name, rc, errb)
			continue
		}
		if !json.Valid([]byte(out)) {
			t.Errorf("%s：stdout 不是合法 JSON（被提示污染）：%q", c.name, out)
		}
		if strings.Contains(out, "空结果") || strings.Contains(out, "空转") {
			t.Errorf("%s：提示混进了机器面：%q", c.name, out)
		}
		if c.name == "空集" {
			if !strings.Contains(errb, "空结果") {
				t.Errorf("空集的机器面也应有 stderr 一行提示：%q", errb)
			}
			var v map[string]any
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Errorf("空集 JSON 解不开：%v", err)
			} else if items, ok := v["items"].([]any); !ok || len(items) != 0 {
				t.Errorf("空集信封应带 items:[]，实得 %v", v["items"])
			}
		}
	}
}
