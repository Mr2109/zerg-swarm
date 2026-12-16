// family_gate_red_test.go —— `zerg gate red` 的判据（复用 `gateResultsFindLast` / `gateResultsReadTSV`）。
//
// 钉住五件（全走**合成趟**：不碰真门禁产物、不跑任何步骤）：
//
//	① 人面只列状态 ≠ PASS 的行，逐条四格「步名 · rc · 耗时 · 日志路径」；PASS 行一条都不出现；
//	② `--json` 四字段（name/rc/secs/log）逐条值不同；给了字段就是投影（键序按请求）；
//	③ 无 `results.tsv` ⇒ 退 8，且 stdout **不许**吐「全绿」；
//	④ 用法错三格（两个来源 / 多余位置参数 / 字段表外）⇒ 退 2；
//	⑤ 只读：跑后结果表与日志逐字节不变。
package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGateRedListsOnlyNonPass(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	tsv := filepath.Join(dir, gateResultsTSVName)
	before, err := os.ReadFile(tsv)
	if err != nil {
		t.Fatal(err)
	}
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "red", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通那一趟 ⇒ 退 0（红是历史事实，不在本命令退码里），得到 %d · stderr=%s", rc, errb)
	}
	for _, want := range []string{
		"步数 5", "状态≠PASS 3 条",
		"core: go test ./... -count=1", "rc=1", "42s",
		"docs: meta --scope formal", "rc=2",
		"docs: 悬空引用",
		dir,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("人面缺 %q：\n%s", want, out)
		}
	}
	if strings.Contains(out, "gofmt -l core") {
		t.Errorf("PASS 行不许出现在「红」清单里：\n%s", out)
	}
	after, err := os.ReadFile(tsv)
	if err != nil || string(before) != string(after) {
		t.Errorf("只读被破坏：results.tsv 跑前/跑后不一致（err=%v）", err)
	}
}

func TestGateRedJSONFourFields(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "red", "--dir", dir, "--json")
	if rc != 0 {
		t.Fatalf("`--json` 不带字段 = 闭集全量 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	var rows []map[string]string
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("`--json` 输出不是对象数组：%v · %q", err, out)
	}
	if len(rows) != 3 {
		t.Fatalf("非 PASS 3 条，得到 %d 条：%s", len(rows), out)
	}
	seen := map[string]bool{}
	for i, r := range rows {
		if len(r) != 4 {
			t.Errorf("第 %d 条应有且仅有四字段，得到 %v", i, r)
		}
		for _, f := range []string{"name", "rc", "secs", "log"} {
			if _, ok := r[f]; !ok {
				t.Errorf("第 %d 条缺字段 %q：%v", i, f, r)
			}
		}
		if r["log"] == "" {
			t.Errorf("第 %d 条 log 为空（要逐字照抄日志路径）", i)
		}
		if seen[r["name"]] {
			t.Errorf("第 %d 条 name 与前面重复：%q", i, r["name"])
		}
		seen[r["name"]] = true
	}
}

func TestGateRedJSONProjection(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "red", "--dir", dir, "--json", "name,rc")
	if rc != 0 {
		t.Fatalf("投影合法字段 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	var rows []map[string]string
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("解不动：%v · %q", err, out)
	}
	for i, r := range rows {
		if len(r) != 2 || r["name"] == "" {
			t.Errorf("第 %d 条应只含 name/rc：%v", i, r)
		}
		if !strings.HasPrefix(out, "[\n  {\"name\": ") {
			t.Errorf("键序应按请求顺序（name 在前）：%s", out)
			break
		}
	}
}

func TestGateRedAllPass(t *testing.T) {
	dir := writeGateRun(t, [][5]string{
		{"PASS", "gofmt -l core", "0", "0s", ""},
		{"PASS", "core: go vet ./...", "0", "3s", ""},
	})
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "red", "--dir", dir)
	if rc != 0 {
		t.Fatalf("全 PASS 读通 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "全绿") || !strings.Contains(out, "红：0 条") {
		t.Errorf("全 PASS 应明说全绿：\n%s", out)
	}
}

func TestGateRedNoResultsIsEightNotGreen(t *testing.T) {
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "red", "--dir", t.TempDir())
	if rc != 8 {
		t.Fatalf("读不到那一趟 ⇒ 退 8（不给结论），得到 %d · stderr=%s", rc, errb)
	}
	if strings.Contains(out, "全绿") {
		t.Errorf("无 results.tsv **绝不许**吐「全绿」：\n%s", out)
	}
	if !strings.Contains(errb, "不是全绿") && !strings.Contains(errb, "不是绿") {
		t.Errorf("stderr 应明说「这不是绿」：\n%s", errb)
	}
}

func TestGateRedUsage(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	repo := resultsRepo(t)
	cases := []struct {
		name string
		argv []string
	}{
		{"两个来源", []string{"gate", "red", "--last", "--dir", dir}},
		{"多余位置参数", []string{"gate", "red", "extra"}},
		{"字段表外", []string{"gate", "red", "--dir", dir, "--json", "status"}},
	}
	for _, c := range cases {
		rc, out, _ := runZergRepo(t, repo, c.argv...)
		if rc != 2 {
			t.Errorf("%s ⇒ 用法错 2，得到 %d", c.name, rc)
		}
		if out != "" {
			t.Errorf("%s ⇒ stdout 应零字节，得到 %q", c.name, out)
		}
	}
}
