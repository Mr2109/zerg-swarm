// family_gap_views_test.go —— 缺口账三视图（`GAP-20261026-04`）与 `gap ls` 缺省未闭档的**判据**。
//
// 覆盖（每条一个可失败的断言，不是「跑过就算」）：
//
//	① 三件成套：积压只列未闭 · 不做带理由/缺理由占位 · 趋势一版一行且列守恒；
//	② 正文不截断（`export` 的 200 字符裁断不许带进来）· Markdown 竖线转义；
//	③ `--check` 逐字节：一致 0 · 改一个字节 1 · 缺件 1 · 重算后回 0；
//	④ 幂等：盘上字节已一致 ⇒ 零重写（状态 = `unchanged`）；
//	⑤ 脏账不产视图（rc=1 · 不落任何件）；真源不在盘上 ⇒ 8；借用档 ⇒ 2（借源旁零落件）；
//	⑥ `gap ls` 缺省只列未闭（人面首行自报 + `--json` ids）· `--all` 全量 · `--all` 与 `--state` 同给 ⇒ 2。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gapViewsRec —— 一条**形状合法**的账行（只填视图会读到的格；其余给闭集内的合法值）。
func gapViewsRec(id, state, prio, foundAt string, extra map[string]any) map[string]any {
	r := map[string]any{
		"id": id, "fp": "fp-" + id, "symptom": "症状-" + id, "handmade": "手作-" + id,
		"impact": "命令面", "prio": prio, "state": state,
		"want_family": "gap", "want_action": "ls",
		"repro_cmd": "zerg gap ls --state 仍缺", "verify_cmd": "zerg gap view --check",
		"found_at": foundAt, "unit": "core/cmd/zerg/family_gap_views.go",
	}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

// gapViewsEnv —— 沙箱状态目录 + 写好的账；返回 (dir, ledger)。
func gapViewsEnv(t *testing.T, recs []map[string]any) (string, string) {
	t.Helper()
	dir, ledger, _ := gapEnv(t)
	t.Setenv("ZERG_GAP_LEDGER_BORROW", "")
	t.Setenv(gapOpenViewEnv, "off") // 缺省档的读数与投影档无关：本组断言只看视图/筛选语义
	var b strings.Builder
	for _, r := range recs {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("夹具序列化失败：%v", err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(ledger, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写夹具账失败：%v", err)
	}
	return dir, ledger
}

// gapViewsFixture —— 五种状态齐全的六条账（日期刻意错开 ⇒ 趋势有 6 行可验）。
func gapViewsFixture() []map[string]any {
	long := strings.Repeat("长症状", 80) + "|尾巴\n第二行"
	return []map[string]any{
		gapViewsRec("GAP-20260101-001", "仍缺", "P0", "2026-10-01T00:00:00+08:00",
			map[string]any{"symptom": long}),
		gapViewsRec("GAP-20260101-002", "已立项", "P1", "2026-10-20T00:00:00+08:00", nil),
		gapViewsRec("GAP-20260101-003", "已解", "P1", "2026-09-01T00:00:00+08:00",
			map[string]any{"solved_at": "2026-09-10T00:00:00+08:00", "solved_kind": "实现",
				"solved_evidence": "修好了|真"}),
		gapViewsRec("GAP-20260101-004", "不做", "P2", "2026-09-05T00:00:00+08:00",
			map[string]any{"solved_at": "2026-09-06T00:00:00+08:00", "solved_kind": "销案",
				"solved_evidence": "存量不合时宜"}),
		gapViewsRec("GAP-20260101-005", "不做", "P2", "2026-09-07T00:00:00+08:00", nil),
		gapViewsRec("GAP-20260101-006", "回归", "P2", "2026-11-01T00:00:00+08:00", nil),
	}
}

func gapViewsRead(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("视图件 %s 没落盘：%v", name, err)
	}
	return string(b)
}

// ① 三件成套 + 正文不截断 + 竖线转义。
func TestGapViewThreeArtifacts(t *testing.T) {
	dir, _ := gapViewsEnv(t, gapViewsFixture())
	rc, out, errb := gapRun(t, "gap", "view", "--out", dir)
	if rc != 0 {
		t.Fatalf("`gap view` 应 rc=0，得到 %d · out=%q err=%q", rc, out, errb)
	}
	backlog := gapViewsRead(t, dir, "缺口-积压.md")
	if !strings.Contains(backlog, "未闭：3 条（仍缺 1 · 已派 0 · 已立项 1 · 回归 1）") {
		t.Fatalf("积压头行不对：\n%s", backlog)
	}
	if !strings.Contains(backlog, "GAP-20260101-001") {
		t.Fatalf("积压漏了仍缺条：\n%s", backlog)
	}
	// 原文逐字「只列仍缺」：已派/已立项/回归 与已解/不做**都不进表**（条数在头行）。
	for _, id := range []string{"GAP-20260101-002", "GAP-20260101-003", "GAP-20260101-004",
		"GAP-20260101-005", "GAP-20260101-006"} {
		if strings.Contains(backlog, id) {
			t.Fatalf("积压混进了非「仍缺」条 %s：\n%s", id, backlog)
		}
	}
	if !strings.Contains(backlog, "仍缺 1 条 · 未闭合计 3 条") {
		t.Fatalf("积压标题没把「仍缺 / 未闭合计」分开报：\n%s", backlog)
	}
	// ② 不截断：300 字正文必须**整段**在（Markdown 只把换行压成 ⏎、竖线转义）。
	if !strings.Contains(backlog, strings.Repeat("长症状", 80)) {
		t.Fatalf("积压把正文截断了（`export` 的 200 字符裁断混进来了）")
	}
	if !strings.Contains(backlog, `\|尾巴`) || strings.Contains(backlog, "⏎ 尾巴") {
		t.Fatalf("Markdown 竖线没转义：\n%s", backlog)
	}
	// 账龄：仍有 2026-11-01 − 2026-10-01 = 31 天
	if !strings.Contains(backlog, "| 31 |") {
		t.Fatalf("积压没算账龄（应 31 天）：\n%s", backlog)
	}

	nodo := gapViewsRead(t, dir, "决定-不做.md")
	if !strings.Contains(nodo, "不做：2 条（有理由 1 · 缺理由 1）") {
		t.Fatalf("不做头行不对：\n%s", nodo)
	}
	if !strings.Contains(nodo, "存量不合时宜") || !strings.Contains(nodo, "（账上未写理由）") {
		t.Fatalf("不做清单缺理由/占位：\n%s", nodo)
	}
	if strings.Contains(nodo, "GAP-20260101-001") {
		t.Fatalf("不做清单混进了未闭条：\n%s", nodo)
	}

	trend := gapViewsRead(t, dir, "缺口-趋势.tsv")
	lines := strings.Split(strings.TrimRight(trend, "\n"), "\n")
	var data []string
	for _, ln := range lines {
		if !strings.HasPrefix(ln, "#") && !strings.HasPrefix(ln, "日期\t") && ln != "" {
			data = append(data, ln)
		}
	}
	if len(data) != 8 {
		t.Fatalf("趋势应 8 行（八个账内日期），得到 %d：\n%s", len(data), trend)
	}
	last := strings.Split(data[len(data)-1], "\t")
	if len(last) != 11 {
		t.Fatalf("趋势列数应 11，得到 %d：%q", len(last), data[len(data)-1])
	}
	// 最后一行（2026-11-01）：总数 6 · 已解 1 · 不做 2 · 未闭 3 · 仍缺 1 · 已立项 1 · 回归 1
	want := []string{"2026-11-01", "6", "1", "2", "3", "1", "0", "1", "1", "1", "0"}
	for i := range want {
		if last[i] != want[i] {
			t.Fatalf("趋势末行第 %d 列 = %q，应 %q（整行 %q）", i+1, last[i], want[i], data[len(data)-1])
		}
	}
}

// ③ `--check` 逐字节：一致 0 / 改字节 1 / 缺件 1 / 重算回 0。
func TestGapViewCheckByteExact(t *testing.T) {
	dir, _ := gapViewsEnv(t, gapViewsFixture())
	if rc, out, errb := gapRun(t, "gap", "view", "--out", dir); rc != 0 {
		t.Fatalf("先落盘应 rc=0：%d %q %q", rc, out, errb)
	}
	rc, out, errb := gapRun(t, "gap", "view", "--check")
	if rc != 0 || !strings.Contains(out, "3/3 一致") {
		t.Fatalf("`--check` 应 0 且 3/3 一致，得到 %d · out=%q err=%q", rc, out, errb)
	}
	// 改一个字节 ⇒ 1（逐字节判据，不是「差不多」）
	trend := filepath.Join(dir, "缺口-趋势.tsv")
	old, _ := os.ReadFile(trend)
	if err := os.WriteFile(trend, append(old, 'x'), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, _ = gapRun(t, "gap", "view", "--check")
	if rc != 1 || !strings.Contains(out, "不一致") || !strings.Contains(out, "缺口-趋势.tsv") {
		t.Fatalf("改字节后应 1 且点名不一致件，得到 %d · out=%q", rc, out)
	}
	// 机器面同样带出判据结论：不一致 ⇒ 仍 1（包封发得出去 ≠ 判绿）
	rc, out, _ = gapRun(t, "gap", "view", "--check", "--json", "view,status")
	if rc != 1 || !strings.Contains(out, `"status":"differ"`) {
		t.Fatalf("`--check --json` 不一致应仍 1（机器面不许把判据结论吞掉），得到 %d · out=%q", rc, out)
	}
	if err := os.WriteFile(trend, old, 0o644); err != nil {
		t.Fatal(err)
	}
	// 缺件 ⇒ 1（缺件 ≠ 一致）
	if err := os.Remove(filepath.Join(dir, "决定-不做.md")); err != nil {
		t.Fatal(err)
	}
	rc, out, _ = gapRun(t, "gap", "view", "--check")
	if rc != 1 || !strings.Contains(out, "缺件") {
		t.Fatalf("缺件应 1 且报缺件，得到 %d · out=%q", rc, out)
	}
	// 重算 ⇒ 回 0
	if rc, out, errb := gapRun(t, "gap", "view", "--out", dir); rc != 0 {
		t.Fatalf("重算应 rc=0：%d %q %q", rc, out, errb)
	}
	if rc, out, _ := gapRun(t, "gap", "view", "--check"); rc != 0 {
		t.Fatalf("重算后 `--check` 应 0，得到 %d · out=%q", rc, out)
	}
}

// ④ 幂等：第二次生成零重写（sha 不变 · 状态 unchanged）；`--json` 一条视图一记录。
func TestGapViewIdempotent(t *testing.T) {
	dir, _ := gapViewsEnv(t, gapViewsFixture())
	if rc, _, errb := gapRun(t, "gap", "view", "--out", dir); rc != 0 {
		t.Fatalf("首跑应 0：%q", errb)
	}
	sha := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	before := sha(filepath.Join(dir, "缺口-积压.md"))
	rc, out, errb := gapRun(t, "gap", "view", "--out", dir)
	if rc != 0 || strings.Count(out, "未重写") != 3 {
		t.Fatalf("二跑应 3 件全部幂等命中，得到 %d · out=%q err=%q", rc, out, errb)
	}
	if after := sha(filepath.Join(dir, "缺口-积压.md")); after != before {
		t.Fatalf("幂等命中却改了字节：%s → %s", before, after)
	}
	rc, out, _ = gapRun(t, "gap", "view", "--check", "--json", "view,rows,status")
	if rc != 0 {
		t.Fatalf("`--check --json` 应 0，得到 %d · out=%q", rc, out)
	}
	var env struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--json` 解不开：%v · %q", err, out)
	}
	if len(env.Items) != 3 {
		t.Fatalf("`--json` 应 3 条视图记录，得到 %d", len(env.Items))
	}
	for _, it := range env.Items {
		if it["status"] != "match" {
			t.Fatalf("校验档 status 应 match，得到 %v", it["status"])
		}
	}
}

// ⑤ 脏账/缺账/借用档：三种「不给结论」的退码各就各位，且**一个视图件都不落**。
func TestGapViewRefusals(t *testing.T) {
	t.Run("脏账不产视图 rc=1", func(t *testing.T) {
		dir, _ := gapViewsEnv(t, []map[string]any{
			gapViewsRec("GAP-20260101-001", "仍缺", "P1", "2026-10-01T00:00:00+08:00", nil),
			gapViewsRec("GAP-20260101-002", "已归档", "P1", "2026-10-02T00:00:00+08:00", nil),
		})
		rc, out, errb := gapRun(t, "gap", "view", "--out", dir)
		if rc != 1 || !strings.Contains(errb, "越界") {
			t.Fatalf("脏账应 1 且点名越界，得到 %d · out=%q err=%q", rc, out, errb)
		}
		for _, n := range []string{"缺口-积压.md", "缺口-趋势.tsv", "决定-不做.md"} {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				t.Fatalf("脏账不该落任何视图件，却落了 %s", n)
			}
		}
	})
	t.Run("账不在盘上 rc=8", func(t *testing.T) {
		dir, _, _ := gapEnv(t)
		t.Setenv("ZERG_GAP_LEDGER_BORROW", "")
		rc, out, _ := gapRun(t, "gap", "view", "--out", dir)
		if rc != 8 {
			t.Fatalf("账不在应 8，得到 %d · out=%q", rc, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "缺口-积压.md")); err == nil {
			t.Fatalf("账不在时不许落视图件")
		}
	})
	t.Run("借用档 rc=2 且零落件", func(t *testing.T) {
		dir, ledger := gapViewsEnv(t, gapViewsFixture())
		other := t.TempDir()
		borrowed := filepath.Join(other, "zerg-cli-gaps.jsonl")
		b, _ := os.ReadFile(ledger)
		if err := os.WriteFile(borrowed, b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZERG_GAP_LEDGER_BORROW", borrowed)
		rc, out, errb := gapRun(t, "gap", "view", "--out", dir)
		if rc != 2 || !strings.Contains(errb, "只读借用档") {
			t.Fatalf("借用档应 2 且自报，得到 %d · out=%q err=%q", rc, out, errb)
		}
		if _, err := os.Stat(filepath.Join(dir, "缺口-积压.md")); err == nil {
			t.Fatalf("借用档旁不许落视图件")
		}
		if _, err := os.Stat(filepath.Join(other, "缺口-积压.md")); err == nil {
			t.Fatalf("借用档不许在借源旁落件")
		}
	})
}

// ⑥ `gap ls`：缺省只列未闭 · `--all` 全量 · 同给 `--state` ⇒ 2。
func TestGapLsDefaultOpenOnly(t *testing.T) {
	_, _ = gapViewsEnv(t, gapViewsFixture())
	rc, out, errb := gapRun(t, "gap", "ls")
	if rc != 0 {
		t.Fatalf("缺省 `gap ls` 应 rc=0，得到 %d · err=%q", rc, errb)
	}
	if !strings.Contains(out, "缺省只看未闭") || !strings.Contains(out, "全量加 `--all`") {
		t.Fatalf("缺省档首行没自报范围（✗ 静默收窄）：%q", strings.SplitN(out, "\n", 2)[0])
	}
	for _, id := range []string{"GAP-20260101-001", "GAP-20260101-002", "GAP-20260101-006"} {
		if !strings.Contains(out, id) {
			t.Fatalf("缺省档漏了未闭条 %s：\n%s", id, out)
		}
	}
	for _, id := range []string{"GAP-20260101-003", "GAP-20260101-004", "GAP-20260101-005"} {
		if strings.Contains(out, id) {
			t.Fatalf("缺省档混进了已闭条 %s：\n%s", id, out)
		}
	}
	// 人面口径：账内 6 条 · 命中 3 条
	if !strings.Contains(strings.SplitN(out, "\n", 2)[0], "账内 6 条") {
		t.Fatalf("缺省档「账内总数」应写 6（不是筛选后的 3）：%q", strings.SplitN(out, "\n", 2)[0])
	}

	// --json：ids = 未闭三态（仍缺/已立项/回归）
	rc, out, _ = gapRun(t, "gap", "ls", "--json", "id,state")
	if rc != 0 {
		t.Fatalf("缺省 `--json` 应 0，得到 %d", rc)
	}
	if !strings.Contains(out, `"total":3`) || !strings.Contains(out, `"hits":3`) {
		t.Fatalf("缺省档 meta 应 total=3 hits=3（total = 真命中数，不是账内总数）：%q", out)
	}

	// --all：全量 6 条
	rc, out, _ = gapRun(t, "gap", "ls", "--all", "--json", "id,state")
	if rc != 0 {
		t.Fatalf("`--all` 应 0，得到 %d", rc)
	}
	var env struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--all --json` 解不开：%v", err)
	}
	if len(env.Items) != 6 {
		t.Fatalf("`--all` 应 6 条全量，得到 %d", len(env.Items))
	}
	// `--all` 不再附「缺省只看未闭」的自报
	if strings.Contains(out, `"state":["仍缺"`) {
		t.Fatalf("`--all` 不该再带缺省未闭的 query 回显：%q", out)
	}

	// 同给 ⇒ 用法错 2（两种意图，不静默取其一）
	rc, out, errb = gapRun(t, "gap", "ls", "--all", "--state", "已解")
	if rc != 2 || !strings.Contains(errb, "不许同给") {
		t.Fatalf("`--all --state` 应 2 且点名矛盾，得到 %d · out=%q err=%q", rc, out, errb)
	}
}

// ⑦ `gap view` 用法错：`--json` 空字段 ⇒ 2（本族口径），且不落件。
func TestGapViewJSONFieldsRequired(t *testing.T) {
	dir, _ := gapViewsEnv(t, gapViewsFixture())
	rc, out, errb := gapRun(t, "gap", "view", "--json", "")
	if rc != 2 || !strings.Contains(errb, "可选字段") {
		t.Fatalf("空 `--json` 应 2 且列可选字段，得到 %d · out=%q err=%q", rc, out, errb)
	}
	if _, err := os.Stat(filepath.Join(dir, "缺口-积压.md")); err == nil {
		t.Fatalf("用法错时不许落件")
	}
}

// TestGapViewDefaultWritesNothing —— ★ 2026-12-10（Mr2109 拍 A · 门131 破承诺 A）：
// 裸跑 `gap view` **一个字节都不许落**（视图命令不是写面）；只有显式 `--write` 才落件。
func TestGapViewDefaultWritesNothing(t *testing.T) {
	dir, _ := gapViewsEnv(t, gapViewsFixture())
	rc, out, errb := gapRun(t, "gap", "view")
	if rc != 0 {
		t.Fatalf("裸跑 `gap view` 应 rc=0（只报计划），得到 %d · out=%q err=%q", rc, out, errb)
	}
	for _, name := range []string{"缺口-积压.md", "缺口-趋势.tsv", "决定-不做.md"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			t.Fatalf("裸跑不许落件，却写了 %s（%d B）", name, len(b))
		}
	}
	if !strings.Contains(out, "待写") {
		t.Fatalf("裸跑应报「待写」计划，实际输出：%q", out)
	}
}
