package main

// 缺口账 qid 结构面 —— 四组必测（2026-11-05 · `gap backfill-qid`）：
//
//	① `--check` 零写（盘上字节不变 + 审计零行）
//	② 幂等二跑（第二发 changed=0 · sha 同值 · 审计仍 1 行）
//	③ 冲突拒执（同 qid 指两条 ⇒ rc=14 · 一行不写）
//	④ 守门（水位之后入账的新缺口缺 qid ⇒ rc=1 且点名）
//
// 另加 ⑤ 字段面逐行对拍：写后那一行 = 原行**只**多出 `qid`/`qid_source` 两键。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// qidBFMap —— 落一张表件（**另一处**临时目录 ⇒ 证明表是外部件，不是账旁的隐式约定）。
func qidBFMap(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "map.tsv")
	body := "# qid\tgap_id\t来源\n" + strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("落表件失败：%v", err)
	}
	return p
}

func qidBFBytes(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}
	return string(b)
}

func qidBFAuditCount(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(editAuditPath())
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("读审计失败：%v", err)
	}
	return len(strings.Split(strings.TrimRight(string(b), "\n"), "\n"))
}

const qidBFRowA = `{"id":"GAP-20261001-1","fp":"fpA","symptom":"甲症状","handmade":"甲手记","impact":"文档面","prio":"P2","state":"仍缺","want_family":"zerg","want_action":"act-a","repro_cmd":"zerg help","verify_cmd":"zerg help","found_at":"2026-10-01T10:00:00+08:00","unit":"无件(命令面)","module":"无件","unit_source":"hand"}`

const qidBFRowB = `{"id":"GAP-20261001-2","fp":"fpB","symptom":"乙症状","handmade":"乙手记","impact":"文档面","prio":"P2","state":"仍缺","want_family":"zerg","want_action":"act-b","repro_cmd":"zerg help","verify_cmd":"zerg help","found_at":"2026-10-01T11:00:00+08:00"}`

// ① `--check`：只读核对 —— 账一个字节不变、审计零行（**本单的门槛**：核对不许顺手写）。
func TestGapBackfillQidCheckWritesNothing(t *testing.T) {
	ledger := gapQIDTestSeed(t, qidBFRowA, qidBFRowB)
	before := qidBFBytes(t, ledger)
	mp := qidBFMap(t, "Q-1\tGAP-20261001-1\tZerg-docs/缺口总账.md#甲")

	rc, out, errs := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--check")
	if rc != exitOK {
		t.Fatalf("--check 要退 0（干净账），得到 rc=%d\nstdout=%s\nstderr=%s", rc, out, errs)
	}
	if got := qidBFBytes(t, ledger); got != before {
		t.Fatalf("--check 改了账（零写破）：before=%d B after=%d B", len(before), len(got))
	}
	if n := qidBFAuditCount(t); n != 0 {
		t.Fatalf("--check 写了审计 %d 行（零副作用破）", n)
	}
	if !strings.Contains(out, "本次可回填: 1 行") {
		t.Fatalf("--check 没报「本次可回填 1 行」：%s", out)
	}
	if !strings.Contains(out, "前后 sha256 同值") {
		t.Fatalf("--check 没自报零写：%s", out)
	}
}

// ② 幂等：第一发真写；第二发 changed=0、账 sha 同值、审计不再增行。
func TestGapBackfillQidIdempotentSecondRun(t *testing.T) {
	ledger := gapQIDTestSeed(t, qidBFRowA, qidBFRowB)
	mp := qidBFMap(t, "Q-1\tGAP-20261001-1\tZerg-docs/缺口总账.md#甲")

	rc, out, errs := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--yes")
	if rc != exitOK {
		t.Fatalf("第一发要退 0，得到 rc=%d\nstdout=%s\nstderr=%s", rc, out, errs)
	}
	first := qidBFBytes(t, ledger)
	if !strings.Contains(first, `"qid":"Q-1"`) {
		t.Fatalf("第一发没把 qid 落进账：%s", first)
	}
	sha1 := sha256Of([]byte(first))

	rc2, out2, errs2 := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--yes")
	if rc2 != exitOK {
		t.Fatalf("第二发要退 0（幂等命中），得到 rc=%d\nstdout=%s\nstderr=%s", rc2, out2, errs2)
	}
	if !strings.Contains(out2, "新增 0 行改动") {
		t.Fatalf("第二发没报 changed=0：%s", out2)
	}
	if got := sha256Of([]byte(qidBFBytes(t, ledger))); got != sha1 {
		t.Fatalf("第二发改了账（幂等破）：sha256 %s → %s", sha1, got)
	}
	if n := qidBFAuditCount(t); n != 1 {
		t.Fatalf("两发写面审计应恰 1 行（第二发零写），得到 %d 行", n)
	}
}

// ③ 冲突拒执：同一 qid 指两条 ⇒ rc=14、一行不写、审计零行、判词点名那一号。
func TestGapBackfillQidConflictRefuses(t *testing.T) {
	ledger := gapQIDTestSeed(t, qidBFRowA, qidBFRowB)
	before := qidBFBytes(t, ledger)
	mp := qidBFMap(t, "Q-9\tGAP-20261001-1", "Q-9\tGAP-20261001-2")

	rc, out, errs := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--yes")
	if rc != exitConflict {
		t.Fatalf("同 qid 指两条要退 %d（冲突），得到 rc=%d\nstdout=%s\nstderr=%s", exitConflict, rc, out, errs)
	}
	if got := qidBFBytes(t, ledger); got != before {
		t.Fatalf("冲突档仍写了账（拒执破）")
	}
	if n := qidBFAuditCount(t); n != 0 {
		t.Fatalf("冲突档写了审计 %d 行（拒执破）", n)
	}
	if !strings.Contains(errs, "同 qid Q-9 指两条") {
		t.Fatalf("冲突判词没点名 Q-9：%s", errs)
	}
}

// ④ 守门：水位（回填前沿 = 已带 qid 行的最大日期）之后入账、且表件没覆盖的新缺口 ⇒ rc=1 点名；
// 把水位推到它之后 ⇒ rc=0。存量缺号（水位之前）不判红。
func TestGapBackfillQidGuardBlocksNewGapWithoutQID(t *testing.T) {
	old := strings.Replace(qidBFRowA, `"found_at"`, `"qid":"Q-1","found_at"`, 1)
	neu := strings.Replace(qidBFRowB, "GAP-20261001-2", "GAP-20261105-1", 1)
	_ = gapQIDTestSeed(t, old, neu)
	mp := qidBFMap(t, "Q-1\tGAP-20261001-1") // 只够老那条（幂等），新那条没人管

	rc, out, errs := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--check")
	if rc != exitFail {
		t.Fatalf("新缺口缺 qid 要退 %d（守门命中），得到 rc=%d\nstdout=%s\nstderr=%s", exitFail, rc, out, errs)
	}
	if !strings.Contains(out, "GAP-20261105-1") {
		t.Fatalf("守门没点名新缺口 GAP-20261105-1：%s", out)
	}
	if !strings.Contains(out, "守门命中 : 1 条") {
		t.Fatalf("守门读数不对：%s", out)
	}

	rc2, out2, errs2 := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--check", "--since", "20261106")
	if rc2 != exitOK {
		t.Fatalf("水位推到新缺口之后要退 0，得到 rc=%d\nstdout=%s\nstderr=%s", rc2, out2, errs2)
	}
	if !strings.Contains(out2, "守门命中 : 0 条") {
		t.Fatalf("显式水位没盖住新缺口：%s", out2)
	}
}

// ⑤ 字段面逐行对拍：写后那一行 = 原行**只**多出 `,"qid":"Q-1","qid_source":"…"`（其余逐字节不变）。
func TestGapBackfillQidOnlyAddsTwoKeys(t *testing.T) {
	ledger := gapQIDTestSeed(t, qidBFRowA)
	mp := qidBFMap(t, "Q-1\tGAP-20261001-1\tZerg-docs/缺口总账.md#甲")

	rc, out, errs := gapQIDTestRun(t, "gap", "backfill-qid", "--source", mp, "--yes")
	if rc != exitOK {
		t.Fatalf("真写要退 0，得到 rc=%d\nstdout=%s\nstderr=%s", rc, out, errs)
	}
	want := strings.TrimSuffix(qidBFRowA, "}") + `,"qid":"Q-1","qid_source":"Zerg-docs/缺口总账.md#甲"}` + "\n"
	if got := qidBFBytes(t, ledger); got != want {
		t.Fatalf("字段面对拍不过：\n want=%q\n got =%q", want, got)
	}
	lines := gapQIDTestReadLines(t, ledger)
	if len(lines) != 1 {
		t.Fatalf("行数变了：%d", len(lines))
	}
}
