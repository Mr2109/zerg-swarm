// family_fs_subagent_chain_test.go —— `GAP-20261105-02` 的**端到端判据链**。
//
// 与 `family_fs_subagent_gate_test.go` 的分工（两件都要，缺一不成链）：
// 那一件走 `RunForTest` **进程内**调用 ⇒ 落在「测试进程豁免」那一格里，
// 它能证明「子代理档放行 + 审计格齐」，但**证不了**链头「bash 下直写被拒」
// —— 进程内根本没有 bash 父进程。本件补的正是这一格，三段串成一条链：
//
// ① bash（/bin/sh）父进程直写 ⇒ rc=2 · 报话点名父进程 · 件一字节不动 · 审计零行；
// ② 同一发只加 `--by subagent:<id>`、不注入 session ⇒ rc=2 · 点名 ZERG_SUBAGENT_SESSION · 仍零行（证明「有前缀就自动升级」这种静默放宽不存在）；
// ③ 注入 session ＋ `--by subagent:<id>` ⇒ rc=0 · 件真改 · 审计**恰好一行**且 actor/session/双 sha 可对账。
//
// 判据全部跑**真二进制**（本包 `go build .` 现编；✗ 不用 bin/zerg —— 那是上一版制品）
// ＋ 临时仓 / 临时状态目录（✗ 不碰真仓 · ✗ 不碰真账）。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// 被测二进制：本包的 `go build .`（一次，全格共用）。
var (
	fscBinOnce sync.Once
	fscBinPath string
	fscBinErr  error
)

func fscBinary(t *testing.T) string {
	t.Helper()
	fscBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "zerg-fschain-")
		if err != nil {
			fscBinErr = err
			return
		}
		fscBinPath = filepath.Join(dir, "zerg")
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", fscBinPath, ".")
		var eb strings.Builder
		cmd.Stderr = &eb
		if err := cmd.Run(); err != nil {
			fscBinErr = fmt.Errorf("%w · %s", err, eb.String())
		}
	})
	if fscBinErr != nil {
		t.Fatalf("构建被测二进制失败（go build .）：%v", fscBinErr)
	}
	return fscBinPath
}

// fscCleanEnv —— 从父环境剥掉所有会**替判据说话**的旋钮，再钉本链自己的四枚。
//
// 为什么必须剥：`ZERG_WRITE_ALLOW=1` 一留下，① 就变成假绿（那不是本链要证的路）；
// `ZERG_GATE_LOCK_DIR` 若指向一个正有锁的目录，三段全被「本窗口只读」拦掉。
func fscCleanEnv(extra ...string) []string {
	drop := map[string]bool{
		"ZERG_WRITE_ALLOW":          true,
		"ZERG_SUBAGENT_SESSION":     true,
		"ZERG_CHAT_SESSION":         true,
		"ZERG_GATE_LOCK_DIR":        true,
		"ZERG_EDIT_AUDIT":           true,
		"ZERG_FS_WRITE_EXTRA_ROOTS": true,
		"ZERG_FS_EXTRA_ROOTS":       true,
	}
	out := make([]string, 0, len(os.Environ())+len(extra))
	for _, kv := range os.Environ() {
		k := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			k = kv[:i]
		}
		if drop[k] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

// fscSh —— 经 `/bin/sh` 跑一枚命令（父进程 = /bin/sh，正是子代理在 bash 下直写的那一态）。
//
// ★ 脚本尾部那条 `exit $?` 不是装饰：sh 会把 `-c` 里的**唯一**命令 exec 掉（自己变成它），
// 那样父进程就成了发起方而不是 sh ⇒ 本链测的就不是 bash 那一格了。
func fscSh(t *testing.T, bin string, env []string, args ...string) (int, string, string) {
	t.Helper()
	shArgs := append([]string{"-c", `"$0" "$@"; exit $?`, bin}, args...)
	cmd := exec.Command("/bin/sh", shArgs...)
	cmd.Env = env
	var ob, eb strings.Builder
	cmd.Stdout = &ob
	cmd.Stderr = &eb
	err := cmd.Run()
	rc := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("跑不起 /bin/sh %q：%v", args, err)
		}
		rc = ee.ExitCode()
	}
	return rc, ob.String(), eb.String()
}

// fscWriteFile —— 铺一件（父目录不在就建）。
func fscWriteFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建父目录失败：%v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("铺件失败：%v", err)
	}
}

// fscAuditRows —— 读 `<状态目录>/edit_audit.jsonl`（无件 ⇒ nil ＝ 零行）。
func fscAuditRows(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "edit_audit.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读审计件失败：%v", err)
	}
	if strings.TrimSpace(string(b)) == "" {
		return nil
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

// fscSHA —— 审计行里的两格 sha 是**全量**（不是人面那 16 位缩写）。
func fscSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestFSWrite_SubagentChainFromBash —— 链头拒执 → 缺凭证拒执 → 正门放行 + 审计留痕。
func TestFSWrite_SubagentChainFromBash(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("没有 /bin/sh ⇒ 跑不出「bash 父进程」这一档")
	}
	bin := fscBinary(t)
	repo, state, lockDir := t.TempDir(), t.TempDir(), t.TempDir()
	rel := filepath.Join("core", "chain-probe.go")
	abs := filepath.Join(repo, rel)
	const before = "package core\n// 旧\n"
	const after = "package core\n// 新（子代理正门）\n"
	fscWriteFile(t, abs, before)

	base := fscCleanEnv(
		"ZERG_REPO="+repo,
		"ZERG_STATE_DIR="+state,
		"ZERG_GATE_LOCK_DIR="+lockDir, // 空目录 ⇒ 确认「门在跑」那一格不干扰本链
		"ZERG_HOST=testhost",
	)

	// ① bash 直写：父进程不是 zerg-core ⇒ 拒执 rc=2，件一字节不动，审计零行。
	rc, out, errb := fscSh(t, bin, base, "fs", "write", rel, "--content", after, "--yes")
	if rc != 2 {
		t.Fatalf("bash 直写 ⇒ rc=2：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "当前父进程") {
		t.Errorf("拒执文案要点名父进程（人面才看得懂为什么被拒）：%q", errb)
	}
	if strings.Contains(errb, "zerg-core") {
		t.Errorf("父进程不该是 zerg-core（否则 ① 测的不是 bash 那一格）：%q", errb)
	}
	if got, err := os.ReadFile(abs); err != nil || string(got) != before {
		t.Fatalf("被拒的写不许动件：err=%v got=%q", err, string(got))
	}
	if rows := fscAuditRows(t, state); len(rows) != 0 {
		t.Fatalf("被拒的写不许留审计行：%v", rows)
	}

	// ② 只加 `--by subagent:<id>`、不注入 session ⇒ 仍拒，且**点名**那一枚变量（零副作用）。
	rc, out, errb = fscSh(t, bin, base, "fs", "write", rel,
		"--content", after, "--by", "subagent:chain-06", "--yes")
	if rc != 2 {
		t.Fatalf("缺 session ⇒ rc=2：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "ZERG_SUBAGENT_SESSION") {
		t.Errorf("拒执文案必须点名 ZERG_SUBAGENT_SESSION：%q", errb)
	}
	if got, _ := os.ReadFile(abs); string(got) != before {
		t.Fatalf("② 被拒的写不许动件：%q", string(got))
	}
	if rows := fscAuditRows(t, state); len(rows) != 0 {
		t.Fatalf("② 被拒的写不许留审计行：%v", rows)
	}

	// ③ 注入 session ⇒ 正门放行：件真改 + 审计恰好一行且可对账。
	env := append(append([]string{}, base...), "ZERG_SUBAGENT_SESSION=sess-gap-20261105-02-chain")
	rc, out, errb = fscSh(t, bin, env, "fs", "write", rel,
		"--content", after, "--by", "subagent:chain-06", "--yes")
	if rc != 0 {
		t.Fatalf("正门写 ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if got, err := os.ReadFile(abs); err != nil || string(got) != after {
		t.Fatalf("件内容不对：err=%v got=%q", err, string(got))
	}
	for _, want := range []string{"子代理正门", "actor=chain-06", "session=sess-gap-20261105-02-chain"} {
		if !strings.Contains(errb, want) {
			t.Errorf("stderr 缺 %q（人面与审计要同源）：%q", want, errb)
		}
	}

	rows := fscAuditRows(t, state)
	if len(rows) != 1 {
		t.Fatalf("应有且只有 1 条审计行（① ② 都不许留痕），实得 %d：%v", len(rows), rows)
	}
	r := rows[0]
	if r["event"] != "fs_file_written" {
		t.Errorf("事件名必须是既有 fs_file_written（不新造格式）：%v", r["event"])
	}
	if r["fs_path"] != rel {
		t.Errorf("fs_path 应是仓内相对路径 %q：%v", rel, r["fs_path"])
	}
	if r["actor"] != "chain-06" {
		t.Errorf("actor 应是 `--by subagent:` 的 id 段：%v", r["actor"])
	}
	if r["session"] != "sess-gap-20261105-02-chain" {
		t.Errorf("session 应取 ZERG_SUBAGENT_SESSION：%v", r["session"])
	}
	if r["by"] != "subagent:chain-06" {
		t.Errorf("by 应原样留住：%v", r["by"])
	}
	if r["fs_before_sha256"] != fscSHA(before) {
		t.Errorf("before sha 不对：%v ≠ %s", r["fs_before_sha256"], fscSHA(before))
	}
	if r["fs_after_sha256"] != fscSHA(after) {
		t.Errorf("after sha 不对：%v ≠ %s", r["fs_after_sha256"], fscSHA(after))
	}
	if r["fs_bytes"] != float64(len(after)) {
		t.Errorf("fs_bytes 不对：%v ≠ %d", r["fs_bytes"], len(after))
	}
}
