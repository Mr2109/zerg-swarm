// list_narrow_t84_test.go —— T84（池建议 `CAND-20261106-18`）：给缺收窄口的列表面补
// `--limit` / `--grep` 两枚旗标（口径与 T82 同一把尺：**保尾砍头** · 缺省 20 · `0` = 不分页 ·
// 砍条自报；`--grep` 只留**逐行文本**含该词的条 · 与 `--limit` 可叠 · 零命中 = **空结论退 0**）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestApproveLsT84Limit —— 5 枚批准件 + `--limit 2` ⇒ 只回 2 条（**保尾**：ddd/eee），
// 被砍的前 3 条必须在 stderr 自报（✗ 静默截断）。
func TestApproveLsT84Limit(t *testing.T) {
	state := eBatchState(t)
	for _, tool := range []string{"aaa", "bbb", "ccc", "ddd", "eee"} {
		eBatchTicket(t, state, tool)
	}
	rc, out, errb := eBatchRun("approve", "ls", "--limit", "2")
	if rc != 0 {
		t.Fatalf("`approve ls --limit 2` 应 rc=0，实得 %d（stderr=%q）", rc, errb)
	}
	for _, want := range []string{"ddd", "eee"} {
		if !strings.Contains(out, want) {
			t.Fatalf("保尾 ⇒ %s 必须留：%q", want, out)
		}
	}
	for _, gone := range []string{"aaa", "bbb", "ccc"} {
		if strings.Contains(out, gone) {
			t.Fatalf("`--limit 2` 砍头 ⇒ %s 不许出现：%q", gone, out)
		}
	}
	if !strings.Contains(errb, "砍掉前 3 条") {
		t.Fatalf("砍条必须自报「砍掉前 3 条」：%q", errb)
	}
}

// TestProposalLsT84Grep —— `--grep` 只留**逐行文本**含该词的条（命中 1 条 · 其余滤掉）；
// 零命中 ⇒ **空结论退 0**（不是错：stdout 0 字节 + stderr 一行空结果）。
func TestProposalLsT84Grep(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_PROPOSAL_DIR", dir)
	body := func(id, title string) string {
		return `{"id":"` + id + `","title":"` + title + `","state":"未决","by":"t84","created_at":"2026-11-06T10:00:00+08:00"}`
	}
	for _, b := range [][2]string{{"DEV-0001", "给 ls 补逐行收窄口"}, {"DEV-0002", "别的事"}, {"DEV-0003", "又一件"}} {
		if err := os.WriteFile(filepath.Join(dir, b[0]+".json"), []byte(body(b[0], b[1])), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rc, out, errb := eBatchRun("propose", "ls", "--grep", "收窄口")
	if rc != 0 {
		t.Fatalf("`propose ls --grep` 应 rc=0，实得 %d（stderr=%q）", rc, errb)
	}
	if !strings.Contains(out, "DEV-0001") {
		t.Fatalf("含「收窄口」的那条必须留：%q", out)
	}
	for _, gone := range []string{"DEV-0002", "DEV-0003"} {
		if strings.Contains(out, gone) {
			t.Fatalf("不含该词的条必须滤掉：%s 出现了：%q", gone, out)
		}
	}
	if !strings.Contains(errb, "只留逐行文本含该词的 1 条") {
		t.Fatalf("滤条要自报：%q", errb)
	}
	rc0, out0, err0 := eBatchRun("propose", "ls", "--grep", "绝不存在zz")
	if rc0 != 0 {
		t.Fatalf("零命中 = 空结论退 0（不是错），实得 %d", rc0)
	}
	if strings.TrimSpace(out0) != "" {
		t.Fatalf("零命中 ⇒ stdout 0 字节，实得 %q", out0)
	}
	if !strings.Contains(err0, "空结果") {
		t.Fatalf("零命中要给空结果信号：%q", err0)
	}
}
