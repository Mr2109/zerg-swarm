package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// ── GAP-20261101-12 · 假绿负控：在册却读不出步 ⇒ `--explain` 必须 rc=2（不给结论）──────
//
// 病根：`--explain` 若对「命中了条目，但 `steps` 缺键 / 空表 / 元素缺 `step`」只打一行警告
// 就报「0 步 · rc=0」，下游会把「件在册 + rc=0」读成「已解释清楚」；而正常档此时按**全量
// 回退** ⇒ 解释档报 0 步 = 假绿。本档钉五件事：
//
//	① 正控：健康表 ⇒ rc=0 且 literal 行带**真行号**（证明这格咬的是「读不出」，✗ 不是「一律红」）；
//	② 负控：元素缺 `step` 键 / `steps` 非列表 / 条目缺 `steps` 键 ⇒ 三格各 rc=2 ＋ 点名「[不给结论]」
//	   且**不得**出现 `⇒ rc=0`；
//	③ 机读面：`--json` 同 rc=2 且 `defects` 非空（文本/机读同源，✗ 只改一边）；
//	④ 退码取重：缺陷件（2）与不在册件（1）同轮 ⇒ rc=2（✗ 被 1 盖掉）；
//	⑤ 反向负控：显式 `"steps": []` ⇒ rc=0（「不影响任何步」是**结论**，✗ 不许当缺陷 —— 真表 16 条）。
func asNegMap(t *testing.T, steps string) string {
	t.Helper()
	entry := `{"pattern": "core/**", "kind": "prefix", "face": "core"}`
	if steps != "" {
		entry = `{"pattern": "core/**", "kind": "prefix", "face": "core", "steps": ` + steps + `}`
	}
	body := strings.Join([]string{
		`{`,
		`  "input_fingerprint": "` + strings.Repeat("a", 64) + `",`,
		`  "source_head": "deadbeef",`,
		`  "faces": {"core": ["a-step"]},`,
		`  "files": [`,
		`    ` + entry,
		`  ]`,
		`}`,
	}, "\n")
	return asTestWrite(t, filepath.Join(t.TempDir(), "m.json"), body)
}

func TestAffectedExplainFalseGreenNeg(t *testing.T) {
	// ① 正控：健康声明表 ⇒ rc=0 · literal 行有真行号（夹具第 8 行是那条 files 条目）。
	mp := asNegMap(t, `[{"step":"a-step","via":"direct"}]`)
	rc, out, errs := asTestRun([]string{"--map", mp, "--explain", "core/x.go"})
	if rc != 0 {
		t.Fatalf("① 正控期望 rc=0，实得 %d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "a-step · literal · affected-map.json:") {
		t.Fatalf("① 正控没给 literal 行/行号：%s", out)
	}
	if strings.Contains(out, "[不给结论]") || strings.Contains(out, "⇒ rc=2") {
		t.Fatalf("① 健康表被误判成不给结论（✗ 一律红 = 没鉴别力）：%s", out)
	}

	// ②③ 三格负控 ＋ 机读面。
	cases := []struct{ name, steps, want string }{
		{"元素缺 step 键", `[{"name":"a-step"}]`, "缺 `step` 键"},
		{"steps 非列表", `{"step":"a-step"}`, "缺 `steps` 或形态非列表"},
		{"条目缺 steps 键", ``, "缺 `steps` 或形态非列表"},
	}
	for _, c := range cases {
		mp := asNegMap(t, c.steps)
		rc, out, _ := asTestRun([]string{"--map", mp, "--explain", "core/x.go"})
		if rc != 2 {
			t.Fatalf("② %s 期望 rc=2（不给结论），实得 %d：%s", c.name, rc, out)
		}
		if !strings.Contains(out, "[不给结论]") {
			t.Fatalf("② %s 未点名「[不给结论]」：%s", c.name, out)
		}
		if !strings.Contains(out, c.want) {
			t.Fatalf("② %s 未点名缺陷（期望含 %q）：%s", c.name, c.want, out)
		}
		if strings.Contains(out, "⇒ rc=0") {
			t.Fatalf("② %s **假绿**：读不出步却仍报 rc=0：%s", c.name, out)
		}
		rc, js, _ := asTestRun([]string{"--map", mp, "--explain", "core/x.go", "--json"})
		if rc != 2 || !strings.Contains(js, `"rc": 2`) || !strings.Contains(js, `"defects": [`) {
			t.Fatalf("③ %s 机读面不同源（期望 rc=2 ＋ defects 非空）rc=%d：%s", c.name, rc, js)
		}
	}

	// ④ 同一轮里 缺陷件(2) + 不在册件(1) ⇒ 取重档 2。
	mp = asNegMap(t, `[{"name":"a-step"}]`)
	rc, out, _ = asTestRun([]string{"--map", mp, "--explain", "core/x.go", "data/unknown.txt"})
	if rc != 2 {
		t.Fatalf("④ 缺陷+不在册期望 rc=2（取重），实得 %d：%s", rc, out)
	}
	if !strings.Contains(out, "⇒ rc=2") || !strings.Contains(out, "[不在册]") {
		t.Fatalf("④ 两件必须各报各的（不在册 + 不给结论），实得：%s", out)
	}

	// ⑤ 反向负控：显式空表 = 「不影响任何步」的结论 ⇒ rc=0，如实写「0 步」（✗ 当缺陷判 2）。
	mp = asNegMap(t, `[]`)
	rc, out, _ = asTestRun([]string{"--map", mp, "--explain", "core/x.go"})
	if rc != 0 {
		t.Fatalf("⑤ 显式空表期望 rc=0（结论不是缺陷），实得 %d：%s", rc, out)
	}
	if !strings.Contains(out, "汇总：0 步") || strings.Contains(out, "[不给结论]") {
		t.Fatalf("⑤ 显式空表应如实报「0 步」且不判红：%s", out)
	}
}
