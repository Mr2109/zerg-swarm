// family_write_receipt_test.go —— 写面 **session 回执** 与只读对账命令 `fs receipt`。
//
// 四组判据（✗ 禁恒绿 —— 每一格都有相反的那一格）：
//
//	① `fs write` 真写后 ⇒ 回执行字段齐备（session/actor/file/双 sha/bytes）· 盘上 sha 与 `after` 对得上；
//	② `dev edit` 真写后 ⇒ **同形**一行（两条写面同一口径 · 不是各写一套）；
//	③ session 无记录 ⇒ `fs receipt` rc=0 **空表**（「没有」是有结论的，不是错）；
//	④ 写完之后件被改过 ⇒ `fs receipt` rc=1 且**点名该件**（成对：①③ 的绿不是「一律绿」）。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// wrSHA16 —— 回执行里的 sha 是 16 位缩写（全量 sha256 的前 16 位）。
func wrSHA16(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}

// wrReceiptLine —— 取 stderr 里**最后一条** `[WRITE]` 回执行（尾部一行那一枚）。
func wrReceiptLine(t *testing.T, errb string) string {
	t.Helper()
	var got string
	for _, ln := range strings.Split(errb, "\n") {
		if strings.HasPrefix(ln, "[WRITE] ") {
			got = ln
		}
	}
	if got == "" {
		t.Fatalf("stderr 里没有 `[WRITE] ` 回执行：%q", errb)
	}
	return got
}

// wrField —— 从回执行里取 `key=value` 一格（缺 ⇒ 返回 ok=false，让判据自己报，不猜空串）。
func wrField(line, key string) (string, bool) {
	for _, tok := range strings.Fields(line) {
		if strings.HasPrefix(tok, key+"=") {
			return strings.TrimPrefix(tok, key+"="), true
		}
	}
	return "", false
}

// wrAssertLine —— 一行回执的字段面判据（两条写面共用同一套断言 ⇒ 形状真是同一份）。
func wrAssertLine(t *testing.T, line, session, actor, file, before, after string, bytes int) {
	t.Helper()
	want := map[string]string{
		"session": session, "actor": actor, "file": file,
		"before": before, "after": after, "bytes": strconv.Itoa(bytes),
	}
	for k, v := range want {
		got, ok := wrField(line, k)
		if !ok {
			t.Errorf("回执行缺字段 %s：%q", k, line)
			continue
		}
		if got != v {
			t.Errorf("回执行 %s 不对：%q ≠ %q（整行 %q）", k, got, v, line)
		}
	}
}

// TestFsReceipt_FsWriteReceiptIsComplete —— 判据 ①。
func TestFsReceipt_FsWriteReceiptIsComplete(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	const session = "sess-receipt-01"
	const body = "第一行\n第二行\n"
	rel := filepath.Join("docs", "receipt-probe.txt")
	t.Setenv("ZERG_CHAT_SESSION", session)
	// GAP-20261030-03：回执签名密钥指进临时目录（✗ 不用 ~/.zerg 那把、也别在测试里造它）。
	t.Setenv("ZERG_EXEC_SIG_KEY", filepath.Join(t.TempDir(), "exec-receipt.key"))

	rc, out, errb := fsRunTest(t, repo, state, "write", rel, "--content", body, "--by", "夹具", "--yes")
	if rc != 0 {
		t.Fatalf("真写 ⇒ rc=0，得到 %d · stdout=%q stderr=%q", rc, out, errb)
	}
	// 新建件（写前不在盘）⇒ before=empty（不是空串的 sha256 —— 那会被读成「改前有个空件」）。
	wrAssertLine(t, wrReceiptLine(t, errb), session, "夹具", rel, "empty", wrSHA16(body), len(body))

	// GAP-20261030-03：这一行必须带**内核签名**（64 位 hex）。没有它 ⇒ 父代只能判 unsigned，
	// 也就分不出「内核发的」与「模型在正文里照着编的那一行」。
	line := wrReceiptLine(t, errb)
	if sig, ok := wrField(line, "sig"); !ok || len(sig) != 64 {
		t.Errorf("写面回执要带 64 位 hex 签名（sig=…）：%q", line)
	}
	if alg, ok := wrField(line, "sig_alg"); !ok || alg != "hmac-sha256" {
		t.Errorf("签名算法格要是 hmac-sha256：%q", line)
	}

	// 盘上现算与回执 `after` 必须逐字相同（回执不是「写完就不管了」）。
	disk, err := os.ReadFile(filepath.Join(repo, rel))
	if err != nil {
		t.Fatalf("读盘上件失败：%v", err)
	}
	sum := sha256.Sum256(disk)
	if got := hex.EncodeToString(sum[:])[:16]; got != wrSHA16(body) {
		t.Errorf("盘上 sha 与回执 after 对不上：%s", got)
	}

	// 只读对账：同一 session 的那一笔要判 `ok`。
	rc, out, errb = fsRunTest(t, repo, state, "receipt", "--session", session)
	if rc != 0 {
		t.Fatalf("receipt 全对得上 ⇒ rc=0，得到 %d · stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(out, "[RECEIPT] verdict=ok source=fs file="+rel) {
		t.Errorf("receipt 要列出这一笔并判 ok：%q", out)
	}
	if !strings.Contains(out, "对得上 1") {
		t.Errorf("汇总行要给出对得上的条数：%q", out)
	}
}

// TestFsReceipt_DevEditReceiptIsSameShape —— 判据 ②（两条写面**同一形状**）。
func TestFsReceipt_DevEditReceiptIsSameShape(t *testing.T) {
	repo, target := synthRepoForEdit(t)
	prop, state := t.TempDir(), t.TempDir()
	writeEditProposal(t, prop, "DEV-9101", target)
	sign := writeOperatorKey(t, state)
	const session = "sess-receipt-02"
	const before = "package main\n\n// 原件\n"
	const after = "package main\n\n// 被改后的内容\n"
	t.Setenv("ZERG_CHAT_SESSION", session)
	mustWrite(t, filepath.Join(state, "approvals", "dev_edit.json"),
		string(sign("dev_edit", target, "张三", "2026-09-22T00:00:00+08:00", "放行这一件"))+"\n")
	from := filepath.Join(t.TempDir(), "new.go")
	mustWrite(t, from, after)

	rc, out, errb := runDevEdit(t, repo, prop, state, "--proposal", "DEV-9101", "--file", target,
		"--from", from, "--by", "夹具作者", "--confirm="+hostnameOf(t), "--yes")
	if rc != 0 {
		t.Fatalf("真写 ⇒ rc=0，得到 %d · stdout=%q stderr=%q", rc, out, errb)
	}
	// 与 `fs write` 同一套断言（同一份形状 · 同一份取值口径）。
	wrAssertLine(t, wrReceiptLine(t, errb), session, "夹具作者", target, wrSHA16(before), wrSHA16(after), len(after))

	rc, rout, rerrb := fsRunTest(t, repo, state, "receipt", "--session", session)
	if rc != 0 {
		t.Fatalf("receipt 全对得上 ⇒ rc=0，得到 %d · stdout=%q stderr=%q", rc, rout, rerrb)
	}
	if !strings.Contains(rout, "[RECEIPT] verdict=ok source=dev file="+target) {
		t.Errorf("receipt 要按**同一形状**列出 dev edit 那一笔：%q", rout)
	}
	// 两条写面进的是同一份审计（不新造格式）⇒ 同一 session 的两笔都在。
	if !strings.Contains(rout, "proposal=DEV-9101") {
		t.Errorf("dev edit 那一笔要能回指提案件：%q", rout)
	}
}

// TestFsReceipt_UnknownSessionIsEmptyNotError —— 判据 ③。
func TestFsReceipt_UnknownSessionIsEmptyNotError(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	// 先落一笔别的 session 的写（证明「空表」是**筛出来的空**，不是审计件根本不存在）。
	t.Setenv("ZERG_CHAT_SESSION", "sess-receipt-other")
	rc, _, errb := fsRunTest(t, repo, state, "write", "a.txt", "--content", "x\n", "--by", "夹具", "--yes")
	if rc != 0 {
		t.Fatalf("先落一笔写失败：rc=%d stderr=%q", rc, errb)
	}

	rc, out, errb := fsRunTest(t, repo, state, "receipt", "--session", "sess-receipt-none")
	if rc != 0 {
		t.Fatalf("无记录 ⇒ rc=0（有结论的「没有」），得到 %d · stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(out, "无写面记录（0 条）") {
		t.Errorf("空表要明写「无写面记录（0 条）」：%q", out)
	}
	if strings.Contains(out, "[RECEIPT]") {
		t.Errorf("空表不该有数据行：%q", out)
	}

	// 缺 --session ⇒ 用法错（不是「空表」）。
	rc, _, errb = fsRunTest(t, repo, state, "receipt")
	if rc != 2 || !strings.Contains(errb, "--session") {
		t.Errorf("缺 --session ⇒ rc=2 且点名该旗标：rc=%d stderr=%q", rc, errb)
	}
}

// TestFsReceipt_RewriteOfSameFileSupersedesOlder —— 同一件在一个 session 里写两次：
// 只有**最后一次写**对盘上现算，更早的标 `superseded`（否则同件写两次必然误报 ⇒ 这个命令就没人敢用）。
func TestFsReceipt_RewriteOfSameFileSupersedesOlder(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	const session = "sess-receipt-04"
	rel := filepath.Join("docs", "twice.txt")
	t.Setenv("ZERG_CHAT_SESSION", session)

	for _, body := range []string{"第一版\n", "第二版\n"} {
		if rc, out, errb := fsRunTest(t, repo, state, "write", rel, "--content", body, "--by", "夹具", "--yes"); rc != 0 {
			t.Fatalf("第 %q 版写失败：rc=%d stdout=%q stderr=%q", body, rc, out, errb)
		}
	}
	rc, out, errb := fsRunTest(t, repo, state, "receipt", "--session", session)
	if rc != 0 {
		t.Fatalf("同一件写两次、盘上与末次一致 ⇒ rc=0（不许把前一次误报成不符）：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(out, "verdict=superseded") || !strings.Contains(out, "verdict=ok") {
		t.Errorf("要一条 superseded + 一条 ok：%q", out)
	}
	if !strings.Contains(out, "被后写覆盖 1") {
		t.Errorf("汇总行要给出被覆盖的条数：%q", out)
	}
}

// TestFsReceipt_TamperedFileFailsAndIsNamed —— 判据 ④（成对：前三条的绿不是「一律绿」）。
func TestFsReceipt_TamperedFileFailsAndIsNamed(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	const session = "sess-receipt-03"
	rel := filepath.Join("docs", "tamper.txt")
	t.Setenv("ZERG_CHAT_SESSION", session)

	rc, _, errb := fsRunTest(t, repo, state, "write", rel, "--content", "原样\n", "--by", "夹具", "--yes")
	if rc != 0 {
		t.Fatalf("先写一笔失败：rc=%d stderr=%q", rc, errb)
	}
	if rc, out, errb := fsRunTest(t, repo, state, "receipt", "--session", session); rc != 0 {
		t.Fatalf("写面未被改过时应 rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}

	// 盘上件被**绕过写面**改过（这正是回执要抓的那一格）。
	mustWrite(t, filepath.Join(repo, rel), "被人手改过\n")

	rc, out, errb := fsRunTest(t, repo, state, "receipt", "--session", session)
	if rc != 1 {
		t.Fatalf("盘上件被改过 ⇒ rc=1，得到 %d · stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(out, "[RECEIPT] verdict=mismatch") {
		t.Errorf("数据行要判 mismatch：%q", out)
	}
	if !strings.Contains(out, "不符 1") {
		t.Errorf("汇总行要给出不符条数：%q", out)
	}
	// rc=1 必须**点名**是哪一件（只给一个总数等于没给）。
	if !strings.Contains(errb, rel) || !strings.Contains(errb, "对不上") {
		t.Errorf("rc=1 要点名该件：%q", errb)
	}

	// 件被删掉也算「对不上」（不是「没有记录」）。
	if err := os.Remove(filepath.Join(repo, rel)); err != nil {
		t.Fatal(err)
	}
	rc, out, errb = fsRunTest(t, repo, state, "receipt", "--session", session)
	if rc != 1 || !strings.Contains(out, "verdict=missing") {
		t.Errorf("件不在盘 ⇒ rc=1 且判 missing：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
}
