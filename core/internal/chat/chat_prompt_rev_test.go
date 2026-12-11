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

	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "旧冻结键升级")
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
	se2, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "旧无工具键升级")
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

// TestPromptFreezeVersion — 装配版本（chatPromptVersion）必须进冻结键，且旧键自动作废重建（2026-11-07）。
//
// 治的盲区：只改「提示装配形态」（本批 = 记忆块围栏 + 系统注）而不动正文常量 ⇒
// 老会话继续复用旧冻结提示，围栏永远进不去 —— 与 PromptRev 治的是同一个病，只是那一段不落在正文上。
func TestPromptFreezeVersion(t *testing.T) {
	if strings.TrimSpace(chatPromptVersion) == "" {
		t.Fatal("chatPromptVersion 不能为空——装配形态改了必须能推动冻结键变")
	}
	// ① 版本进键
	k := promptFreezeKey("ornith-1.5-35b", "xml_function")
	if !strings.Contains(k, chatPromptVersion) {
		t.Fatalf("冻结键应含装配版本 %q，实测 %q", chatPromptVersion, k)
	}
	if !strings.Contains(k, PromptRev) {
		t.Fatalf("冻结键应同时含正文版本 %q，实测 %q", PromptRev, k)
	}
	// ② 版本变 ⇒ 键变（纯函数形态，可直接喂两个版本）
	a := promptFreezeKeyWith("m", "xml_function", "20261107a")
	b := promptFreezeKeyWith("m", "xml_function", "20261107b")
	if a == b {
		t.Fatalf("装配版本变了而冻结键没变（%q）⇒ 老会话永远拿旧提示", a)
	}
	if k != promptFreezeKeyWith("ornith-1.5-35b", "xml_function", chatPromptVersion) {
		t.Fatal("promptFreezeKey 与 promptFreezeKeyWith(当前版本) 不一致")
	}

	// ③ 端到端：上一版键（有 rev、无 promptver —— 正是本批之前落库的形态）必须被重建覆盖
	acIsolateMemory(t)
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "装配版本升级")
	if err != nil {
		t.Fatal(err)
	}
	fmtTag := ToolFormatForMachine(se.Machine)
	oldKey := se.Model + "|" + fmtTag + "|" + PromptRev // 上一版：model|format|rev
	if err := st.saveFrozenPrompt(se.ID, "旧提示（记忆块无围栏）", oldKey); err != nil {
		t.Fatal(err)
	}
	got := st.SessionSystemPrompt(se.ID, "【基础指令】", se.Model, st.GetToolRuntime(se.ID))
	if got == "旧提示（记忆块无围栏）" {
		t.Fatalf("上一版冻结键仍被复用（键=%q）⇒ 围栏进不了老会话", oldKey)
	}
	if _, key, frozen := st.FrozenPromptInfo(se.ID); !frozen || key != promptFreezeKey(se.Model, fmtTag) {
		t.Fatalf("重建后应冻结在新键 %q，实测 frozen=%v key=%q", promptFreezeKey(se.Model, fmtTag), frozen, key)
	}
	// ④ 新键之下第二轮必须原样复用（会话内字节稳定不许被版本机制破坏）
	if again := st.SessionSystemPrompt(se.ID, "【基础指令】", se.Model, st.GetToolRuntime(se.ID)); again != got {
		t.Fatal("新键下第二轮提示变了（会话内必须字节稳定）")
	}
	t.Logf("✓ 键口径 model|format|rev|promptver；旧键 %q → 新键 %q", oldKey, promptFreezeKey(se.Model, fmtTag))
}
