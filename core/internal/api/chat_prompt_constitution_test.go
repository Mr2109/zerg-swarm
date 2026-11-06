// chat_prompt_constitution_test.go — 工作流宪法注入的回归牙（2026-11-06）
//
// 三格：
//
//	① 新会话首轮提示里必须**逐字**含宪法段（断关键字，不靠人眼）；
//	② 老会话（旧冻结键 model|fmt，无 rev）升级后必须重建（否则「改了等于没改」）；
//	③ 除宪法这一段外，基础正文逐字未动（sha256 钉住改动前的字节）。
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// chatPromptBodySHA256 — 改动前 chatSystemPrompt 的 sha256（HEAD cc20d025b，去掉闭引号前的换行后取）。
// 它只证明一件事：chatPromptBody 与改动前逐字相同 ⇒ 本次 diff 只多出宪法那一段。
const chatPromptBodySHA256 = "53da830cb4d51dc367d47f6e836bdc15df475af73903c530d0d365ce193cc23a"

// ①+③：新会话提示含宪法；宪法段 ≤15 行且只出现一次；基础正文逐字未动。
func TestChatSystemPromptInjectsWorkflowConstitution(t *testing.T) {
	sum := sha256.Sum256([]byte(chatPromptBody))
	if got := hex.EncodeToString(sum[:]); got != chatPromptBodySHA256 {
		t.Fatalf("基础正文被改了（sha256 %s ≠ 改前 %s）——本次 diff 只许多出宪法段", got, chatPromptBodySHA256)
	}
	if chatSystemPrompt != chatPromptBody+"\n"+chatWorkflowConstitution {
		t.Fatalf("chatSystemPrompt 装配式变了：必须 = 基础正文 + 空行 + 宪法段")
	}
	if n := strings.Count(chatSystemPrompt, "# 工作流宪法"); n != 1 {
		t.Fatalf("宪法段出现 %d 次（应恰为 1）", n)
	}

	// 断关键字：协议要件一个都不能少（plan.json 四键 / 两档写面 / 两命令上限 / 证据三件套 / 三条建议 / 先读命令面）
	for _, kw := range []string{
		"# 工作流宪法",
		"只读勘察",
		"plan.json", "step", "cmd", "effect", "expect_rc",
		"--dry-run", "--yes",
		"一单一事", "≤2 条命令", "需拆单",
		"rc", "reading", "找不到就明说找不到", "编造",
		"3 条「参与者建议」", "≤40 字",
		"zerg code show", "zerg code find", "--limit",
	} {
		if !strings.Contains(chatWorkflowConstitution, kw) {
			t.Errorf("宪法段缺关键字 %q", kw)
		}
	}

	sec := chatWorkflowConstitution
	if i := strings.Index(chatSystemPrompt, sec); i < 0 || i+len(sec) != len(chatSystemPrompt) {
		t.Fatalf("宪法段必须整段落在提示末尾（找到位置 %d）", i)
	}
	var lines int
	for _, ln := range strings.Split(strings.TrimRight(sec, "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines++
		}
	}
	if lines > 15 {
		t.Fatalf("宪法段 %d 行（上限 15）", lines)
	}
	t.Logf("【宪法段全文 · %d 行】\n%s", lines, sec)
}

// ②：真建一条新会话，走生产路径（SessionSystemPrompt）取首轮提示——片段必须含宪法。
func TestNewSessionFirstTurnPromptHasConstitution(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败：%v", err)
	}
	t.Cleanup(func() { st.Close() })

	se, err := st.CreateSession("example-35b-v2", "desktop", "", "宪法注入验收")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}
	got := st.SessionSystemPrompt(se.ID, chatSystemPromptResolved(), se.Model, st.GetToolRuntime(se.ID))
	if !strings.Contains(got, chatWorkflowConstitution) {
		t.Fatalf("新会话首轮提示不含宪法段（len=%d）", len(got))
	}

	// 冻结键必须带 rev（第二格：键含 PromptRev ⇒ 老键被换掉）
	_, key, frozen := st.FrozenPromptInfo(se.ID)
	if !frozen || !strings.Contains(key, "|"+chat.PromptRev) {
		t.Fatalf("冻结键未并入 rev：frozen=%v key=%q（期望含 |%s）", frozen, key, chat.PromptRev)
	}

	// 真提示词片段（取自**实际返回的那串字节**；工作目录脱敏成 <repo-root>）
	sec := got[strings.Index(got, "# 工作流宪法"):]
	if r := statepath.WorkspaceRoot(); r != "" {
		sec = strings.ReplaceAll(sec, r, "<repo-root>")
	}
	t.Logf("【新会话首轮真提示词 · 宪法段 · 冻结键=%s】\n%s", key, sec)
}
