// family_model_verify_test.go —— `zerg model verify <模型@机>`（缺口 GAP-20260926-04）的判据机检。
//
// 本件是这条新命令**自己的自检**（口径：新命令要配一格自检 · 正控 + 至少两条负控，且负控要能真红）。
// 判面 = 四方的**纯核心**（`mvVerdict` / `mvExit` / `mvCtxOfCmd`）—— 不碰真盘、不联网（把真源读数
// 与判定分开 ⇒ 判据能用合成输入钉死，负控红即真红）。
//
// 三档闭集 + 三态分离（拍板口径）：一致 / 不一致 / 缺席；读不到(8) ≠ 缺席 ≠ 不一致(1)。
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestModelVerifyConsistent —— **正控**：三方 ctx 全等（且都在）⇒ verdict=一致 · 退码 0。
func TestModelVerifyConsistent(t *testing.T) {
	vals := []int{65536, 65536, 65536}
	present := []bool{true, true, true}
	if v := mvVerdict(vals, present); v != mvAgree {
		t.Fatalf("正控：期望 verdict=%q，实得 %q", mvAgree, v)
	}
	if rc := mvExit(mvAgree, false); rc != exitOK {
		t.Fatalf("正控：期望退码 %d，实得 %d", exitOK, rc)
	}
}

// TestModelVerifyDisagreement —— **负控①（不一致档 · 真红）**：两方 ctx 不等 ⇒ verdict=不一致 · 退码 1。
func TestModelVerifyDisagreement(t *testing.T) {
	vals := []int{32768, 131072, 131072}
	present := []bool{true, true, true}
	if v := mvVerdict(vals, present); v != mvDisagree {
		t.Fatalf("负控①：期望 verdict=%q，实得 %q", mvDisagree, v)
	}
	rc := mvExit(mvDisagree, false)
	if rc != exitFail {
		t.Fatalf("负控①：期望退码 %d，实得 %d —— 判不一致必须退 1", exitFail, rc)
	}
	if rc == exitOK {
		t.Fatal("负控①：判不一致却退 0 —— 判据无牙（正是要拦的假绿）")
	}
}

// TestModelVerifyAbsent —— **负控②（缺席档 · 真红）**：有 ctx 读数的方不足两方 ⇒ verdict=缺席 · 退码 1。
// 缺席**必须**与「不一致」分成两档（口径：缺席 ≠ 不一致）—— 用只有一方在的输入钉它。
func TestModelVerifyAbsent(t *testing.T) {
	vals := []int{65536, 0, 0}
	present := []bool{true, false, false}
	v := mvVerdict(vals, present)
	if v != mvAbsent {
		t.Fatalf("负控②：期望 verdict=%q（只有一方在 ⇒ 没得比），实得 %q", mvAbsent, v)
	}
	if v == mvDisagree {
		t.Fatal("负控②：把「缺席」误判成「不一致」—— 三态未分离")
	}
	if rc := mvExit(v, false); rc != exitFail {
		t.Fatalf("负控②：期望退码 %d，实得 %d", exitFail, rc)
	}
}

// TestModelVerifyUnreadable —— **负控③（读不到档 · 真红）**：必需件读不到 ⇒ 退码 8（**不给结论**）。
// 关键：读不到**不得**被当成「一致」（0）或「不一致」（1）—— 三态分离的第三条边。
func TestModelVerifyUnreadable(t *testing.T) {
	if rc := mvExit(mvAgree, true); rc != exitBlocked {
		t.Fatalf("负控③：读不到时即使 ctx 一致也必须退 %d，实得 %d", exitBlocked, rc)
	}
	if rc := mvExit(mvDisagree, true); rc != exitBlocked {
		t.Fatalf("负控③：读不到优先于不一致 ⇒ 期望退 %d，实得 %d", exitBlocked, rc)
	}
	if rc := mvExit(mvAgree, true); rc == exitOK {
		t.Fatal("负控③：读不到却退 0 —— 「读不到不许当健康」被破")
	}
}

// TestModelVerifyCtxParse —— 从 `cmd` 两种名册写法里取 ctx（数组形 `"-c", "65536"` 与字符串形 `-c 65536`）。
func TestModelVerifyCtxParse(t *testing.T) {
	cases := []struct {
		cmd  string
		want int
		ok   bool
	}{
		{`["/opt/homebrew/bin/llama-server", "-m", "{file}", "-c", "131072", "-ngl", "999"]`, 131072, true},
		{`/opt/homebrew/bin/llama-server -m {file} --host 127.0.0.1 --port {port} -c 65536 -ngl 999`, 65536, true},
		{`/opt/homebrew/bin/llama-server -m {file} --port {port}`, 0, false},
		{``, 0, false},
	}
	for i, c := range cases {
		got, ok := mvCtxOfCmd(c.cmd)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("第 %d 例：cmd=%q 期望 (%d,%t)，实得 (%d,%t)", i+1, c.cmd, c.want, c.ok, got, ok)
		}
	}
}

// mvTestRows —— 五段合成行（与 cmdModelVerify 的登记序一一对应）。
func mvTestRows() []map[string]string {
	mk := func(side, source, value, state string) map[string]string {
		return map[string]string{
			"egg_id": "m1@node-a", "side": side, "source": source, "value": value,
			"authority": "x", "verdict": mvAgree, "key": mvCtxKey, "state": state, "note": "",
		}
	}
	return []map[string]string{
		mk(mvSideControl, "core/internal/api/control.go", "{}", mvPresentSt),
		mk(mvSideLocal, "~/agent/agent_models.yaml", "llama-server -c 65536", mvPresentSt),
		mk(mvSideProfile, "gateway/fleet.yaml", "ctx_window=65536", mvPresentSt),
		mk(mvSideProfile, "egg-profiles/m1.yaml", "65536", mvPresentSt),
		mk(mvSideRuntime, "引擎 /slots 的 n_ctx", "无通路", mvNoRouteSt),
	}
}

// TestModelVerifySegmentLabels —— D19 正控：五段按行序各一枚段名（profile 两行分意图/事实）。
func TestModelVerifySegmentLabels(t *testing.T) {
	got := mvSegmentLabels(mvTestRows())
	want := []string{"控制面", "本机注册表", "档案意图", "档案事实", "运行期实占"}
	if len(got) != len(want) {
		t.Fatalf("段名应 %d 枚（五段），实得 %d 枚：%q", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 段段名应为 %q，实得 %q（全表 %q）", i+1, want[i], got[i], got)
		}
	}
	// 负控：认不出的 side 必须留空 —— ✗ 不许编一个段名出来
	if l := mvSegmentLabels([]map[string]string{{"side": "mystery"}}); len(l) != 1 || l[0] != "" {
		t.Fatalf("认不出的 side 应留空（✗ 不编段名），实得 %q", l)
	}
}

// TestModelVerifySegmentHeaderRendered —— D19：人面每段前一行 `── 段名 ──`，行内容/列数不变。
func TestModelVerifySegmentHeaderRendered(t *testing.T) {
	rows := mvTestRows()
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		line := make([]string, 0, len(mvDisplay))
		for _, f := range mvDisplay {
			line = append(line, r[f])
		}
		table = append(table, line)
	}
	var out, errb strings.Builder
	renderRowsSect(&out, &errb, false, mvDisplay, table, mvSegmentLabels(rows))
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 1+len(rows)+len(rows) {
		t.Fatalf("行式面应为 表头 1 + 段头 %d + 数据 %d = %d 行，实得 %d 行 · stdout=%q",
			len(rows), len(rows), 1+2*len(rows), len(lines), out.String())
	}
	wantHeads := []string{"── 控制面 ──", "── 本机注册表 ──", "── 档案意图 ──", "── 档案事实 ──", "── 运行期实占 ──"}
	for i, h := range wantHeads {
		if got := lines[1+i*2]; got != h {
			t.Fatalf("第 %d 段段头应为 %q，实得 %q · stdout=%q", i+1, h, got, out.String())
		}
		cols := strings.Split(lines[2+i*2], "\t")
		if len(cols) != len(mvDisplay) {
			t.Fatalf("第 %d 段数据行应 %d 列（段头不吃列），实得 %d 列 · 行=%q",
				i+1, len(mvDisplay), len(cols), lines[2+i*2])
		}
	}
	// 负控：不给 labels ⇒ 逐字节等同旧 renderRows（无段头）
	var plain strings.Builder
	renderRows(&plain, &errb, false, mvDisplay, table)
	if strings.Contains(plain.String(), "──") {
		t.Fatalf("labels=nil 时不许出段头（旧面零变化）：%q", plain.String())
	}
}

// TestModelVerifyJSONUnaffectedBySegments —— D19 机读面：端到端 `--json` 仍只出 9 格、值原样、无段头。
func TestModelVerifyJSONUnaffectedBySegments(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	profiles := filepath.Join(root, "profiles")
	for _, d := range []string{filepath.Join(root, "gateway"), filepath.Join(home, "agent"), profiles} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建夹具目录失败：%v", err)
		}
	}
	write := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("写夹具件失败 %s：%v", p, err)
		}
	}
	write(filepath.Join(root, "gateway", "fleet.yaml"), "models:\n  m1:\n    - { host: node-a, ctx_window: 65536 }\n")
	write(filepath.Join(home, "agent", "agent_models.yaml"), "m1:\n  cmd: llama-server -m {file} -c 65536\n")
	write(filepath.Join(profiles, "m1.yaml"), "ctx_window: 65536\n")
	t.Setenv("ZERG_REPO", root)
	t.Setenv("HOME", home)
	t.Setenv("ZERG_EGG_PROFILE_DIR", profiles)

	var out, errb strings.Builder
	if rc := RunForTest([]string{"model", "verify", "m1@node-a"}, &out, &errb); rc != 0 {
		t.Fatalf("`model verify m1@node-a` 退码 %d（要 0）· stdout=%s · stderr=%s", rc, out.String(), errb.String())
	}
	for _, h := range []string{"── 控制面 ──", "── 本机注册表 ──", "── 档案意图 ──", "── 档案事实 ──", "── 运行期实占 ──"} {
		if !strings.Contains(out.String(), h) {
			t.Fatalf("人面缺段头 %q · stdout=%s", h, out.String())
		}
	}

	var jout, jerr strings.Builder
	if rc := RunForTest([]string{"model", "verify", "m1@node-a", "--json", strings.Join(mvFields, ",")}, &jout, &jerr); rc != 0 {
		t.Fatalf("`model verify --json` 退码 %d（要 0）· stderr=%s", rc, jerr.String())
	}
	if strings.Contains(jout.String(), "──") {
		t.Fatalf("`--json` 里出现段头 ⇒ 机读面被污染：%s", jout.String())
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(jout.String()), &env); err != nil {
		t.Fatalf("`--json` 不是合法包封：%v · stdout=%s", err, jout.String())
	}
	if len(env.Items) != 5 {
		t.Fatalf("`--json` 应 5 行（四值闭集 · profile 两行），实得 %d", len(env.Items))
	}
	wantSides := []string{mvSideControl, mvSideLocal, mvSideProfile, mvSideProfile, mvSideRuntime}
	for i, it := range env.Items {
		if len(it) != len(mvFields) {
			t.Fatalf("第 %d 行应 %d 格（九格白名单），实得 %d 格：%v", i+1, len(mvFields), len(it), it)
		}
		for k := range it {
			found := false
			for _, f := range mvFields {
				if f == k {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("第 %d 行出现白名单外的格 %q ⇒ `--json` 9 格被改", i+1, k)
			}
		}
		if it["side"] != wantSides[i] {
			t.Fatalf("第 %d 行 side 应为 %q，实得 %q", i+1, wantSides[i], it["side"])
		}
		if it["verdict"] != mvAgree {
			t.Fatalf("第 %d 行 verdict 应为 %q，实得 %q", i+1, mvAgree, it["verdict"])
		}
	}
}
