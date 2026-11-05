// affected_ratchet_test.go —— affected-map 棘轮 U1–U4 的**成对判据**（q17 · GAP-20261101-11）。
//
// 每格断言的不是「函数没崩」，而是**结论**：放行 / 拦下 + 原因行里点到该点的那一条。
// 反面（✗ 恒绿）：把 U4 的上限写成 1000 就不会红了 —— 所以这里必须有一条
// 「无条目步 1 条也红」的负控。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// afmRatchetFix —— 造一份仓根：基线 + 声明表（2 条目 / 3 步 / 1 个无条目步）。
func afmRatchetFix(t *testing.T, baseline string, mapJSON string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, pathScriptsGates), 0o755); err != nil {
		t.Fatal(err)
	}
	if baseline != "" {
		if err := os.WriteFile(filepath.Join(root, pathScriptsGates, "affected-map-baseline.json"), []byte(baseline), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if mapJSON != "" {
		if err := os.WriteFile(filepath.Join(root, afmMapDefault), []byte(mapJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// 基础声明表：faces 三个步名，files 点到其中两个 ⇒ 无条目步 = 1（「步-没条目」）。
const afmRatchetMapBase = `{
 "schema": "affected-map/2",
 "undeclared": {"count": 3},
 "faces": {"repo": ["步-甲", "步-乙", "步-没条目"]},
 "files": [
  {"pattern": "a.go", "steps": [{"step": "步-甲"}]},
  {"pattern": "b.go", "steps": ["步-乙"]}
 ]
}`

func TestAFMRatchetCheck(t *testing.T) {
	cases := []struct {
		name     string
		baseline string
		mapJSON  string
		wantRC   int
		wantMsg  string
	}{
		{
			name:     "全绿（U4 恰好等于上限）",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
			wantMsg:  "无条目步 1 ≤ 1",
		},
		{
			name:     "U1 未声明件超上限",
			baseline: `{"undeclared_max":2,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U1 未声明脚本件 3 > 上限 2",
		},
		{
			name:     "U2 条目被删",
			baseline: `{"undeclared_max":3,"files_min":3,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U2 声明条目 2 < 下限 3",
		},
		{
			name:     "U3 步映射被删",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":4,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U3 steps 合计 2 < 下限 4",
		},
		{
			// 负控：无条目步从 1 涨到 1 条以上就红 —— 不许「反正没多几个」。
			name:     "U4 无条目步超上限（1 > 0 也红）",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":0}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U4 无条目步 1 > 上限 0",
		},
		{
			name:     "U4 未登记（老基线）⇒ 不拦也不假装量过",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
			wantMsg:  "无条目步 未登记",
		},
		{
			name:     "无基线 ⇒ 首次上线前不拦",
			baseline: "",
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
		},
		{
			name:     "基线坏 ⇒ 判不了（✗ 当 0）",
			baseline: `{`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   2,
			wantMsg:  "基线解析失败",
		},
		{
			name:     "声明表读不到 ⇒ 判不了",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  "",
			wantRC:   2,
			wantMsg:  "声明表读不到",
		},
		{
			// steps 元素读不出步名 ⇒ 无条目步读数不完整 ⇒ 判不了（✗ 拿半份读数冒充全量）。
			name:     "steps 元素读不出 ⇒ 判不了",
			baseline: `{"undeclared_max":3,"files_min":1,"steps_min":1,"steps_uncovered_max":9}`,
			mapJSON:  `{"undeclared":{"count":3},"faces":{"repo":["步-甲","步-乙"]},"files":[{"pattern":"a.go","steps":[{"nosuch":"x"}]}]}`,
			wantRC:   2,
			wantMsg:  "steps 元素读不出步名",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := afmRatchetFix(t, c.baseline, c.mapJSON)
			var out, errb bytes.Buffer
			rc := afmRatchetCheck(&out, &errb, root, "")
			if rc != c.wantRC {
				t.Fatalf("rc = %d，期望 %d\nstdout: %s\nstderr: %s", rc, c.wantRC, out.String(), errb.String())
			}
			if c.wantMsg != "" {
				msg := out.String() + errb.String()
				if !strings.Contains(msg, c.wantMsg) {
					t.Fatalf("输出缺 %q\nstdout: %s\nstderr: %s", c.wantMsg, out.String(), errb.String())
				}
			}
		})
	}
}

// TestAFMRatchetUncovered —— 无条目步口径：faces − files[].steps（含字符串旧形），排序去重。
func TestAFMRatchetUncovered(t *testing.T) {
	var live afmRatchetLive
	if err := json.Unmarshal([]byte(`{
 "faces": {"repo": ["b", "a", "c", "a"], "core": ["d"]},
 "files": [{"steps": [{"step": "a"}, "c"]}]
}`), &live); err != nil {
		t.Fatal(err)
	}
	got, skipped := afmRatchetUncovered(live)
	if skipped != 0 {
		t.Fatalf("skipped = %d，期望 0", skipped)
	}
	want := []string{"b", "d"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("无条目步 = %v，期望 %v", got, want)
	}
}
