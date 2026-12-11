// family_write_receipt_sig_test.go —— 写面回执的**内核签名**（缺口 GAP-20261030-03）。
//
// 病：`[WRITE] session=… file=… before=… after=… bytes=…` 只是几格自述 —— 模型在正文里
// 逐字写出同形的一行（含编造的 sha / 字节数），父代没有机制分辨「内核发的」与「模型写的」。
//
// 本件钉四组判据（每一格都有相反的那一格，✗ 禁恒绿）：
//
//	① 内核发的行 ⇒ ok（同一把密钥重算对得上）；换一把密钥 ⇒ bad（签名真绑密钥，不是「格式对就过」）；
//	② 改一格（bytes / before）⇒ bad `hmac_mismatch`（改数字就验不过 —— 这正是本缺口的病）；
//	③ 掐掉签名面 ⇒ unsigned（旧历史 / 模型自己编的那一行都在这一档；✗ 不当 ok）；
//	④ 字段被删只剩一枚「合法」签 ⇒ bad `incomplete_receipt_fields`（成对：同样的造法**带全六格**时 ok，
//	   证明红的是「缺格」而不是造法本身）；
//	⑤ 密钥读不到 / 建不了 ⇒ 照旧落未签名那一行 ＋ 一行「未签名」提醒（✗ 不拦写、✗ 不假装签过）。
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// wrsKeyForTest —— 每例一把独立密钥（`ZERG_EXEC_SIG_KEY` 指进 t.TempDir()，✗ 不碰 ~/.zerg）。
func wrsKeyForTest(t *testing.T) []byte {
	t.Helper()
	t.Setenv(chat.ExecSigKeyEnv, filepath.Join(t.TempDir(), "exec-receipt.key"))
	key, err := chat.EnsureExecSigKey()
	if err != nil {
		t.Fatalf("造测试密钥失败：%v", err)
	}
	return key
}

// wrsEmit —— 走**生产那一处**渲染（`writeReceiptEmit`），返回它打出的整份输出（按行切开）。
func wrsEmit(t *testing.T) []string {
	t.Helper()
	var b bytes.Buffer
	writeReceiptEmit(&b, "sess-sig", "subagent:gapsweep-30", "core/x.go", false, "sha-before", "sha-after", 42)
	return strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
}

// TestWriteReceiptSig_OkTamperedUnsigned —— 判据 ①②③（三态各一格）。
func TestWriteReceiptSig_OkTamperedUnsigned(t *testing.T) {
	key := wrsKeyForTest(t)
	lines := wrsEmit(t)
	if len(lines) != 1 {
		t.Fatalf("签名成功时应当只打**一行**（✗ 不额外加行）：%q", lines)
	}
	line := lines[0]
	if !strings.Contains(line, " sig_alg=hmac-sha256 ") || !strings.Contains(line, " signed_at=") {
		t.Fatalf("回执行要带签名面（sig_alg / signed_at）：%q", line)
	}
	if state, why := verifyReceiptSignature(line, key); state != writeReceiptSigOK {
		t.Fatalf("内核自己发的行必须判 ok：state=%s why=%s line=%q", state, why, line)
	}

	// ② 改字节数 ⇒ 必须 bad（这一格就是缺口本身：模型伪造 sha / 字节数）。
	forged := strings.Replace(line, "bytes=42", "bytes=43", 1)
	if forged == line {
		t.Fatalf("夹具没改到 bytes 那一格：%q", line)
	}
	if state, why := verifyReceiptSignature(forged, key); state != writeReceiptSigBad || why != "hmac_mismatch" {
		t.Errorf("改 bytes ⇒ bad/hmac_mismatch，得到 state=%s why=%s", state, why)
	}
	// ② 改改前 sha ⇒ 同样 bad（不只盯字节数）。
	forged = strings.Replace(line, "before=sha-before", "before=sha-BEFORE", 1)
	if state, why := verifyReceiptSignature(forged, key); state != writeReceiptSigBad || why != "hmac_mismatch" {
		t.Errorf("改 before ⇒ bad/hmac_mismatch，得到 state=%s why=%s", state, why)
	}

	// ③ 掐掉签名面 ⇒ unsigned（✗ 不是 ok，✗ 也不是 bad）。
	head := line[:strings.Index(line, writeReceiptSigMark)]
	if state, _ := verifyReceiptSignature(head, key); state != writeReceiptSigUnsigned {
		t.Errorf("无签名行 ⇒ unsigned，得到 %s", state)
	}
	// ③ 不是写面回执的行 ⇒ bad/not_write_receipt（别把 [EXEC] 那类混进来）。
	if state, why := verifyReceiptSignature("[EXEC x-1a2b3c4d] rc=0", key); state != writeReceiptSigBad || why != "not_write_receipt" {
		t.Errorf("非回执行 ⇒ bad/not_write_receipt，得到 state=%s why=%s", state, why)
	}
	// ③ sig 后面再挂字 ⇒ sig_not_last（拼接伪造的口子）。
	if state, why := verifyReceiptSignature(line+" bytes=99", key); state != writeReceiptSigBad || why != "sig_not_last" {
		t.Errorf("sig 后挂字 ⇒ bad/sig_not_last，得到 state=%s why=%s", state, why)
	}
}

// TestWriteReceiptSig_WrongKeyIsBad —— 换一把密钥 ⇒ bad（签名真绑密钥，不是「格式对就算过」）。
func TestWriteReceiptSig_WrongKeyIsBad(t *testing.T) {
	wrsKeyForTest(t) // 第一把：签出这一行
	lines := wrsEmit(t)
	other := wrsKeyForTest(t) // 第二把：换成它来验
	if state, why := verifyReceiptSignature(lines[0], other); state != writeReceiptSigBad || why != "hmac_mismatch" {
		t.Errorf("换密钥验 ⇒ bad/hmac_mismatch，得到 state=%s why=%s", state, why)
	}
}

// TestWriteReceiptSig_MissingCellRejected —— 判据 ④（成对：同一造法带全六格 ⇒ ok）。
//
// 造法刻意用**真密钥**重算 MAC：这样唯一致红的原因只能是「缺了那一格字段」，
// ✗ 不是签名算错 —— 否则这条用例就成了「恒红/恒绿」的假牙。
func TestWriteReceiptSig_MissingCellRejected(t *testing.T) {
	key := wrsKeyForTest(t)
	build := func(head string) string {
		prefix := head + writeReceiptSigMark + writeReceiptSigAlg + " signed_at=" + time.Now().UTC().Format(time.RFC3339)
		return prefix + " sig=" + chat.ExecReceiptMAC(key, writeReceiptCanonical(prefix))
	}
	full := "[WRITE] session=s actor=a file=f before=empty after=x bytes=1"
	if state, why := verifyReceiptSignature(build(full), key); state != writeReceiptSigOK {
		t.Fatalf("正控（六格齐、真密钥签）必须 ok：state=%s why=%s", state, why)
	}
	missingActor := "[WRITE] session=s file=f before=empty after=x bytes=1"
	if state, why := verifyReceiptSignature(build(missingActor), key); state != writeReceiptSigBad || why != "incomplete_receipt_fields" {
		t.Errorf("缺 actor ⇒ bad/incomplete_receipt_fields，得到 state=%s why=%s", state, why)
	}
	// 算法格只认一种（别把 sha1 / md5 那类当成「同族」放行）。
	badAlg := "[WRITE] session=s actor=a file=f before=empty after=x bytes=1 sig_alg=sha1 signed_at=2026-11-05T00:00:00Z"
	if state, why := verifyReceiptSignature(badAlg+" sig="+strings.Repeat("0", 64), key); state != writeReceiptSigBad || why != "unsupported_sig_alg:sha1" {
		t.Errorf("别的算法 ⇒ bad/unsupported_sig_alg:sha1，得到 state=%s why=%s", state, why)
	}
}

// TestWriteReceiptSig_MissingKeyEmitsUnsignedLineButWritesNothingElse —— 判据 ⑤。
//
// 密钥落点的父目录是一个**普通件**（建不出目录）⇒ 签不出来：必须照旧打未签名那一行 ＋ 出声，
// ✗ 不许把写面拦下来，✗ 也不许打一枚验不过的假签。
func TestWriteReceiptSig_MissingKeyEmitsUnsignedLineButWritesNothingElse(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("造阻塞件失败：%v", err)
	}
	t.Setenv(chat.ExecSigKeyEnv, filepath.Join(blocker, "exec-receipt.key"))

	var b bytes.Buffer
	writeReceiptEmit(&b, "sess-x", "a", "f.go", true, "", "after", 7)
	out := b.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("签不出来 ⇒ 未签名那一行 ＋ 一行提醒（共两行），得到 %q", out)
	}
	if strings.Contains(lines[0], " sig=") {
		t.Errorf("签不出来时 ✗ 不许打假签：%q", lines[0])
	}
	if state, _ := verifyReceiptSignature(lines[0], []byte("dummy-key-16byte")); state != writeReceiptSigUnsigned {
		t.Errorf("未签名那一行只能验成 unsigned，得到 %s", state)
	}
	if !strings.Contains(lines[1], "未签名") {
		t.Errorf("第二行要出声「未签名」：%q", lines[1])
	}
}
