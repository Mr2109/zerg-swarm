package main_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestRepoCommitWaiveRejectedInFileMode —— GAP-20261128-06：`--file` 路径不认 `--waive`，必须拒执。
//
// 病灶（实测 2026-11-28）：`--waive` 的判定逻辑只写在 repoCommitOnly（--only 路径）。
// 走 `--file`（默认模式）时 waive 被解析、被校验有无 --reason，然后**再没人看它** ——
// 不生效、不报错、不提示。代价：连续三次提交被同一个假红拦下，前两次都在排查「waive 为什么没用」。
//
// 本用例钉住：给了 --waive 却不走 --only ⇒ 必须 rc=2 且点名原因，✗ 不许静默。
func TestRepoCommitWaiveRejectedInFileMode(t *testing.T) {
	bin := zergBinary(t)
	cmd := exec.Command(bin, "repo", "commit",
		"--message", "t",
		"--file", "README.md",
		"--waive", "core: 受影响包 go test",
		"--reason", "r",
		"--yes")
	out, err := cmd.CombinedOutput()
	body := string(out)

	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	}
	if rc != 2 {
		t.Fatalf("--file + --waive 应 rc=2（拒执），实际 rc=%d\n输出：%s", rc, clipForTest(body))
	}
	// 必须点名「不生效」与出路，且不许静默
	for _, want := range []string{"不生效", "拒执", "--only"} {
		if !strings.Contains(body, want) {
			t.Errorf("拒执文本应含 %q（让用户知道该换哪条路），实际：%s", want, clipForTest(body))
		}
	}
}

// TestRepoCommitWaiveRequiresReason —— 老口径回归：`--waive` 无 `--reason` 必须 rc=2（不许无痕放行）。
func TestRepoCommitWaiveRequiresReason(t *testing.T) {
	bin := zergBinary(t)
	cmd := exec.Command(bin, "repo", "commit",
		"--message", "t",
		"--file", "README.md",
		"--waive", "core: 受影响包 go test",
		"--yes")
	out, err := cmd.CombinedOutput()
	body := string(out)

	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	}
	if rc != 2 {
		t.Fatalf("--waive 缺 --reason 应 rc=2，实际 rc=%d\n输出：%s", rc, clipForTest(body))
	}
	if !strings.Contains(body, "--reason") {
		t.Errorf("应点名缺 --reason，实际：%s", clipForTest(body))
	}
}

// clipForTest —— 截断输出，免得失败信息刷屏（只影响报错显示，不影响断言）。
func clipForTest(s string) string {
	s = strings.TrimRight(s, "\n")
	r := []rune(s)
	if len(r) <= 600 {
		return s
	}
	return string(r[:600]) + " …（已截断）"
}
