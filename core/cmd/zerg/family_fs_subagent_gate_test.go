// family_fs_subagent_gate_test.go —— `GAP-20261105-02`（P0）：子代理的**受审计正门**。
//
// 病灶（本单）：子代理跑在 bash 下 ⇒ `fs write` 的**父进程闸**对它一律 rc=2，
// 于是它只好拿编辑工具直落仓内件 —— **绕过 audit 与签名链**。
// 修法不是放宽闸，而是给一条**明示 + 受审计**的侧门：
//
//	ZERG_SUBAGENT_SESSION=<派单方注入> zerg fs write <件> --content … --by 'subagent:<id>' --yes
//
// 四组判据（✗ 禁恒绿 —— 每一格都有相反的那一格）：
//
//	① 有 session ＋ `--by subagent:<id>` ⇒ rc=0 · 件真写 · 审计行含 actor/session/双 sha/bytes；
//	② 同一发**不给** session ⇒ rc=2 · **点名** `ZERG_SUBAGENT_SESSION` · 件一个字节不动 · 审计零新增；
//	③ 有 session 也**不放宽路径面**：系统目录 / `..` 穿越 / 仓外绝对路径 ⇒ rc=2（与默认档同口径）；
//	④ 默认档零回归：不给 `subagent:` 前缀 ⇒ 照旧写成功 · 审计行**没有** actor 格；
//	   `--by` 只是自由文本里含「subagent」（不在前缀位）也**不许**误触发子代理档。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fssgWrite —— 在合成仓根里落一件（不依赖别的测试件的私有 helper）。
func fssgWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fssgSHA —— 审计行里那两格是**全量** sha256（不是人面那 16 位缩写）。
func fssgSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// fssgAuditLines —— 读 `<状态目录>/edit_audit.jsonl`（本包 fs 族审计的既有落点）。
func fssgAuditLines(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "edit_audit.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读审计件失败：%v", err)
	}
	rows := []map[string]any{}
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("审计行不是 JSON：%q：%v", ln, err)
		}
		rows = append(rows, m)
	}
	return rows
}

// TestFSWrite_SubagentViaWithSession —— 判据 ①：正门写成功 **且** 审计行可对账。
func TestFsWrite_SubagentViaWithSession(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	rel := filepath.Join("core", "cmd", "zerg", "subagent-probe.go")
	abs := filepath.Join(repo, rel)
	// 夹具内容必须是合法 Go：写面从 2026-11-08 起对 .go 件做语法自检
	// （GAP-20261108-06），非法内容会被闸拦住，测的就变成闸而不是本用例要测的鉴权。
	const before, after = "package main\n\n// 旧内容\n", "package main\n\n// 新内容\n"
	fssgWrite(t, abs, before)

	t.Setenv("ZERG_SUBAGENT_SESSION", "sess-gap-20261105-02")

	rc, out, errb := fsRunTest(t, repo, state, "write", rel,
		"--content", after, "--by", "subagent:egg-42", "--yes")
	if rc != 0 {
		t.Fatalf("正门写 ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	got, err := os.ReadFile(abs)
	if err != nil || string(got) != after {
		t.Fatalf("件内容不对：err=%v got=%q", err, string(got))
	}
	// 人面要有痕（不是只在 JSON 里）：stderr 明写子代理正门 + actor + session。
	for _, want := range []string{"子代理正门", "actor=egg-42", "session=sess-gap-20261105-02"} {
		if !strings.Contains(errb, want) {
			t.Errorf("stderr 缺 %q：%q", want, errb)
		}
	}

	rows := fssgAuditLines(t, state)
	if len(rows) != 1 {
		t.Fatalf("应有且只有 1 条审计行，实得 %d：%v", len(rows), rows)
	}
	r := rows[0]
	if r["event"] != "fs_file_written" {
		t.Errorf("事件名必须是既有 fs_file_written（不新造格式）：%v", r["event"])
	}
	if r["actor"] != "egg-42" {
		t.Errorf("actor 应是 `--by subagent:` 的 id 段：%v", r["actor"])
	}
	if r["session"] != "sess-gap-20261105-02" {
		t.Errorf("session 应取 ZERG_SUBAGENT_SESSION：%v", r["session"])
	}
	if r["fs_before_sha256"] != fssgSHA(before) {
		t.Errorf("before sha 不对：%v ≠ %s", r["fs_before_sha256"], fssgSHA(before))
	}
	if r["fs_after_sha256"] != fssgSHA(after) {
		t.Errorf("after sha 不对：%v ≠ %s", r["fs_after_sha256"], fssgSHA(after))
	}
	if r["fs_bytes"] != float64(len(after)) {
		t.Errorf("fs_bytes 不对：%v ≠ %d", r["fs_bytes"], len(after))
	}
	if r["by"] != "subagent:egg-42" {
		t.Errorf("by 应原样留住（人面自由文本口径不变）：%v", r["by"])
	}
}

// TestFSWrite_SubagentViaWithoutSession — 判据 ②：缺 session ⇒ rc=2 且点名；零副作用。
func TestFsWrite_SubagentViaWithoutSession(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	rel := filepath.Join("core", "cmd", "zerg", "subagent-probe.go")
	abs := filepath.Join(repo, rel)
	const before = "package main\n\n// 旧内容\n"
	fssgWrite(t, abs, before)

	// 空串 = 没注入（判据按 TrimSpace 非空）。
	t.Setenv("ZERG_SUBAGENT_SESSION", "")

	rc, out, errb := fsRunTest(t, repo, state, "write", rel,
		"--content", "package main\n\n// 新内容\n", "--by", "subagent:egg-42", "--yes")
	if rc != 2 {
		t.Fatalf("缺 session ⇒ rc=2：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "ZERG_SUBAGENT_SESSION") {
		t.Errorf("拒执文案必须**点名** ZERG_SUBAGENT_SESSION：%q", errb)
	}
	got, err := os.ReadFile(abs)
	if err != nil || string(got) != before {
		t.Fatalf("被拒的写不许动件：err=%v got=%q", err, string(got))
	}
	if rows := fssgAuditLines(t, state); len(rows) != 0 {
		t.Fatalf("被拒的写不许留审计行：%v", rows)
	}

	// ②b `--by subagent:` 后面**没 id** ⇒ 同样 rc=2 且点名「子代理 id」（即使 session 在）
	t.Setenv("ZERG_SUBAGENT_SESSION", "sess-x")
	rc, _, errb = fsRunTest(t, repo, state, "write", rel,
		"--content", "新内容", "--by", "subagent:", "--yes")
	if rc != 2 || !strings.Contains(errb, "子代理 id") {
		t.Fatalf("缺 actor ⇒ rc=2 · 点名「子代理 id」：rc=%d stderr=%q", rc, errb)
	}
	if rows := fssgAuditLines(t, state); len(rows) != 0 {
		t.Fatalf("②b 也不许留审计行：%v", rows)
	}
}

// TestFSWrite_SubagentViaStillRejectsBadPaths — 判据 ③：换角色**不换**路径判据。
func TestFsWrite_SubagentViaStillRejectsBadPaths(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	fssgWrite(t, filepath.Join(repo, "core", "keep.go"), "package core\n")

	t.Setenv("ZERG_SUBAGENT_SESSION", "sess-gap-20261105-02")

	cases := []struct{ name, target string }{
		{"系统目录", filepath.Join("/etc", "zerg-subagent-probe.conf")},
		{"仓外绝对路径", filepath.Join(t.TempDir(), "外仓件.txt")},
		{".. 穿越", filepath.Join("..", "逃逸.txt")},
		{"深层穿越", filepath.Join("core", "..", "..", "逃逸.txt")},
	}
	for _, c := range cases {
		rc, out, errb := fsRunTest(t, repo, state, "write", c.target,
			"--content", "x", "--by", "subagent:egg-42", "--yes")
		if rc != 2 {
			t.Errorf("%s（%s）⇒ rc=2：rc=%d stdout=%q stderr=%q", c.name, c.target, rc, out, errb)
			continue
		}
		if !strings.Contains(errb, "目标不在允许根内") {
			t.Errorf("%s ⇒ 拒执须与默认档**同口径**（「目标不在允许根内」）：%q", c.name, errb)
		}
	}
	for _, p := range []string{
		filepath.Join("/etc", "zerg-subagent-probe.conf"),
		filepath.Join(repo, "..", "逃逸.txt"),
	} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("被拒的目标不该落盘：%s", p)
		}
	}
	if rows := fssgAuditLines(t, state); len(rows) != 0 {
		t.Fatalf("路径被拒的写不许留审计行：%v", rows)
	}
}

// TestFSWrite_SubagentViaDefaultPathUnchanged — 判据 ④：默认档（对话路径）零回归。
func TestFsWrite_SubagentViaDefaultPathUnchanged(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	rel := filepath.Join("core", "cmd", "zerg", "plain.go")
	abs := filepath.Join(repo, rel)
	fssgWrite(t, abs, "package main\n\n// 旧\n")

	// 环境里就算有人塞了 session，也不许把「没写 subagent:」的普通写升格成子代理档。
	t.Setenv("ZERG_SUBAGENT_SESSION", "sess-should-be-ignored")
	t.Setenv("ZERG_CHAT_SESSION", "chat-abc")

	rc, out, errb := fsRunTest(t, repo, state, "write", rel,
		"--content", "package main\n\n// 新\n", "--by", "老张", "--yes")
	if rc != 0 {
		t.Fatalf("默认档写 ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if strings.Contains(errb, "子代理正门") {
		t.Errorf("默认档不该报子代理正门：%q", errb)
	}
	rows := fssgAuditLines(t, state)
	if len(rows) != 1 {
		t.Fatalf("应有 1 条审计行，实得 %d", len(rows))
	}
	r := rows[0]
	if _, has := r["actor"]; has {
		t.Errorf("默认档审计行**不许**多出 actor 格（历史形状零变化）：%v", r["actor"])
	}
	if r["session"] != "chat-abc" {
		t.Errorf("默认档 session 口径不变（ZERG_CHAT_SESSION）：%v", r["session"])
	}
	if r["by"] != "老张" {
		t.Errorf("默认档 by 口径不变：%v", r["by"])
	}

	// ④b 自由文本里「含」subagent 但不在前缀位 ⇒ 仍走默认档（✗ 不许误触发）。
	t.Setenv("ZERG_CHAT_SESSION", "")
	rc, _, errb = fsRunTest(t, repo, state, "write", rel,
		"--content", "package main\n\n// 再新\n", "--by", "外部 subagent 审核人", "--yes")
	if rc != 0 {
		t.Fatalf("非前缀位 ⇒ 默认档：rc=%d stderr=%q", rc, errb)
	}
	rows = fssgAuditLines(t, state)
	if len(rows) != 2 {
		t.Fatalf("应有 2 条审计行，实得 %d", len(rows))
	}
	if _, has := rows[1]["actor"]; has {
		t.Errorf("「含 subagent」不该被当成子代理档：%v", rows[1]["actor"])
	}
}

// TestFSWrite_SubagentViaStillObeysGateWindow — 判据 ⑤：正门也**不豁免**「门/提交在跑 ⇒ 只读」。
//
// 为什么单列：子代理支替换的是「角色」那一段，若顺手把提交窗口那一段绕了，
// 就等于「子代理可以在门跑的窗口里改指纹」——比默认档更宽，正是本单不许的形状。
func TestFsWrite_SubagentViaStillObeysGateWindow(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	rel := filepath.Join("core", "cmd", "zerg", "gate-window.go")
	abs := filepath.Join(repo, rel)
	fssgWrite(t, abs, "旧\n")

	lockDir := t.TempDir()
	fssgWrite(t, filepath.Join(lockDir, "gate-run.lock"), strconv.Itoa(os.Getpid())+"\n")
	t.Setenv("ZERG_GATE_LOCK_DIR", lockDir)
	t.Setenv("ZERG_SUBAGENT_SESSION", "sess-gap-20261105-02")

	rc, out, errb := fsRunTest(t, repo, state, "write", rel,
		"--content", "新\n", "--by", "subagent:egg-42", "--yes")
	if rc != 2 || !strings.Contains(errb, "本窗口只读") {
		t.Fatalf("门在跑 ⇒ 子代理档也要 rc=2「本窗口只读」：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if got, _ := os.ReadFile(abs); string(got) != "旧\n" {
		t.Fatalf("窗口内不许改件：%q", string(got))
	}
}
