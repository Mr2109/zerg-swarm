package main

// 件形统一 / 摘要口径的常驻回归（L1-T4 收口 · 影子探针的永久版）：
//
//	A. `plan --out` 的产出必须**自带 steps[]** 且直接过 `plan check`（产侧与测试共用 `planStepsOf`）；
//	B. `planDigestOf` 剥批块：老件（无 approval 块）digest **逐字节不变**；
//	C. approval 侧**认 steps[]**：顶层 steps 件形可签可验，且与 `items[0]` 并存时 **steps 优先**。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// planDigestLegacy —— 改前实现逐字复刻（只清 plan_id / plan_digest，批块照算）。
// 只用于断言「老件 digest 不变」；产侧不许调它。
func planDigestLegacy(env planEnvelope) string {
	cp := env
	cp.Items = append([]planDoc(nil), env.Items...)
	if len(cp.Items) > 0 {
		cp.Items[0].PlanDigest = ""
		cp.Items[0].PlanID = ""
	}
	sum := sha256.Sum256(planCanonical(cp))
	return hex.EncodeToString(sum[:])
}

func t4pBaseEnv() planEnvelope {
	return planEnvelope{
		Schema: contractSchema,
		Kind:   "Plan",
		Items: []planDoc{{
			Action:   "model.start",
			Target:   planTarget{Kind: "model", Name: "example-35b-v2"},
			Scope:    planScope{Layer: "node", Host: "test-host"},
			Rollback: planRollback{Ref: "zerg model stop example-35b-v2（退点回指）"},
			PlanID:   "PLAN-0123456789ab",
			Status:   "proposed",
		}},
		Meta:     planEnvelopeMeta{Count: 1, Source: "local（本机 · 零副作用）"},
		Warnings: []string{},
	}
}

// A —— `plan --out` 的件形：steps[] 齐四条硬要求 ⇒ check 0 处判红。
func TestPlanOutStepsPassPlanCheck(t *testing.T) {
	env := t4pBaseEnv()
	d := &env.Items[0]
	d.Steps = planStepsOf("model", "start", d.Target.Name, d.Target.Kind, d.Rollback)
	env.Items[0].PlanDigest = planDigestOf(env)

	doc, err := planCheckLoad(planCanonical(env))
	if err != nil {
		t.Fatalf("plan check 读不回来：%v", err)
	}
	if n := len(doc.Steps); n != 1 {
		t.Fatalf("steps=%d（要恒 1 步 —— 产侧必须自带，✗ 靠 check 读成 0）", n)
	}
	if fs := planCheckFindings(doc, planCommandRoots()); len(fs) != 0 {
		t.Fatalf("`plan --out` 的件过不了 plan check（%d 处）：%v", len(fs), fs)
	}
}

// B —— 老件 digest 不变；批块不进摘要（签/再签同一枚）。
func TestPlanDigestIgnoresApprovalBlock(t *testing.T) {
	env := t4pBaseEnv()
	env.Items[0].PlanDigest = "ff00"
	env.Items[0].PlanID = "PLAN-0123456789ab"

	// 老件：无 steps、无 approval ⇒ 与改前逐字节同口径。
	if got, want := planDigestOf(env), planDigestLegacy(env); got != want {
		t.Fatalf("老件 digest 变了：new=%s legacy=%s", got, want)
	}

	signed := env
	signed.Items = append([]planDoc(nil), env.Items...)
	signed.Items[0].Steps = planStepsOf("model", "start", "example-35b-v2", "model", signed.Items[0].Rollback)
	unsigned := signed
	unsigned.Items[0].Approval = nil
	signed.Items[0].Approval = &planApproval{Status: "approved", By: "human:test"}

	if got, want := planDigestOf(signed), planDigestOf(unsigned); got != want {
		t.Fatalf("批块进了摘要：signed=%s unsigned=%s", got, want)
	}
	if planDigestLegacy(signed) == planDigestOf(signed) {
		t.Fatalf("回归没被这套断言抓住：批块本应改变 legacy 摘要")
	}
	// 再签（批块内容变）摘要不动。
	again := signed
	again.Items = append([]planDoc(nil), signed.Items...)
	again.Items[0].Approval = &planApproval{Status: "approved", By: "human:other", Runs: 1}
	if againDigest := planDigestOf(again); againDigest != planDigestOf(signed) {
		t.Fatalf("再签改变了摘要：%s vs %s", againDigest, planDigestOf(signed))
	}
}

// C —— 顶层 steps[] 件形：可签可验；与 items[0] 并存时 steps 优先。
func TestApprovalVerifiesStepsShapedPlan(t *testing.T) {
	approvalSetup(t)

	d := t4pBaseEnv().Items[0]
	d.Steps = planStepsOf("model", "start", d.Target.Name, d.Target.Kind, d.Rollback)
	d.Approval = &planApproval{Status: "none"}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "flat-plan.json")
	if err := os.WriteFile(p, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := planCheckLoad(raw); err != nil {
		t.Fatalf("顶层 steps[] 件形 plan check 读不回来：%v", err)
	}
	sig, err := approvalSignPlan(p, "human:test")
	if err != nil {
		t.Fatalf("签顶层 steps[] 件：%v", err)
	}
	if err := approvalVerifyPlan(p, sig); err != nil {
		t.Fatalf("验顶层 steps[] 件：%v", err)
	}

	// 并存：顶层 plan_id/steps 与 items[0] 各说各话 ⇒ 取顶层（check 的口径）。
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["items"], _ = json.Marshal([]map[string]any{{"plan_id": "PLAN-BOGUS000000", "steps": []planStep{}}})
	both, _ := json.Marshal(m)
	env, flat, err := approvalDocOfRaw(both)
	if err != nil {
		t.Fatalf("两形并存读不出来：%v", err)
	}
	if !flat || env.Items[0].PlanID != "PLAN-0123456789ab" {
		t.Fatalf("items[0] 抢在了 steps[] 前面：flat=%v plan_id=%s", flat, env.Items[0].PlanID)
	}
}
