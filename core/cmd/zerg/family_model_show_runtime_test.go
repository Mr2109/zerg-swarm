// family_model_show_runtime_test.go —— `zerg model show` 的**运行态两格**（`running` /
// `runtime_state` · 队列件 `task-1793900678904658000`【指路缺失】）回归牙。
//
// 病根（改前现读）：`model show --json` 只有 `id,host,backend,modality,mem_gb,peak_mem_gb,file,
// registry_id` —— 那是**跨主机注册表**（这台机「认识」哪些模型），**不是运行态**；读者拿它判不了
// 「跑没跑」，也没有任何一格指向能判的命令。⇒ 本件钉三件事：
//
//	① 模型在跑 ⇒ `running=true` 且 `runtime_state` **逐字**来自真源（子端 `/eggs` 的 `state`）；
//	② 不在跑   ⇒ `running=false`（正面证据：卵条目在而 `port=0`）；
//	③ 子端不通  ⇒ 两格 `unknown` ＋ **点名列**（✗ 静默空串、✗ 编一个枚举）；机不在册同一条口径；
//	④ 帮助面上那一行**可照抄**的指路（`运行态详情：zerg agent engines <机>`）。
//
// 全部合成盘面：主控 = `ZERG_PORT` 指本机合成 server；子端 = httptest（名册 `gateway/fleet.yaml`
// 指到它的端口）；名册落 `ZERG_REPO` 的临时仓根。**不碰真主控 / 真子端 / 真状态目录**。
package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const t79ModelID = "T79-demo-35b"

// t79Core 起合成主控（只答 `/api/fleet/models`），并把 `ZERG_PORT` 指到它。
func t79Core(t *testing.T, host string) {
	t.Helper()
	body := `{"models":[{"id":"` + t79ModelID + `","host":"` + host +
		`","backend":"llama-server","modality":"text","mem_gb":"24","file":"/w/t79.gguf",` +
		`"registry_id":"t79-demo-35b-q4-k-m"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fleet/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
	t.Setenv("ZERG_TOKEN", "") // 合成主控不看令牌；别让真令牌从环境漏进来
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
}

// t79Roster 写临时仓根的名册件（`gateway/fleet.yaml` 的 `fleet:` 段 —— 唯一真源的读法）。
func t79Roster(t *testing.T, machine, host string, port int) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "gateway")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建夹具仓根失败：%v", err)
	}
	line := "fleet:\n  " + machine + ": { host: " + host + ", port: " + strconv.Itoa(port) + ", os: macos, kind: work }\n"
	if err := os.WriteFile(filepath.Join(dir, "fleet.yaml"), []byte(line), 0o644); err != nil {
		t.Fatalf("写夹具名册失败：%v", err)
	}
	t.Setenv("ZERG_REPO", root)
}

// t79Child 起合成子端（`/eggs` 回据逐字给定），返回它的端口。
func t79Child(t *testing.T, eggsBody string) int {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/eggs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(eggsBody))
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

// t79Run 跑一条 `model show`（`--json` 只点运行态两格），回 (rc, stdout, stderr)。
func t79Run(t *testing.T) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := RunForTest([]string{"model", "show", t79ModelID, "--json", "id,host,running,runtime_state"}, &out, &errb)
	return rc, out.String(), errb.String()
}

// t79RuntimeCells 从 `--json` 包封里取第一行的 `running` / `runtime_state`（取不到即红：键必须恒在）。
func t79RuntimeCells(t *testing.T, stdout string) (string, string) {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout 不是合法 JSON（%v）：%q", err, stdout)
	}
	items, _ := env["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("应恰 1 行（单候选），实得 %d 行：%q", len(items), stdout)
	}
	row, _ := items[0].(map[string]any)
	got := func(k string) string {
		v, ok := row[k]
		if !ok {
			t.Fatalf("`--json` 里缺 %q 这一格（键必须恒在）：%q", k, stdout)
		}
		s, _ := v.(string)
		return s
	}
	return got("running"), got("runtime_state")
}

// ① 在跑：子端 `/eggs` 报 `port=9400 · state=idle_armed` ⇒ running=true 且状态**逐字**来自真源。
func TestModelShowRuntimeRunningFromChild(t *testing.T) {
	t79Core(t, "box-b")
	port := t79Child(t, `{"eggs":[{"egg_id":"t79-demo-35b-q4-k-m","model":"t79-demo-35b-q4-k-m",`+
		`"state":"idle_armed","port":9400,"pid":4242,"managed":true}],"residency":[]}`)
	t79Roster(t, "box-b", "127.0.0.1", port)

	rc, out, errb := t79Run(t)
	if rc != exitOK {
		t.Fatalf("应退 0，实得 %d · stderr=%s", rc, errb)
	}
	running, state := t79RuntimeCells(t, out)
	if running != "true" {
		t.Fatalf("在跑的那一枚 running 应为 true，实得 %q（stdout=%q）", running, out)
	}
	if state != "idle_armed" {
		t.Fatalf("runtime_state 应**逐字**取子端 /eggs 的 state（idle_armed），实得 %q", state)
	}
	if strings.Contains(errb, "运行态读不到") {
		t.Fatalf("读到了就不许点名「读不到」· stderr=%s", errb)
	}
}

// ② 不在跑：卵条目在而 `port=0` ⇒ running=false（**正面证据**，不是「读不到」）；状态仍逐字。
func TestModelShowRuntimeNotRunning(t *testing.T) {
	t79Core(t, "box-b")
	port := t79Child(t, `{"eggs":[{"egg_id":"t79-demo-35b-q4-k-m","model":"t79-demo-35b-q4-k-m",`+
		`"state":"idle","port":0,"managed":true}],"residency":[]}`)
	t79Roster(t, "box-b", "127.0.0.1", port)

	rc, out, errb := t79Run(t)
	if rc != exitOK {
		t.Fatalf("应退 0，实得 %d · stderr=%s", rc, errb)
	}
	running, state := t79RuntimeCells(t, out)
	if running != "false" {
		t.Fatalf("port=0 的那一枚 running 应为 false，实得 %q（stdout=%q）", running, out)
	}
	if state != "idle" {
		t.Fatalf("runtime_state 应逐字取回据的 state（idle），实得 %q", state)
	}
	if strings.Contains(errb, "运行态读不到") {
		t.Fatalf("有正面证据（port=0）就不许说「读不到」· stderr=%s", errb)
	}
}

// ③ 子端不通 ⇒ 两格 `unknown` ＋ **点名列**（子端不通）；机不在册同一条口径（✗ 静默空串）。
func TestModelShowRuntimeUnknownNamesReason(t *testing.T) {
	t.Run("子端不通", func(t *testing.T) {
		t79Core(t, "box-b")
		// 名册指一个**没人听**的口（先占后关 ⇒ 端口确定性地关着）。
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("占端口失败：%v", err)
		}
		dead := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		t79Roster(t, "box-b", "127.0.0.1", dead)

		rc, out, errb := t79Run(t)
		if rc != exitOK {
			t.Fatalf("运行态读不到不该翻成命令失败（应退 0），实得 %d · stderr=%s", rc, errb)
		}
		running, state := t79RuntimeCells(t, out)
		if running != "unknown" || state != "unknown" {
			t.Fatalf("子端不通 ⇒ 两格都应是 unknown，实得 running=%q runtime_state=%q", running, state)
		}
		if !strings.Contains(errb, "子端不通") {
			t.Fatalf("读不到要**点名原因**（子端不通），stderr 里没有：%s", errb)
		}
		if !strings.Contains(errb, "运行态详情：zerg agent engines <机>") {
			t.Fatalf("读不到要给可照抄的指路一行，stderr 里没有：%s", errb)
		}
	})

	t.Run("机不在册", func(t *testing.T) {
		t79Core(t, "box-z")
		t79Roster(t, "box-b", "127.0.0.1", 8100)

		rc, out, errb := t79Run(t)
		if rc != exitOK {
			t.Fatalf("应退 0，实得 %d · stderr=%s", rc, errb)
		}
		running, state := t79RuntimeCells(t, out)
		if running != "unknown" || state != "unknown" {
			t.Fatalf("机不在册 ⇒ 两格都应是 unknown，实得 running=%q runtime_state=%q", running, state)
		}
		if !strings.Contains(errb, "机不在册") {
			t.Fatalf("要逐条点名「机不在册」，stderr 里没有：%s", errb)
		}
	})
}

// ④ 帮助面：那一行指路要**在**（`运行态详情：zerg agent engines <机>`），且运行态两格登在 `--json` 字段表里。
func TestModelShowHelpCarriesRuntimePointer(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := RunForTest([]string{"model", "show", "--help"}, &out, &errb); rc != exitOK {
		t.Fatalf("`model show --help` 应退 0，实得 %d · stderr=%s", rc, errb.String())
	}
	help := out.String()
	for _, want := range []string{
		"运行态详情：zerg agent engines <机>",
		"running,runtime_state",
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("帮助里缺 %q：\n%s", want, help)
		}
	}
}
