// chat_prompt_rev_test.go — 冻结键并入提示正文版本（PromptRev）的回归牙（2026-11-06）
//
// 治的盲区：老会话的冻结提示只按 `model|format` 复用 ⇒ 只改提示正文（工作流宪法）不升版时，
// 老会话永远拿旧提示 ——「改了等于没改」。本测试钉住：旧键（无 rev）升级后必须重建并换键。
package chat

import (
	"strings"
	"testing"
)

func TestPromptFreezeKeyRebuildsLegacySessions(t *testing.T) {
	if strings.TrimSpace(PromptRev) == "" {
		t.Fatal("PromptRev 不能为空——冻结键靠它分辨提示正文版本")
	}
	st := newTestStore(t)

	se, err := st.CreateSession("example-35b-v2", "desktop", "", "旧冻结键升级")
	if err != nil {
		t.Fatal(err)
	}
	// 老版本落库的键：model|fmt（无 rev）
	legacy := se.Model + "|" + ToolFormatForMachine(se.Machine)
	if err := st.saveFrozenPrompt(se.ID, "旧提示（无工作流宪法）", legacy); err != nil {
		t.Fatal(err)
	}
	rt := st.GetToolRuntime(se.ID)
	got := st.SessionSystemPrompt(se.ID, "【基础指令】", se.Model, rt)
	if got == "旧提示（无工作流宪法）" {
		t.Fatalf("老冻结键仍被复用（键=%q）⇒ 升级后没重建，提示改了等于没改", legacy)
	}
	if !strings.Contains(got, "【基础指令】") {
		t.Fatalf("重建后的提示不是按本次 base 构建的：%q", got[:min(80, len(got))])
	}
	_, key, frozen := st.FrozenPromptInfo(se.ID)
	wantKey := promptFreezeKey(se.Model, ToolFormatForMachine(se.Machine))
	if !frozen || key != wantKey {
		t.Fatalf("重建后冻结键应为 %q（含 rev），实测 frozen=%v key=%q", wantKey, frozen, key)
	}
	// 新键之下：同会话第二轮必须原样复用（会话内字节稳定）
	if again := st.SessionSystemPrompt(se.ID, "【基础指令】", se.Model, rt); again != got {
		t.Fatal("新键下第二轮提示变了（会话内必须字节稳定）")
	}

	// 无工具面同一条口径：老键是纯 model（无 rev）⇒ 必须重建
	se2, err := st.CreateSession("example-35b-v2", "desktop", "", "旧无工具键升级")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.saveFrozenPrompt(se2.ID, "旧无工具提示", se2.Model); err != nil {
		t.Fatal(err)
	}
	got2 := st.SessionSystemPromptNoTools(se2.ID, "【基础指令】", se2.Model)
	if got2 == "旧无工具提示" {
		t.Fatalf("无工具面的老键仍被复用（键=%q）", se2.Model)
	}
	if _, k2, _ := st.FrozenPromptInfo(se2.ID); k2 != promptFreezeKey(se2.Model, "") {
		t.Fatalf("无工具面冻结键应为 %q，实测 %q", promptFreezeKey(se2.Model, ""), k2)
	}

	t.Logf("✓ 旧键 %q → 新键 %q（PromptRev=%s）", legacy, wantKey, PromptRev)
}
