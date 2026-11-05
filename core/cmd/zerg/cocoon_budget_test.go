package main

// cocoon_budget_test.go —— 茧输出预算（任务 cocoon-budget）。
//
// 判据（验收「灌 5MB ⇒ truncated:true；未超 ⇒ 逐字原样」）：
//
//	① 5MB 日志 ⇒ JSON 面出现 `"truncated":true`，且三格自洽：emitted+dropped==total
//	   （截断**自述**，读的人不用猜丢了多少）。
//	② 未超预算 ⇒ stdout 与日志件**逐字节相同**（不许多一行声明、不许改行内容）。
//	③ 窗口/账目在边界上不塌：空件 / cap-1 / cap / cap+1 / 5MB 单行 —— 恒有
//	   Emitted+Dropped==Total 且 Emitted≤Total。
//	④ `--max-bytes 0` ⇒ 显式要全量（不截）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cbWriteLog(t *testing.T, id, body string) {
	t.Helper()
	p := filepath.Join(cocoonMetaDir(id), "logs", "api.log")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// ① 5MB ⇒ truncated:true 且账自洽。
func TestLogsBudgetTruncates5MB(t *testing.T) {
	id := cclFixture(t)
	const mb = 1024 * 1024
	line := "0123456789abcdef" + "\n" // 17 字节
	body := strings.Repeat(line, (5*mb)/len(line)+1)
	if len(body) <= 5*mb {
		body += strings.Repeat("x", 5*mb+1-len(body))
	}
	cbWriteLog(t, id, body)

	rc, out, errs := cclRun(t, "cocoon", "logs", id, "--json", "--tail", "1000000")
	if rc != 0 {
		t.Fatalf("① 应 rc=0，得 %d（%s）", rc, errs)
	}
	first := strings.SplitN(out, "\n", 2)[0]
	if !strings.Contains(first, `"truncated":true`) {
		t.Fatalf("① 头记录没说截断：%s", first)
	}
	var rec struct {
		Total   int64 `json:"total_bytes"`
		Emitted int64 `json:"emitted_bytes"`
		Dropped int64 `json:"dropped_bytes"`
	}
	if err := json.Unmarshal([]byte(first), &rec); err != nil {
		t.Fatalf("① 头记录不是 JSON：%v（%s）", err, first)
	}
	if rec.Total != int64(len(body)) {
		t.Fatalf("① total_bytes=%d，件实际 %d", rec.Total, len(body))
	}
	if rec.Emitted+rec.Dropped != rec.Total {
		t.Fatalf("① 账不平：%d+%d != %d", rec.Emitted, rec.Dropped, rec.Total)
	}
	if rec.Emitted > cocoonLogByteCap {
		t.Fatalf("① 输出 %d 字节，超过预算 %d", rec.Emitted, cocoonLogByteCap)
	}
	if rec.Dropped == 0 {
		t.Fatalf("① 5MB 件应有丢弃字节")
	}
}

// ② 未超预算 ⇒ 逐字原样（含末尾换行），且不许有截断声明。
func TestLogsBudgetSmallIsVerbatim(t *testing.T) {
	id := cclFixture(t)
	body := "alpha\nbeta\n\n中文字符\ngamma\n" // 空行/多字节都要原样
	cbWriteLog(t, id, body)

	rc, out, errs := cclRun(t, "cocoon", "logs", id)
	if rc != 0 {
		t.Fatalf("② 应 rc=0，得 %d（%s）", rc, errs)
	}
	if out != body {
		t.Fatalf("② stdout 与件不逐字节相同：\n got=%q\nwant=%q", out, body)
	}
	if strings.Contains(errs, "截断") {
		t.Fatalf("② 未超预算却报了截断：%s", errs)
	}
}

// ③ 边界：账目恒自洽（不靠 CLI，直接打窗口函数）。
func TestLogWindowAccountingBoundaries(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	mk := func(n int, ch byte) string { return strings.Repeat(string([]byte{ch}), n) }
	cases := []struct {
		name string
		body string
		cap  int64
	}{
		{"空件", "", cocoonLogByteCap},
		{"cap-1", mk(int(cocoonLogByteCap)-1, 'a') + "\n", cocoonLogByteCap},
		{"cap", mk(int(cocoonLogByteCap), 'b') + "\n", cocoonLogByteCap},
		{"cap+1", mk(int(cocoonLogByteCap)+1, 'c') + "\n", cocoonLogByteCap},
		{"5MB多行", strings.Repeat("0123456789abcde\n", (5*1024*1024)/16+1), cocoonLogByteCap},
		{"5MB单行", mk(5*1024*1024, 'd'), cocoonLogByteCap},
		{"不限", mk(1024, 'e') + "\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			lines, bud, err := cocoonLogWindow(p, 1_000_000, c.cap)
			if err != nil {
				t.Fatalf("cocoonLogWindow: %v", err)
			}
			if bud.Total != int64(len(c.body)) {
				t.Fatalf("Total=%d，件=%d", bud.Total, len(c.body))
			}
			if bud.Emitted+bud.Dropped != bud.Total {
				t.Fatalf("账不平：%d+%d != %d", bud.Emitted, bud.Dropped, bud.Total)
			}
			if bud.Emitted > bud.Total {
				t.Fatalf("Emitted=%d > Total=%d", bud.Emitted, bud.Total)
			}
			if c.cap > 0 && bud.Emitted > c.cap {
				t.Fatalf("Emitted=%d 超预算 %d（%d 行）", bud.Emitted, c.cap, len(lines))
			}
			if c.cap > 0 && int64(len(c.body)) <= c.cap && bud.Cut {
				t.Fatalf("未超预算却 Cut=true")
			}
			if c.cap > 0 && int64(len(c.body)) > c.cap && !bud.Cut {
				t.Fatalf("超预算却 Cut=false")
			}
		})
	}
}

// ④ --max-bytes 0 = 要全量：不截、无头记录；非法值退 2。
func TestLogsMaxBytesZeroAndBadValue(t *testing.T) {
	id := cclFixture(t)
	body := strings.Repeat("z\n", 200*1024) // 400KB > 默认预算
	cbWriteLog(t, id, body)

	rc, out, errs := cclRun(t, "cocoon", "logs", id, "--json", "--tail", "1000000", "--max-bytes", "0")
	if rc != 0 {
		t.Fatalf("④ rc=%d（%s）", rc, errs)
	}
	if strings.Contains(out, `"truncated":true`) {
		t.Fatalf("④ --max-bytes 0 仍报截断")
	}
	lines := strings.Count(out, "\n")
	if lines != 200*1024 {
		t.Fatalf("④ 全量应 204800 行，得 %d", lines)
	}

	if rc, _, errs := cclRun(t, "cocoon", "logs", id, "--max-bytes", "-1"); rc != exitUsage || !strings.Contains(errs, "认不出") {
		t.Fatalf("④ 负值应退 2 并说清，得 rc=%d err=%s", rc, errs)
	}
}
