// family_gate_stats_test.go —— `zerg gate stats` 的判据（D10 · 三格：有跑次 / 无跑次 / 字段缺失）。
//
// 钉住四件（全走**合成趟** —— 不碰真门禁产物、不跑任何步骤）：
//
//	① 有跑次：**首行**就是汇总行 `步骤 5 · 通过 2 · 失败 1 · 只报告 1 · 不给结论 1 · 总耗时 46s`
//	   （六格逐字 · 总数 = 耗时列之和）＋ 最慢 3 步（降序）＋ 未完成/跳过步带原因；
//	② 有跑次 `--json`：`items` 五格逐条、`meta.total_secs` / `meta.slowest` / `meta.unfinished` 有值；
//	③ 无跑次：退 8，stdout **不许**吐「全绿」/半份汇总（不给结论）；
//	④ 字段缺失：结果表里有一行只有四列 ⇒ 退 1（判不出不当绿），且 `--json` 未知字段 ⇒ 退 2。
//
// 只读：跑前/跑后 `results.tsv` 逐字节相同。
package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ① 有跑次：首行汇总 + 最慢 3 步 + 未完成/跳过与原因。
func TestGateStatsHumanSummary(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	tsv := filepath.Join(dir, gateResultsTSVName)
	before, err := os.ReadFile(tsv)
	if err != nil {
		t.Fatal(err)
	}
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "stats", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通那一趟 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	first := strings.SplitN(out, "\n", 2)[0]
	want := "步骤 5 · 通过 2 · 失败 1 · 只报告 1 · 不给结论 1 · 总耗时 46s"
	if first != want {
		t.Errorf("首行汇总要逐字为 %q，得到 %q\n%s", want, first, out)
	}
	for _, w := range []string{
		"最慢 3 步", "1. core: go test ./... -count=1 · 42s", "2. core: go vet ./... · 3s", "3. docs: 悬空引用 · 1s",
		"未完成/跳过步与原因：1 条", "docs: meta --scope formal", "原因：",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("人面缺 %q：\n%s", w, out)
		}
	}
	after, err := os.ReadFile(tsv)
	if err != nil || string(before) != string(after) {
		t.Errorf("只读被破坏：results.tsv 跑前/跑后不一致（err=%v）", err)
	}
}

// ② 有跑次 `--json`：五格逐条 + 跑级三格。
func TestGateStatsJSON(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "stats", "--dir", dir, "--json")
	if rc != 0 {
		t.Fatalf("`--json` 不给字段 = 闭集全量 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	items := envelopeItems(t, out)
	if len(items) != 5 {
		t.Fatalf("五步 ⇒ items 五条，得到 %d 条：%s", len(items), out)
	}
	for i, it := range items {
		if len(it) != 5 {
			t.Errorf("items[%d] 应有且仅有五格，得到 %v", i, it)
		}
		for _, f := range []string{"step", "status", "rc", "secs", "reason"} {
			if _, ok := it[f]; !ok {
				t.Errorf("items[%d] 缺字段 %q：%v", i, f, it)
			}
		}
		if it["status"] == "BLOCKED" && it["reason"] == "" {
			t.Errorf("BLOCKED 那一条要给原因（日志末行）：%v", it)
		}
	}
	var env struct {
		Meta map[string]any `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("解不动包封：%v · %q", err, out)
	}
	for k, wantN := range map[string]float64{"steps": 5, "pass": 2, "fail": 1, "blocked": 1, "report": 1, "total_secs": 46} {
		if got, ok := env.Meta[k].(float64); !ok || got != wantN {
			t.Errorf("meta.%s = %v（要 %v）", k, env.Meta[k], wantN)
		}
	}
	if slow, ok := env.Meta["slowest"].([]any); !ok || len(slow) == 0 {
		t.Errorf("meta.slowest 要非空（最慢 3 步）：%v", env.Meta["slowest"])
	}
	if unf, ok := env.Meta["unfinished"].([]any); !ok || len(unf) != 1 {
		t.Errorf("meta.unfinished 要正好一条（那一步 BLOCKED）：%v", env.Meta["unfinished"])
	}
}

// ③ 无跑次：退 8，且绝不吐「全绿」。
func TestGateStatsNoRunIsEightNotGreen(t *testing.T) {
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "stats", "--dir", t.TempDir())
	if rc != 8 {
		t.Fatalf("读不到那一趟 ⇒ 退 8（不给结论），得到 %d · stderr=%s", rc, errb)
	}
	if out != "" {
		t.Errorf("不给结论那一档 stdout 不许出半份（连汇总行都不许）：%q", out)
	}
	if strings.Contains(out, "全绿") {
		t.Errorf("无 results.tsv **绝不许**吐「全绿」：\n%s", out)
	}
	if !strings.Contains(errb, "不是全绿") && !strings.Contains(errb, "不给结论") {
		t.Errorf("stderr 应明说「不给结论 / 这不是全绿」：\n%s", errb)
	}
}

// ④ 字段缺失（四列行 ⇒ 判不出退 1）＋ 用法错（未知字段 ⇒ 2）。
func TestGateStatsFieldMissingAndUsage(t *testing.T) {
	dir := writeGateRun(t, [][5]string{{"PASS", "gofmt -l core", "0", "0s", ""}})
	f, err := os.OpenFile(filepath.Join(dir, gateResultsTSVName), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("PASS\t缺两列的一行\t0\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rc, out, _ := runZergRepo(t, resultsRepo(t), "gate", "stats", "--dir", dir)
	if rc != 1 {
		t.Errorf("结果表有缺列行 ⇒ 退 1（判不出不许当绿），得到 %d", rc)
	}
	if !strings.Contains(out, "步骤 1 · 通过 1") {
		t.Errorf("认得的那一行仍要计数：%q", out)
	}
	if !strings.Contains(out, "认不出 1 行") {
		t.Errorf("缺列行要在人面点名：%q", out)
	}
	if rc, _, errb := runZergRepo(t, resultsRepo(t), "gate", "stats", "--json", "log"); rc != 2 || !strings.Contains(errb, "step,status,rc,secs,reason") {
		t.Errorf("字段表外 ⇒ 2 + stderr 列字段表，得到 %d · stderr=%q", rc, errb)
	}
	if rc, _, _ := runZergRepo(t, resultsRepo(t), "gate", "stats", "extra"); rc != 2 {
		t.Errorf("多余位置参数 ⇒ 2，得到 %d", rc)
	}
}
