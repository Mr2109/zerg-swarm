package agent

import (
	"strings"
	"testing"
)

// 判据（GAP-20261123-02/03）：只读会话里 `zerg` 工具按**子命令**放行 ——
//
//	· 读的子命令（web search / code show / task show / gap ls …）必须放行，否则只读档退化成全拒；
//	· 写的子命令（fs write / task submit / dev edit / egg pack …）必须拒；
//	· 带 shell 元字符的一律拒（防 `web search x; rm -rf /` 这类拼接）。
func TestZergCommandReadOnlyGate(t *testing.T) {
	allow := []string{
		"zerg web search hermes agent",
		"zerg web fetch https://example.com",
		"zerg web engines --categories",
		"zerg code show core/internal/agent/exec.go",
		// ★ 2026-12-12（实测：这一形态曾被拒）：行号后缀不许让只读判据失效。
		"zerg code show core/internal/agent/exec.go:1619",
		"zerg code find agentReadOnlyTools",
		"zerg task show task-1",
		"zerg task ls --limit 5",
		"zerg gap ls --all --grep 只读",
		"zerg status",
		"zerg help chat",
		"zerg --json id status",      // 全局旗标在前
		"zerg web search x --page 2", // 旗标带值
		// ★ 2026-11-26（缺口 23-02 实证）：判据面本身是纯读 —— 取证路要能在只读会话里跑门。
		"zerg gate check check-flag-registry-parity",
		"zerg gap show GAP-20261126-09",
		"zerg chat turns",
		"zerg chat resumes",
		// ★ 2026-12-12（B2）：lane 在独立工作树里要能读 git 面，而对话工具面无 bash ⇒ repo 族。
		"zerg repo status",
		"zerg repo log --oneline=false --max-lines 5",
		"zerg repo diff --stat",
		"zerg repo diff --file core/cmd/zerg/family_chat.go",
		"zerg repo doctor",
		"zerg repo objects",
		"zerg repo uncommitted",
	}
	for _, c := range allow {
		if !zergCommandIsReadOnly(c) {
			t.Errorf("应放行却拒了: %q", c)
		}
	}
	deny := []string{
		"",
		"zerg fs write /tmp/x --content hi",
		"zerg task submit --slice-id s --yes",
		"zerg dev edit --file x --yes",
		"zerg egg pack /a /b",
		"zerg web search x; rm -rf /tmp/y",
		"zerg web search x | tee /tmp/y",
		"zerg web search $(cat /etc/passwd)",
		"zerg web search x && zerg fs write /tmp/z --content hi",
		"zerg chat send --session s 'hi'", // send 会推断理、不在放行集
		// 同族但**非只读**的仍然拒：门禁里只有 check 是纯读。
		"zerg gate seal --yes",
		"zerg gap close GAP-1 --yes",
		// ★ 2026-12-12（只读档落盘洞）：读动作 + `--out` ⇒ 能写盘 ⇒ 必须拒。
		"zerg code show core/internal/agent/exec.go --out /tmp/y",
		"zerg code show core/internal/agent/exec.go --json-out=/tmp/y",
		// ★ 2026-12-12（B2）：同族的**写面**动作必须继续拒。
		"zerg repo commit --message x --only a.go",
		"zerg repo restore abc123 --yes",
		"zerg repo status --out /tmp/y",
	}
	for _, c := range deny {
		if zergCommandIsReadOnly(c) {
			t.Errorf("应拒却放行了: %q", c)
		}
	}
}

// 负控：只读档放行集里绝不许出现写工具名。
func TestAgentReadOnlyToolsHaveNoWriteTool(t *testing.T) {
	for _, w := range []string{"fs_write", "fs_patch", "write_file", "patch_file", "write", "edit", "apply_patch", "bash", "spawn_agent", "zerg"} {
		if agentReadOnlyTool(w) {
			t.Errorf("写/危险工具 %q 出现在只读放行集里", w)
		}
	}
	for _, r := range []string{"fs_read", "doc_search", "read", "grep", "web_search"} {
		if !agentReadOnlyTool(r) {
			t.Errorf("读工具 %q 不在只读放行集里（会让只读档退化成全拒）", r)
		}
	}
}

// 判据：只读会话里 `web fetch` 必须被限长（否则一篇大网页就吃掉整个上下文）。
func TestCapReadOnlyWebFetch(t *testing.T) {
	got, changed := capReadOnlyWebFetch("zerg web fetch https://example.com/doc")
	if !changed || !strings.Contains(got, "--max-bytes 20000") {
		t.Fatalf("缺 --max-bytes 时应补上限，得到 %q changed=%v", got, changed)
	}
	if _, changed := capReadOnlyWebFetch("zerg web fetch https://x --max-bytes 5000"); changed {
		t.Fatal("已有 --max-bytes 时不该再补")
	}
	if _, changed := capReadOnlyWebFetch("zerg web search q"); changed {
		t.Fatal("web search 不该被这条规则改")
	}
}
