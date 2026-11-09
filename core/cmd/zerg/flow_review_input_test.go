// flow_review_input_test.go —— T6a 喂料件的判据件。
//
// 三条硬线各一格（外加一格负控）：
//
//	① 产物**现算** sha256 并与契约比对（相符 / 不符都要说清）
//	② 回执照抄（done/partial/not_run/running 原样，✗ 推断）
//	③ 父件被改过 ⇒ 现算摘要与声明不一致（✗ 只抄声明）
//	④ 负控：正文里不出现「已通过 / 符合计划」这类**结论性自述**
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func t6Feed(t *testing.T) (planPath string, doc planCheckDoc, raw []byte) {
	t.Helper()
	dir := t.TempDir()
	art := filepath.Join(dir, "out.txt")
	if err := os.WriteFile(art, []byte("hello"), 0o644); err != nil {
		t.Fatalf("落产物失败：%v", err)
	}
	good := planSHA256Of([]byte("hello"))
	planPath = filepath.Join(dir, "plan.r2.json")
	body := `{"plan_id":"PLAN-t6a0001","revision":"r2","steps":[
	  {"id":"S1","step":1,"cmd":"zerg version","effect":"read","expect_rc":0,"why":"一"},
	  {"id":"S2","step":2,"cmd":"zerg version","effect":"read","expect_rc":0,"needs":[1],
	   "outputs":{"产物":{"path":"` + art + `","expect_sha256":"` + good + `"},
	              "坏产物":{"path":"` + art + `","expect_sha256":"` + strings.Repeat("f", 64) + `"}},
	   "why":"二"}]}`
	if err := os.WriteFile(planPath, []byte(body), 0o644); err != nil {
		t.Fatalf("落计划件失败：%v", err)
	}
	raw = []byte(body)
	var err error
	doc, err = planCheckLoad(raw)
	if err != nil {
		t.Fatalf("计划件读不回来：%v", err)
	}
	return planPath, doc, raw
}

// ① 现算 sha256：相符一处、不符一处，都要逐格写清。
func TestFlowReviewInput_ComputesSHA(t *testing.T) {
	p, doc, raw := t6Feed(t)
	md := flowBuildReviewInput(p, raw, doc, nil, nil)
	if !strings.Contains(md, "✓ 相符") {
		t.Fatalf("相符的产物没标 ✓：\n%s", md)
	}
	if !strings.Contains(md, "✗ 不符") {
		t.Fatalf("不符的产物没标 ✗：\n%s", md)
	}
	if !strings.Contains(md, "hello") && !strings.Contains(md, planSHA256Of([]byte("hello"))) {
		t.Fatalf("正文里看不到现算出来的摘要")
	}
}

// ② 回执照抄：四段原样，含 running 的「崩在飞」。
func TestFlowReviewInput_CopiesReceipt(t *testing.T) {
	p, doc, raw := t6Feed(t)
	r := &planReceipt{
		PlanID:  "PLAN-t6a0001",
		Total:   3,
		Done:    []planReceiptStep{{ID: "S1"}},
		Partial: []planReceiptStep{{ID: "S2", Note: "rc=1 ≠ 期望 0"}},
		NotRun:  []planReceiptStep{{ID: "S3"}},
		Running: &planReceiptRunning{ID: "S3"},
	}
	md := flowBuildReviewInput(p, raw, doc, r, nil)
	for _, want := range []string{"done：S1", "rc=1 ≠ 期望 0", "not_run：S3", "崩在飞"} {
		if !strings.Contains(md, want) {
			t.Fatalf("回执段缺 %q：\n%s", want, md)
		}
	}
}

// ③ 父件被改过 ⇒ 现算摘要与声明不一致。
func TestFlowReviewInput_ParentTamperShown(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "parent.json")
	if err := os.WriteFile(parent, []byte(`{"plan_id":"PLAN-x","steps":[]}`), 0o644); err != nil {
		t.Fatalf("落父件失败：%v", err)
	}
	doc := planCheckDoc{
		PlanID: "PLAN-t6a0001", Revision: "r2",
		ParentPlan: parent, ParentDigest: strings.Repeat("a", 64),
		Steps: []planCheckStep{{Cmd: "zerg version"}},
	}
	md := flowBuildReviewInput("x", []byte("{}"), doc, nil, nil)
	if !strings.Contains(md, "✗ 与声明不一致") {
		t.Fatalf("父件被改过却没报不一致：\n%s", md)
	}
}

// ④ 负控：正文不许替审查者下结论。
func TestFlowReviewInput_NoVerdict(t *testing.T) {
	p, doc, raw := t6Feed(t)
	md := flowBuildReviewInput(p, raw, doc, nil, nil)
	for _, banned := range []string{"已通过", "符合计划", "建议批准", "审查结论：通过"} {
		if strings.Contains(md, banned) {
			t.Fatalf("喂料件里出现结论性措辞 %q —— 它会替审查者下判断", banned)
		}
	}
}
