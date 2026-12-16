// plan_run_outputs_test.go —— T4「产物契约」的判据件（2026-11-09）。
//
// 病（T4 只读勘察实证）：`plan run` 只看命令退码与 check_cmd —— 声明的产物有没有真的落盘、
// 是不是声明的那个东西，无人验；而回执一旦记 done，续跑还会跳过这一步。
//
// 五格：
//
//	① 产物合契约 ⇒ 记 done
//	② 产物不存在 ⇒ partial（点名「不存在」），✗ 记 done
//	③ sha256 不符 ⇒ partial（点名「不符」）
//	④ 路径指向日志根 ⇒ partial（系统生成物不许当产物）
//	⑤ text_contains 不含 ⇒ partial
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// t4MakePlan —— 落一份「一步 + 一格产物」的计划件；产物路径用调用方给的。
func t4MakePlan(t *testing.T, outDef map[string]any) (path, sig, state, planID string) {
	t.Helper()
	dir := t.TempDir()
	state = filepath.Join(dir, "state")
	t.Setenv("ZERG_STATE_DIR", state)

	step := map[string]any{
		"id": "S1", "step": 1, "cmd": "zerg version", "effect": "read",
		"expect_rc":       0,
		"check_cmd":       "zerg fs read " + outDef["path"].(string),
		"check_expect_rc": 0,
		"outputs":         map[string]any{"核对件": outDef},
	}
	// ③ 陈旧闸要求「至少一件可核」⇒ 给一个见证件（✗ 用产物本身：缺产物那格造不出快照）。
	witness := filepath.Join(dir, "witness.txt")
	wb := []byte("witness v1\n")
	if err := os.WriteFile(witness, wb, 0o644); err != nil {
		t.Fatalf("落见证件失败：%v", err)
	}
	step["targets"] = []string{witness}
	step["preconditions"] = map[string]any{
		"snapshot": []map[string]string{{"target": witness, "expect": t4SHA(wb)}},
	}
	planID = "PLAN-t4outputs0001"
	doc := map[string]any{"plan_id": planID, "steps": []any{step}}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("拼计划件失败：%v", err)
	}
	path = filepath.Join(dir, "plan.json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("落计划件失败：%v", err)
	}
	sig = filepath.Join(dir, "plan.sig")
	if err := os.WriteFile(sig, []byte(`{"payloadType":"application/vnd.zerg.approval+json","signatures":[]}`), 0o644); err != nil {
		t.Fatalf("落批件失败：%v", err)
	}
	return path, sig, state, planID
}

func t4Run(t *testing.T, planPath, sigPath string, state, planID string) (int, *planReceipt, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := planRun(planPath, sigPath, planRunOpts{
		Stdout: &out,
		Stderr: &errb,
		Verify: func(planPath, sigPath string) error { return nil },
		Exec:   func(cmd string, stdout, stderr io.Writer) int { return 0 },
	})
	return rc, planRunReceiptOf(t, state, planID), errb.String()
}

func t4SHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ① 产物合契约 ⇒ done。
func TestPlanRunOutputs_GoodArtifactPasses(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.md")
	content := []byte("hello flow\n")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatalf("落产物失败：%v", err)
	}
	planPath, sigPath, state, planID := t4MakePlan(t, map[string]any{
		"path": p, "expect_sha256": t4SHA(content), "min_bytes": 3,
	})
	rc, r, errOut := t4Run(t, planPath, sigPath, state, planID)
	if rc != exitOK {
		t.Fatalf("产物合契约该 rc=0，实得 %d · %s", rc, errOut)
	}
	if r == nil || len(r.Done) != 1 {
		t.Fatalf("该记 done，实得 %+v", r)
	}
}

// ② 产物不存在 ⇒ partial，且不许记 done。
func TestPlanRunOutputs_MissingArtifactFails(t *testing.T) {
	dir := t.TempDir()
	planPath, sigPath, state, planID := t4MakePlan(t, map[string]any{
		"path": filepath.Join(dir, "nope.md"), "min_bytes": 1,
	})
	rc, r, _ := t4Run(t, planPath, sigPath, state, planID)
	if rc != exitFail {
		t.Fatalf("产物不存在该 rc=1，实得 %d", rc)
	}
	if r == nil || len(r.Partial) != 1 || len(r.Done) != 0 {
		t.Fatalf("该记 partial 不记 done，实得 %+v", r)
	}
	if !strings.Contains(r.Partial[0].Note, "不存在") {
		t.Fatalf("partial 原因该点名「不存在」，实得 %q", r.Partial[0].Note)
	}
}

// ③ sha256 不符 ⇒ partial。
func TestPlanRunOutputs_WrongSHAFails(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.md")
	if err := os.WriteFile(p, []byte("真内容\n"), 0o644); err != nil {
		t.Fatalf("落产物失败：%v", err)
	}
	planPath, sigPath, state, planID := t4MakePlan(t, map[string]any{
		"path": p, "expect_sha256": strings.Repeat("ab", 32),
	})
	rc, r, _ := t4Run(t, planPath, sigPath, state, planID)
	if rc != exitFail {
		t.Fatalf("sha256 不符该 rc=1，实得 %d", rc)
	}
	if r == nil || len(r.Partial) != 1 || !strings.Contains(r.Partial[0].Note, "sha256") {
		t.Fatalf("该以 sha256 不符记 partial，实得 %+v", r)
	}
}

// ④ 路径落在日志根 ⇒ **机检就红（rc=2）**，一步都不跑（执行侧的同一判据只是第二道闸）。
func TestPlanRunOutputs_ForbiddenPathFails(t *testing.T) {
	root := t.TempDir()
	logDir := filepath.Join(root, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatalf("建日志目录失败：%v", err)
	}
	p := filepath.Join(logDir, "run.log")
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatalf("落日志失败：%v", err)
	}
	planPath, sigPath, state, planID := t4MakePlan(t, map[string]any{"path": p, "min_bytes": 1})
	rc, r, errOut := t4Run(t, planPath, sigPath, state, planID)
	if rc != exitUsage {
		t.Fatalf("系统生成物当产物该被机检拦（rc=2），实得 %d · %s", rc, errOut)
	}
	if r != nil {
		t.Fatalf("机检拦下就不该落回执，实得 %+v", r)
	}
	if !strings.Contains(errOut, "系统生成物") {
		t.Fatalf("判词应点名系统生成物，实得：%s", errOut)
	}
}

// ⑤ text_contains 不含 ⇒ partial。
func TestPlanRunOutputs_TextPredicateFails(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.md")
	if err := os.WriteFile(p, []byte("别的内容\n"), 0o644); err != nil {
		t.Fatalf("落产物失败：%v", err)
	}
	planPath, sigPath, state, planID := t4MakePlan(t, map[string]any{
		"path": p, "text_contains": "必须具备的字样",
	})
	rc, r, _ := t4Run(t, planPath, sigPath, state, planID)
	if rc != exitFail {
		t.Fatalf("内容谓词不符该 rc=1，实得 %d", rc)
	}
	if r == nil || len(r.Partial) != 1 || !strings.Contains(r.Partial[0].Note, "必备内容") {
		t.Fatalf("该点名必备内容，实得 %+v", r)
	}
}
