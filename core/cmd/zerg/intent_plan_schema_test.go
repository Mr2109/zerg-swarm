// intent_plan_schema_test.go —— 中枢 T2 · 指挥件地基：新动作 / 新字段 / 指挥件校验。
//
// 覆盖开工单 T2 的两条判据机检：
//
// \t① 意图件真源（intent-plan.json）的四新动作（task.submit / chat.turn / memory.write /
// \t   skill.update）都在动作闭集；risk 闭集 == [low, high]；fields 含 risk / budget。
// \t② 指挥件缺 why 或缺 evidence ⇒ ValidateCommandTicket 把它拒掉。
//
// 外部测试包 `package main_test`（与 fusion_test.go 同口径）。
package main_test

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/contract"
)

// TestIntentPlanSchema —— 意图件真源：四新动作 + risk/budget 两字段 + risk 闭集。
func TestIntentPlanSchema(t *testing.T) {
	ip, err := contract.IntentPlan()
	if err != nil {
		t.Fatalf("意图件真源读不出来：%v", err)
	}

	// 四新动作都得在动作闭集里（保留原有五条，追加这四条）。
	newActions := []string{"task.submit", "chat.turn", "memory.write", "skill.update"}
	for _, a := range newActions {
		if !contract.Has(ip.Actions, a) {
			t.Errorf("新动作 %q 不在动作闭集里（actions）", a)
		}
	}
	// 四条都得在 field_ids 里有编号（F8 / F9）。
	if id, ok := contract.FieldIDOf("risk"); !ok || id != "F8" {
		t.Errorf("risk 字段编号应为 F8，实测 %q ok=%v", id, ok)
	}
	if id, ok := contract.FieldIDOf("budget"); !ok || id != "F9" {
		t.Errorf("budget 字段编号应为 F9，实测 %q ok=%v", id, ok)
	}
	// risk / budget 都得在 fields 里。
	for _, f := range []string{"risk", "budget"} {
		if !contract.Has(ip.Fields, f) {
			t.Errorf("字段 %s 不在 fields 里", f)
		}
	}
	// risk 闭集 == ["low", "high"]（顺序不改）。
	want := []string{"low", "high"}
	if len(ip.Risks) != len(want) {
		t.Errorf("risk 闭集应恰好 2 条，实测 %v", ip.Risks)
	} else {
		for i, v := range want {
			if ip.Risks[i] != v {
				t.Errorf("risk 闭集第 %d 项应为 %q，实测 %q", i, v, ip.Risks[i])
			}
		}
	}
}

// TestCommandTicketNeedsWhyEvidence —— 指挥件缺 why 或缺 evidence ⇒ 被拒。
func TestCommandTicketNeedsWhyEvidence(t *testing.T) {
	// 全在 ⇒ 不报错。
	if err := contract.ValidateCommandTicket(contract.CommandTicket{
		Action:   "task.submit",
		Why:      "要改某件、理由一句话",
		Evidence: "实测 / 命令 / 数字",
	}); err != nil {
		t.Errorf("why + evidence 都在时不应被拒：%v", err)
	}

	// 缺 why ⇒ 被拒。
	if err := contract.ValidateCommandTicket(contract.CommandTicket{
		Action:   "task.submit",
		Why:      "",
		Evidence: "实测 / 命令 / 数字",
	}); err == nil {
		t.Errorf("缺 why 时指挥件应被拒，实测未报错")
	}

	// 缺 evidence ⇒ 被拒。
	if err := contract.ValidateCommandTicket(contract.CommandTicket{
		Action:   "task.submit",
		Why:      "要改某件、理由一句话",
		Evidence: "",
	}); err == nil {
		t.Errorf("缺 evidence 时指挥件应被拒，实测未报错")
	}

	// 全缺 ⇒ 被拒。
	if err := contract.ValidateCommandTicket(contract.CommandTicket{}); err == nil {
		t.Errorf("why + evidence 都缺时指挥件应被拒，实测未报错")
	}
}
