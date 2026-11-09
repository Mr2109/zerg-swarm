// family_flow_test.go —— `flow append` + 机检 ⑲ 的判据件（2026-11-09 · flow T5）。
//
// 五格：
//
//	① 正常追加：落成 r2，父件**逐字节不动**，新件机检全过
//	② 跳号 ⇒ rc=2，一个字节都不落
//	③ 目标已存在 ⇒ rc=2（✗ 覆盖已落盘的版本）
//	④ 父件被改过 ⇒ 新件机检 ⑲ 红（父件 hash 或老步对不上）
//	⑤ 缺 --yes ⇒ rc=2（写面 fail-closed）
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// t5Plan —— 落一份父件（r1，两步），返回路径。
func t5Plan(t *testing.T, dir string) string {
	t.Helper()
	doc := map[string]any{
		"plan_id":  "PLAN-t5append0001",
		"revision": "r1",
		"steps": []any{
			map[string]any{"step": 1, "cmd": "zerg version", "effect": "read", "expect_rc": 0, "why": "一"},
			map[string]any{"step": 2, "cmd": "zerg version", "effect": "read", "expect_rc": 0, "why": "二"},
		},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("拼父件失败：%v", err)
	}
	p := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
		t.Fatalf("落父件失败：%v", err)
	}
	return p
}

// t5Steps —— 落一份新步件。
func t5Steps(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, "new-steps.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("落新步件失败：%v", err)
	}
	return p
}

func t5Invoke(t *testing.T, planPath, stepFile string, yes bool) (int, string, string) {
	t.Helper()
	inv := &invocation{args: []string{planPath}, path: []string{"flow", "append"}, yes: yes}
	inv.kvSet("--step-file", stepFile)
	var out, errb bytes.Buffer
	rc := cmdFlowAppend(inv, &out, &errb)
	t.Logf("rc=%d\n--- stdout ---\n%s--- stderr ---\n%s", rc, out.String(), errb.String())
	return rc, out.String(), errb.String()
}

// ① 正常追加：r2 落盘、父件字节不变、新件机检全过。
func TestFlowAppend_AppendsNewRevision(t *testing.T) {
	dir := t.TempDir()
	planPath := t5Plan(t, dir)
	before, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读父件失败：%v", err)
	}
	stepPath := t5Steps(t, dir, `[{"cmd":"zerg version","effect":"read","expect_rc":0,"needs":[2],"kind":"cli","why":"三"}]`)

	rc, out, errOut := t5Invoke(t, planPath, stepPath, true)
	if rc != exitOK {
		t.Fatalf("正常追加该 rc=0，实得 %d · %s", rc, errOut)
	}
	outPath := filepath.Join(dir, "plan.r2.json")
	if !strings.Contains(out, outPath) {
		t.Fatalf("stdout 该点名新件 %s：%s", outPath, out)
	}
	after, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读父件失败：%v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("父件被改了 —— 追加必须只写新件")
	}
	b, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("新件没落下来：%v", err)
	}
	doc, err := planCheckLoad(b)
	if err != nil {
		t.Fatalf("新件读不回来：%v", err)
	}
	if doc.Revision != "r2" || len(doc.Steps) != 3 {
		t.Fatalf("新件应是 r2 / 3 步，实得 %q / %d", doc.Revision, len(doc.Steps))
	}
	if fs := planCheckFindings(doc, planCommandRoots()); len(fs) != 0 {
		t.Fatalf("新件机检该全过，实得 %d 条：%s", len(fs), fs[0].line())
	}
}

// ② 跳号 ⇒ rc=2 且不落件。
func TestFlowAppend_RejectsStepGap(t *testing.T) {
	dir := t.TempDir()
	planPath := t5Plan(t, dir)
	stepPath := t5Steps(t, dir, `[{"step":9,"cmd":"zerg version","effect":"read","expect_rc":0,"why":"跳号"}]`)

	rc, _, errOut := t5Invoke(t, planPath, stepPath, true)
	if rc != exitUsage {
		t.Fatalf("跳号该 rc=2，实得 %d", rc)
	}
	if !strings.Contains(errOut, "接续位置") {
		t.Fatalf("判词该点名接续位置，实得：%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "plan.r2.json")); !os.IsNotExist(err) {
		t.Fatalf("跳号时不该落任何件")
	}
}

// ③ 目标已存在 ⇒ rc=2（✗ 覆盖）。
func TestFlowAppend_RefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	planPath := t5Plan(t, dir)
	stepPath := t5Steps(t, dir, `[{"cmd":"zerg version","effect":"read","expect_rc":0,"why":"三"}]`)
	if err := os.WriteFile(filepath.Join(dir, "plan.r2.json"), []byte(`{"占位":true}`), 0o644); err != nil {
		t.Fatalf("落占位件失败：%v", err)
	}

	rc, _, errOut := t5Invoke(t, planPath, stepPath, true)
	if rc != exitUsage {
		t.Fatalf("目标已存在该 rc=2，实得 %d", rc)
	}
	if !strings.Contains(errOut, "已存在") {
		t.Fatalf("判词该点名已存在，实得：%s", errOut)
	}
}

// ④ 父件被改过 ⇒ 新件机检 ⑲ 红。
func TestFlowAppend_ParentTamperedIsCaught(t *testing.T) {
	dir := t.TempDir()
	planPath := t5Plan(t, dir)
	stepPath := t5Steps(t, dir, `[{"cmd":"zerg version","effect":"read","expect_rc":0,"why":"三"}]`)
	if rc, _, errOut := t5Invoke(t, planPath, stepPath, true); rc != exitOK {
		t.Fatalf("第一次追加该成，实得 %d · %s", rc, errOut)
	}

	// 父件加一个字节 ⇒ 现值 hash 与 r2 里记的 parent_digest 不再相等。
	if err := os.WriteFile(planPath, []byte(strings.Replace(t5Read(t, planPath), "\"r1\"", "\"r9\"", 1)), 0o644); err != nil {
		t.Fatalf("改父件失败：%v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "plan.r2.json"))
	if err != nil {
		t.Fatalf("读 r2 失败：%v", err)
	}
	doc, err := planCheckLoad(b)
	if err != nil {
		t.Fatalf("r2 读不回来：%v", err)
	}
	hit := 0
	for _, f := range planCheckFindings(doc, planCommandRoots()) {
		if f.Rule == 19 {
			hit++
		}
	}
	if hit == 0 {
		t.Fatalf("父件被改后 ⑲ 必须判红（实际 0 条）")
	}
}

// ⑤ 缺 --yes ⇒ rc=2，不落件（写面 fail-closed）。
func TestFlowAppend_RequiresYes(t *testing.T) {
	dir := t.TempDir()
	planPath := t5Plan(t, dir)
	stepPath := t5Steps(t, dir, `[{"cmd":"zerg version","effect":"read","expect_rc":0,"why":"三"}]`)

	rc, _, errOut := t5Invoke(t, planPath, stepPath, false)
	if rc != exitUsage {
		t.Fatalf("缺 --yes 该 rc=2，实得 %d", rc)
	}
	if !strings.Contains(errOut, "--yes") {
		t.Fatalf("判词该点明缺 --yes，实得：%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "plan.r2.json")); !os.IsNotExist(err) {
		t.Fatalf("缺 --yes 时不该落件")
	}
}

func t5Read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读 %s 失败：%v", p, err)
	}
	return string(b)
}
