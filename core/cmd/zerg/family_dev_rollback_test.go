// family_dev_rollback_test.go —— `zerg dev rollback`（受限回退门 · 任务单 task-1793721994829989000）的回归牙。
//
// 判据五格（**全部在合成仓根 + 合成状态目录里跑**，不碰真仓 / 真 `~/.zerg/state`）：
//
//	① 本 session 改过、盘面未变 ⇒ 退 0、件**逐字节**回到改前、审计新增一行 `fs_file_rolled_back`
//	   且**双 sha 与盘面真值对得上**（before == 写完那一版、after == 退回来的那一版）；
//	② 审计里**没有该件的任何写记录** ⇒ 退 2 并点名「无记录」；
//	③ 有记录但**不是本 session 的** ⇒ 退 2 并点名「跨 session」＋ 末次写是谁；
//	④ 盘面**已被改过**（现盘 sha ≠ 那笔写的 after）⇒ 退 1「已被他人改过，拒退」· 件一个字不动；
//	⑤ 改前**没有可用内容**（当时只记了 sha / 归档被清）⇒ 退 2 拒执并说明 · 件一个字不动。
//
// 另加三格（同一条门的边界，属于「不许递归 / 不许偷偷删件 / 干跑零副作用」）：
// ⑥ 一步一档（两笔写 ⇒ 退一次只回到第二笔的写前态，✗ 不跳级）；
// ⑦ 新件档（改前不在盘）⇒ 2 拒执（回退 = 删件，本门不做）；
// ⑧ `--dry-run` ⇒ 退 0、计划件、件与审计**一格不动**。
package main_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

const rbSession = "sess-rb-test"

// rbArchivePath —— 退点件落点（与 `devEditLandReturnPoint` 同口径：压平件名 · 按日归档）。
func rbArchivePath(state, rel string) string {
	safe := strings.ReplaceAll(filepath.ToSlash(rel), "/", "__")
	return filepath.Join(state, "退点归档-"+time.Now().Format("20060102"), safe)
}

// rbAuditLine —— 造一行写审计（字段名与 `edit_audit.jsonl` 既有口径逐字相同）。
func rbAuditLine(t *testing.T, rec map[string]any) string {
	t.Helper()
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// rbAppendAudit —— 往合成账里追加若干行。
func rbAppendAudit(t *testing.T, state string, lines ...string) {
	t.Helper()
	p := filepath.Join(state, "edit_audit.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "")); err != nil {
		t.Fatal(err)
	}
}

// rbAuditRows —— 读回合成账（逐行 JSON）。
func rbAuditRows(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "edit_audit.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	out := []map[string]any{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var r map[string]any
		if err := json.Unmarshal([]byte(ln), &r); err != nil {
			t.Fatalf("合成账里有非 JSON 行：%q", ln)
		}
		out = append(out, r)
	}
	return out
}

// runDevRollback —— 跑**当前源码**的 `dev rollback`（`zerg.RunForTest` · 与 `main()` 同一条派发路）。
func runDevRollback(t *testing.T, repo, state string, argv ...string) (int, string, string) {
	t.Helper()
	t.Setenv("ZERG_REPO", repo)
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_EDIT_AUDIT", filepath.Join(state, "edit_audit.jsonl"))
	t.Setenv("ZERG_CHAT_SESSION", "")
	t.Setenv("ZERG_SUBAGENT_SESSION", "")
	t.Setenv("ZERG_WRITE_ALLOW", "1") // 写面角色闸：测试进程直调写面
	var out, errb bytes.Buffer
	rc := zerg.RunForTest(append([]string{"dev", "rollback"}, argv...), &out, &errb)
	return rc, out.String(), errb.String()
}

// rbFixture —— 合成仓根 + 一件目标件（内容 = 那笔写**写完**的样子）。
func rbFixture(t *testing.T, before, after string) (repo, state, rel string) {
	t.Helper()
	repo = t.TempDir()
	state = t.TempDir()
	rel = filepath.Join("core", "cmd", "zerg", "target_rb.go")
	mustWrite(t, filepath.Join(repo, rel), after)
	return repo, state, rel
}

// rbEditRow —— 一行 `event=edit`（`dev edit` 的口径）。
func rbEditRow(rel, before, after, session string) map[string]any {
	return map[string]any{
		"at": "2026-11-05T02:00:00+08:00", "event": "edit", "file": rel, "mode": "from",
		"before_sha256": sha256hex([]byte(before)), "after_sha256": sha256hex([]byte(after)),
		"before_bytes": len(before), "after_bytes": len(after),
		"by": "夹具", "session": session, "audit_path": "x",
	}
}

const rbBefore = "package main\n\n// 原件\n"
const rbAfter = "package main\n\n// 改后\n"

// ① 本 session 改过 + 盘面未变 ⇒ 真退，且审计双 sha 与盘面真值对得上。
func TestDevRollback_RestoresOwnSessionOneStep(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore) // 退点前置落下的改前整件
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))

	rc, out, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 0 {
		t.Fatalf("① 本 session 改过且盘面未变 ⇒ 退 0，得到 %d · stdout=%s · stderr=%s", rc, out, errb)
	}
	got, _ := os.ReadFile(filepath.Join(repo, rel))
	if string(got) != rbBefore {
		t.Errorf("① 件要逐字节回到改前：got=%q want=%q", got, rbBefore)
	}
	rows := rbAuditRows(t, state)
	if len(rows) != 2 {
		t.Fatalf("① 审计要**只增一行**（1 → 2），得到 %d 行", len(rows))
	}
	last := rows[1]
	if last["event"] != "fs_file_rolled_back" {
		t.Errorf("① 回退事件名要是 fs_file_rolled_back：%v", last["event"])
	}
	// 双 sha：before = 回退前现盘（= 那笔写的 after）· after = 回退后现盘（= 那笔写的 before）。
	if last["before_sha256"] != sha256hex([]byte(rbAfter)) {
		t.Errorf("① 审计 before_sha256 要 == 回退前现盘：%v want %s", last["before_sha256"], sha256hex([]byte(rbAfter)))
	}
	if last["after_sha256"] != sha256hex([]byte(rbBefore)) {
		t.Errorf("① 审计 after_sha256 要 == 回退后现盘：%v want %s", last["after_sha256"], sha256hex([]byte(rbBefore)))
	}
	// 审计说的 == 盘上真的（两枚 sha 逐枚现算复核）。
	if diskSHA := sha256hex(got); diskSHA != last["after_sha256"] {
		t.Errorf("① 审计 after_sha256 与现盘 sha 对不上：%v vs %s", last["after_sha256"], diskSHA)
	}
	if last["session"] != rbSession {
		t.Errorf("① 回退行要记 session：%v", last["session"])
	}
	if last["source_event"] != "edit" || last["source_before_sha256"] != sha256hex([]byte(rbBefore)) {
		t.Errorf("① 回退行要回指退的是哪一行（source_event/source_before_sha256）：%v", last)
	}
	if !strings.Contains(out, "已回退") {
		t.Errorf("① 人面要打出「已回退」：%q", out)
	}
}

// ② 无记录 ⇒ 退 2 点名。
func TestDevRollback_NoRecordRefuses(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	// 账里只有**别的件**，与该件无关。
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow("core/cmd/zerg/other.go", "a", "b", rbSession)))

	rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 2 {
		t.Fatalf("② 无记录 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "无记录") {
		t.Errorf("② 要点名「无记录」：%q", errb)
	}
	got, _ := os.ReadFile(filepath.Join(repo, rel))
	if string(got) != rbAfter {
		t.Errorf("② 拒执 ⇒ 件一个字不动：%q", got)
	}
}

// ③ 跨 session ⇒ 退 2 点名（并打出末次写是谁）。
func TestDevRollback_CrossSessionRefuses(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore)
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, "chat_别人的会话")))

	rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 2 {
		t.Fatalf("③ 跨 session ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "跨 session") || !strings.Contains(errb, "chat_别人的会话") {
		t.Errorf("③ 要点名跨 session 与末次写是谁：%q", errb)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, rel)); string(got) != rbAfter {
		t.Errorf("③ 拒执 ⇒ 件一个字不动：%q", got)
	}
	if n := len(rbAuditRows(t, state)); n != 1 {
		t.Errorf("③ 拒执 ⇒ 不落审计行（要 1 行），得到 %d", n)
	}
}

// ④ 盘面已被改过 ⇒ 退 1「已被他人改过，拒退」。
func TestDevRollback_DiskChangedRefuses(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore)
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))
	// 别人在盘上又动了一笔（现盘不再是「我改完之后」的样子）。
	const thirdParty = "package main\n\n// 别人又改了一版\n"
	mustWrite(t, filepath.Join(repo, rel), thirdParty)

	rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 1 {
		t.Fatalf("④ 盘面已被改过 ⇒ 退 1，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "已被他人改过") || !strings.Contains(errb, "拒退") {
		t.Errorf("④ 要点名「已被他人改过，拒退」：%q", errb)
	}
	got, _ := os.ReadFile(filepath.Join(repo, rel))
	if string(got) != thirdParty {
		t.Errorf("④ 拒退 ⇒ 别人的改动一个字都不许碰：%q", got)
	}
	if n := len(rbAuditRows(t, state)); n != 1 {
		t.Errorf("④ 拒退 ⇒ 不落审计行（要 1 行），得到 %d", n)
	}
}

// ⑤ 改前无可用内容（只记了 sha、没存内容）⇒ 拒执并说明。
func TestDevRollback_NoContentRefuses(t *testing.T) {
	t.Run("edit 行 · 归档里没有同 sha 的件", func(t *testing.T) {
		repo, state, rel := rbFixture(t, rbBefore, rbAfter)
		rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))
		// ✗ 不落退点件（模拟「当时只记了 sha」）

		rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
		if rc != 2 {
			t.Fatalf("⑤ 无内容可回 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
		}
		if !strings.Contains(errb, "无内容可回") || !strings.Contains(errb, "只记了 sha") {
			t.Errorf("⑤ 要说明「只记了 sha、没存内容」：%q", errb)
		}
		if got, _ := os.ReadFile(filepath.Join(repo, rel)); string(got) != rbAfter {
			t.Errorf("⑤ 拒执 ⇒ **绝不拿空件覆盖**：%q", got)
		}
	})
	t.Run("fs_file_written 行 · 写面本就不落退点件", func(t *testing.T) {
		repo, state, rel := rbFixture(t, rbBefore, rbAfter)
		rbAppendAudit(t, state, rbAuditLine(t, map[string]any{
			"at": "2026-11-05T02:10:00+08:00", "event": "fs_file_written", "fs_cmd": "fs write",
			"fs_path": rel, "fs_before_sha256": sha256hex([]byte(rbBefore)),
			"fs_after_sha256": sha256hex([]byte(rbAfter)), "fs_bytes": len(rbAfter),
			"fs_existed": true, "by": "subagent:egg-1", "session": rbSession,
		}))

		rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
		if rc != 2 {
			t.Fatalf("⑤ fs 写面行无内容 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
		}
		if !strings.Contains(errb, "无内容可回") {
			t.Errorf("⑤ 要点名「无内容可回」：%q", errb)
		}
		if got, _ := os.ReadFile(filepath.Join(repo, rel)); string(got) != rbAfter {
			t.Errorf("⑤ 拒执 ⇒ 件一个字不动：%q", got)
		}
	})
}

// ⑥ 一步一档：两笔写 ⇒ 退一次只回到第二笔的写前态（✗ 不跳级、不递归）。
func TestDevRollback_OneStepOnly(t *testing.T) {
	const a, b, c = "package main\n\n// 第一版\n", "package main\n\n// 第二版\n", "package main\n\n// 第三版\n"
	repo, state, rel := rbFixture(t, a, c)
	mustWrite(t, rbArchivePath(state, rel), b) // 第二笔写的退点件（= 它写前那一版）
	rbAppendAudit(t, state,
		rbAuditLine(t, rbEditRow(rel, a, b, rbSession)),
		rbAuditLine(t, rbEditRow(rel, b, c, rbSession)),
	)

	rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 0 {
		t.Fatalf("⑥ 退一步 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	got, _ := os.ReadFile(filepath.Join(repo, rel))
	if string(got) != b {
		t.Errorf("⑥ 一步一档：回到第二笔的写前态（b），✗ 不跳到 a：got=%q", got)
	}
}

// ⑦ 新件档：改前不在盘 ⇒ 2 拒执（回退 = 删件，本门不做）。
func TestDevRollback_NewFileRefuses(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	row := rbEditRow(rel, "", rbAfter, rbSession)
	row["note"] = "新建件（写前不存在）"
	row["before_bytes"] = 0
	rbAppendAudit(t, state, rbAuditLine(t, row))

	rc, _, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes")
	if rc != 2 {
		t.Fatalf("⑦ 新件 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "新件") || !strings.Contains(errb, "删件") {
		t.Errorf("⑦ 要点名「新件 ⇒ 回退 = 删件、本门不做」：%q", errb)
	}
	if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
		t.Errorf("⑦ 拒执 ⇒ 件还在（✗ 不许偷偷删）：%v", err)
	}
}

// ⑧ 干跑零副作用。
func TestDevRollback_DryRunZeroSideEffects(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore)
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))

	rc, out, _ := runDevRollback(t, repo, state, rel, "--session", rbSession, "--dry-run")
	if rc != 0 {
		t.Fatalf("⑧ 干跑 ⇒ 退 0，得到 %d", rc)
	}
	if !strings.Contains(out, "计划件") {
		t.Errorf("⑧ 干跑要出计划件：%q", out)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, rel)); string(got) != rbAfter {
		t.Errorf("⑧ 干跑 ⇒ 件不变：%q", got)
	}
	if n := len(rbAuditRows(t, state)); n != 1 {
		t.Errorf("⑧ 干跑 ⇒ 不落审计（要 1 行），得到 %d", n)
	}
}

// ⑨ 判不出 session ⇒ 2 点名（不猜「大概是我」）。
func TestDevRollback_SessionAbsentRefuses(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore)
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))

	rc, _, errb := runDevRollback(t, repo, state, rel, "--yes")
	if rc != 2 {
		t.Fatalf("⑨ 无 session ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "判不出 session") || !strings.Contains(errb, "--session") {
		t.Errorf("⑨ 要点名「判不出 session」并给下一步：%q", errb)
	}
}

// ⑩ 闭集：未知字段 ⇒ 2（`--json` 名字表只有本门那几格）。
func TestDevRollback_JSONFields(t *testing.T) {
	repo, state, rel := rbFixture(t, rbBefore, rbAfter)
	mustWrite(t, rbArchivePath(state, rel), rbBefore)
	rbAppendAudit(t, state, rbAuditLine(t, rbEditRow(rel, rbBefore, rbAfter, rbSession)))

	rc, out, errb := runDevRollback(t, repo, state, rel, "--session", rbSession, "--yes",
		"--json", "file,result,before_sha256,after_sha256")
	if rc != 0 {
		t.Fatalf("⑩ 机器面 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	var env struct {
		Items []map[string]any `json:"items"`
	}
	// 族内口径：人面几行先出、机器面包封在**末行**（与 `fs write` / `dev edit` 同一套）。
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &env); err != nil {
		t.Fatalf("⑩ 末行不是 JSON 包封：%v · %q", err, out)
	}
	if len(env.Items) != 1 || env.Items[0]["result"] != "rolled_back" {
		t.Errorf("⑩ 机器面要见到 result=rolled_back：%v", env.Items)
	}
	if env.Items[0]["after_sha256"] != sha256hex([]byte(rbBefore))[:16] {
		t.Errorf("⑩ after_sha256 要是退回来的那一版（16 位短 sha）：%v", env.Items[0]["after_sha256"])
	}
}
