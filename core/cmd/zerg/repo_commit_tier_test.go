// repo_commit_tier_test.go —— 两档制（2026-10-28）的**端到端**一格：提交审计里必须有「本笔按哪一档放行」。
//
// 为什么单开一件（`package main_test`）：本判据要**真跑一笔提交**（合成仓 + 假门件 + 留痕跳道），
// 审计落在 `<状态目录>/commit_audit.jsonl` —— 只读那一行 JSON，不碰任何真仓/真账。
//
// 判据（三条，缺一即红）：
//
//	① 审计行有 `gate_stage` 格且 = `commit`；
//	② 有 `gate_stage_note` 格且**逐字**含「本笔只过提交档」与「未过全量档」；
//	③ 三种模式（`--file` / `--only` / `--removed`）**都要**有这一格 —— 口径不许只在其中两条路上留痕。
package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// commitAuditLines 读现成审计账（一行一 JSON）；读不到 ⇒ 空。
func commitAuditLines(t *testing.T, stateDir string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(stateDir, "commit_audit.jsonl"))
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("审计账里有读不成 JSON 的行：%q", ln)
		}
		out = append(out, m)
	}
	return out
}

func TestRepoCommitAuditCarriesTierCellFileMode(t *testing.T) {
	root := fakeGateRepo(t, "0")
	stateDir := os.Getenv("ZERG_STATE_DIR")
	if stateDir == "" {
		t.Fatal("夹具没设 ZERG_STATE_DIR（本判据要读那里的审计账）")
	}
	if err := os.WriteFile(filepath.Join(root, "t.txt"), []byte("t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	rc := zerg.RunForTest([]string{"repo", "commit", "--message", "两档制审计格", "--file", "t.txt",
		"--allow-stale-gates", "合成仓夹具：本测试只管审计口径格，门新鲜度闸另件判", "--yes"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("提交应落地，实测 rc=%d · stderr=%s", rc, errb.String())
	}
	lines := commitAuditLines(t, stateDir)
	if len(lines) == 0 {
		t.Fatalf("`--file` 模式必须落一笔 commit 审计行（两档制的口径格就挂在这一行上）")
	}
	last := lines[len(lines)-1]
	if got, _ := last["gate_stage"].(string); got != "commit" {
		t.Errorf("审计 `gate_stage` = %v，期望 commit", last["gate_stage"])
	}
	note, _ := last["gate_stage_note"].(string)
	if !strings.Contains(note, "本笔只过提交档") || !strings.Contains(note, "未过全量档") {
		t.Errorf("审计 `gate_stage_note` 必须逐字点明两档口径，实测 %q", note)
	}
}

// TestRepoCommitAuditCarriesTierCellOnlyMode —— `--only` 那条路的审计行同样要有这一格。
func TestRepoCommitAuditCarriesTierCellOnlyMode(t *testing.T) {
	root := fakeGateRepo(t, "0")
	stateDir := os.Getenv("ZERG_STATE_DIR")
	if err := os.WriteFile(filepath.Join(root, "o.txt"), []byte("o\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	rc := zerg.RunForTest([]string{"repo", "commit", "--message", "两档制审计格 only", "--only", "o.txt",
		"--allow-stale-gates", "合成仓夹具：本测试只管审计口径格，门新鲜度闸另件判", "--yes"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`--only` 提交应落地，实测 rc=%d · stderr=%s", rc, errb.String())
	}
	lines := commitAuditLines(t, stateDir)
	if len(lines) == 0 {
		t.Fatalf("`--only` 模式必须落一笔 commit 审计行")
	}
	last := lines[len(lines)-1]
	if got, _ := last["gate_stage"].(string); got != "commit" {
		t.Errorf("审计 `gate_stage` = %v，期望 commit", last["gate_stage"])
	}
	if note, _ := last["gate_stage_note"].(string); !strings.Contains(note, "未过全量档") {
		t.Errorf("审计 `gate_stage_note` 缺两档口径：%q", note)
	}
}

// TestRepoCommitAuditCarriesTierCellRemovedMode —— `--removed` 那条路同样要有这一格。
func TestRepoCommitAuditCarriesTierCellRemovedMode(t *testing.T) {
	root := fakeGateRepo(t, "0")
	stateDir := os.Getenv("ZERG_STATE_DIR")
	if err := os.WriteFile(filepath.Join(root, "r.txt"), []byte("r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, root, "add", "--", "r.txt")
	mustGit(t, root, "commit", "-m", "打底：r.txt 入库")
	mustGit(t, root, "rm", "--cached", "--", "r.txt") // 撤索引 · 件留盘 = `--removed` 认的那一态
	var out, errb strings.Builder
	rc := zerg.RunForTest([]string{"repo", "commit", "--message", "两档制审计格 removed", "--removed", "r.txt",
		"--allow-stale-gates", "合成仓夹具：本测试只管审计口径格，门新鲜度闸另件判", "--yes"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`--removed` 提交应落地，实测 rc=%d · stderr=%s", rc, errb.String())
	}
	lines := commitAuditLines(t, stateDir)
	if len(lines) == 0 {
		t.Fatalf("`--removed` 模式必须落一笔 commit 审计行")
	}
	last := lines[len(lines)-1]
	if got, _ := last["gate_stage"].(string); got != "commit" {
		t.Errorf("审计 `gate_stage` = %v，期望 commit", last["gate_stage"])
	}
	if note, _ := last["gate_stage_note"].(string); !strings.Contains(note, "未过全量档") {
		t.Errorf("审计 `gate_stage_note` 缺两档口径：%q", note)
	}
}
