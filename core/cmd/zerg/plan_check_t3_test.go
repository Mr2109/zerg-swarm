// plan_check_t3_test.go —— T3「步字段扩表 + 机检十七条」的判据件（2026-11-09）。
//
// 每条新规则都是**正控 + 负控**成对：正控证明它抓得到，负控证明它不乱咬。
//
//	⑭ 判据不许恒真（含逻辑恒真 test 1 = 1 / [ 1 = 1 ] / printf ok）
//	⑮ 声明了产物就必须有引用它的判据
//	⑯ needs 只指向更小的步号（✗ 自指 / ✗ 成环）
//	⑰ kind ∈ 闭集（V1 只收 cli）
package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// t3Doc —— 拼一份最简意图件（步都用已登记的 `zerg` 命令，免得 ③ 混进来）。
func t3Doc(t *testing.T, steps ...planCheckStep) planCheckDoc {
	t.Helper()
	for i := range steps {
		n := i + 1
		steps[i].Step = &n
		if steps[i].Cmd == "" {
			steps[i].Cmd = "zerg version"
		}
	}
	return planCheckDoc{PlanID: "PLAN-t3check0001", Steps: steps}
}

// t3Hits —— 取某一号的判词条数。
func t3Hits(doc planCheckDoc, rule int) int {
	n := 0
	for _, f := range planCheckFindings(doc, planCommandRoots()) {
		if f.Rule == rule {
			n++
		}
	}
	return n
}

// ⑭ 恒真写法：三种形态都要红；真判据不许误伤。
func TestPlanCheckT3_AlwaysTrue(t *testing.T) {
	rc0 := 0
	cases := []struct {
		name  string
		chk   string
		wantR int
	}{
		{"true", "true", 0},
		{"冒号", ":", 0},
		{"echo ok", "echo ok", 0},
		{"printf ok", "printf ok", 0},
		{"test 1 = 1", "test 1 = 1", 0},
		{"[ 1 = 1 ]", "[ 1 = 1 ]", 0},
	}
	for _, c := range cases {
		doc := t3Doc(t, planCheckStep{CheckCmd: c.chk, CheckExpectRC: &rc0, ExpectRC: &rc0})
		if got := t3Hits(doc, 14); c.wantR == 0 && got == 0 {
			t.Fatalf("⑭ 应抓到 %q，实际 0 条", c.name)
		}
	}
	// 负控：真判据不咬。
	doc := t3Doc(t, planCheckStep{CheckCmd: "zerg fs read /tmp/t3-a", CheckExpectRC: &rc0, ExpectRC: &rc0})
	if got := t3Hits(doc, 14); got != 0 {
		t.Fatalf("⑭ 误伤真判据（%d 条）", got)
	}
}

// ⑮ 声明产物就必须有引用它的判据：无判据红 / 判据不认产物红 / 认了不红。
func TestPlanCheckT3_OutputsNeedCheck(t *testing.T) {
	rc0 := 0
	outs := map[string]planCheckOutput{"核对件": {Path: "/tmp/t3-out.md"}}

	// ① 声明了产物却没有 check_cmd ⇒ 红
	doc := t3Doc(t, planCheckStep{Outputs: outs, ExpectRC: &rc0})
	if t3Hits(doc, 15) == 0 {
		t.Fatalf("⑮ 声明了产物但无自检，应红")
	}
	// ② 有自检但没提产物 ⇒ 红
	doc = t3Doc(t, planCheckStep{Outputs: outs, CheckCmd: "zerg fs read /tmp/别处", CheckExpectRC: &rc0, ExpectRC: &rc0})
	if t3Hits(doc, 15) == 0 {
		t.Fatalf("⑮ 自检没引用产物，应红")
	}
	// ③ 负控：自检引用了产物路径 ⇒ 不红
	doc = t3Doc(t, planCheckStep{Outputs: outs, CheckCmd: "zerg fs read /tmp/t3-out.md", CheckExpectRC: &rc0, ExpectRC: &rc0})
	if got := t3Hits(doc, 15); got != 0 {
		t.Fatalf("⑮ 误伤：自检已引用产物路径，仍报 %d 条", got)
	}
	// ④ 负控：没有 outputs 的老步 ⇒ ⑮ 不判（向后兼容）
	doc = t3Doc(t, planCheckStep{CheckCmd: "zerg fs read /tmp/随便", CheckExpectRC: &rc0, ExpectRC: &rc0})
	if got := t3Hits(doc, 15); got != 0 {
		t.Fatalf("⑮ 不该咬没有 outputs 的老步（报 %d 条）", got)
	}
}

// ⑯ needs 只许指向更小的步号。
func TestPlanCheckT3_NeedsLinear(t *testing.T) {
	rc0 := 0
	// 第 2 步 needs 指向第 3 步（指后）⇒ 红
	doc := t3Doc(t,
		planCheckStep{ExpectRC: &rc0},
		planCheckStep{ExpectRC: &rc0, Needs: []int{3}},
		planCheckStep{ExpectRC: &rc0},
	)
	if t3Hits(doc, 16) == 0 {
		t.Fatalf("⑯ needs 指后，应红")
	}
	// 自指 ⇒ 红
	doc = t3Doc(t,
		planCheckStep{ExpectRC: &rc0},
		planCheckStep{ExpectRC: &rc0, Needs: []int{2}},
	)
	if t3Hits(doc, 16) == 0 {
		t.Fatalf("⑯ needs 自指，应红")
	}
	// 负控：指向更小的步 ⇒ 不红
	doc = t3Doc(t,
		planCheckStep{ExpectRC: &rc0},
		planCheckStep{ExpectRC: &rc0, Needs: []int{1}},
	)
	if got := t3Hits(doc, 16); got != 0 {
		t.Fatalf("⑯ 误伤：needs 指向第 1 步，仍报 %d 条", got)
	}
}

// ⑰ kind ∈ 闭集（V1 只收 cli）。
func TestPlanCheckT3_KindClosedSet(t *testing.T) {
	rc0 := 0
	for _, k := range []string{"chat", "human", "shell"} {
		doc := t3Doc(t, planCheckStep{ExpectRC: &rc0, Kind: k})
		if t3Hits(doc, 17) == 0 {
			t.Fatalf("⑰ kind=%q 应红", k)
		}
	}
	// 负控：cli 与缺省都不红
	for _, k := range []string{"cli", "", "CLI"} {
		doc := t3Doc(t, planCheckStep{ExpectRC: &rc0, Kind: k})
		if got := t3Hits(doc, 17); got != 0 {
			t.Fatalf("⑰ kind=%q 不该红（报 %d 条）", k, got)
		}
	}
}

// 字段真的能读进来（否则上面四条判的全是空值 —— 这是最容易「看起来绿」的坑）。
func TestPlanCheckT3_FieldsParse(t *testing.T) {
	raw := `{"plan_id":"PLAN-t3parse0001","total":2,"sig_revision":"r1","steps":[
	  {"step":1,"cmd":"zerg version","expect_rc":0,
	   "outputs":{"核对件":{"path":"/tmp/o.md","expect_sha256":"abc","text_contains":"ok","min_bytes":3}},
	   "needs":[],"kind":"cli","idempotent":true,"retries":1,"timeout_secs":30,
	   "expect_sha256":"deadbeef","evidence_source":"system"}
	]}`
	doc, err := planCheckLoad([]byte(raw))
	if err != nil {
		t.Fatalf("件读不进来：%v", err)
	}
	if doc.Total == nil || *doc.Total != 2 || doc.SigRevision != "r1" {
		t.Fatalf("计划级两格没读进来：%+v", doc)
	}
	s := doc.Steps[0]
	if len(s.Outputs) != 1 || s.Outputs["核对件"].Path != "/tmp/o.md" {
		t.Fatalf("outputs 没读进来：%+v", s.Outputs)
	}
	if s.Outputs["核对件"].MinBytes == nil || *s.Outputs["核对件"].MinBytes != 3 {
		t.Fatalf("min_bytes 没读进来：%+v", s.Outputs["核对件"])
	}
	if s.Kind != "cli" || s.Idempotent == nil || !*s.Idempotent || s.Retries == nil || *s.Retries != 1 || s.TimeoutSecs == nil || *s.TimeoutSecs != 30 {
		t.Fatalf("提案者六格没读全：%+v", s)
	}
	if s.ExpectSHA256 != "deadbeef" || s.EvidenceSource != "system" {
		t.Fatalf("系统侧两格没读进来：%+v", s)
	}
	// 往返：读进来再序列化，关键键仍在。
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, k := range []string{`"outputs"`, `"kind"`, `"timeout_secs"`, `"expect_sha256"`, `"evidence_source"`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("往返后丢了键 %s：%s", k, b)
		}
	}
}
