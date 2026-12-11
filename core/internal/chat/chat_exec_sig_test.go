// chat_exec_sig_test.go —— GAP-20261030-03 的签名牙（四态：ok / bad / unsigned / 密钥缺失）。
//
// 病灶（实测 · 2026-11-04）：`[EXEC x-1a2b3c4d]` 只是随机短号，**没有密码学绑定** ⇒
// 「rc=0 · sha … · 已写 N 件」的整段假回执与真回执**逐字同形**，只能靠人肉比盘上 sha。
//
// 本文件钉四件事（每条都能靠「改一处实现」变红）：
//
//	① 真回执（内核签的）⇒ ok —— 且 argv 原文在场时摘要必须自洽；
//	② 改一个字节（rc / stdout_sha256 / argv）⇒ bad —— 且判据名要**点名是哪一格**；
//	③ 旧回执（没有 `[SIG …]` 行）⇒ unsigned —— ✗ 不许当成 ok；
//	④ 密钥缺失 ⇒ 取密钥报错（CLI 侧据此退 8）· 签名面按需生成 0600 且**不覆盖**既有密钥。
package chat

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// execSigTestKey —— 每个用例一把自己的密钥（落 t.TempDir，不碰真机 `~/.zerg`）。
func execSigTestKey(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "exec-receipt.key")
	t.Setenv(ExecSigKeyEnv, p)
	return p
}

// execSigReceiptText —— 造一段**与内核真实产出逐字同形**的回执（rc 行 · EXEC 行 · SIG 行 · 正文）。
func execSigReceiptText(t *testing.T, argv []string, rc int, stdout, execID string) string {
	t.Helper()
	sigLine, err := ExecReceiptSigLine(ZergCmdToolName, argv, rc, sha256HexOf(stdout), execID, time.Date(2026, 11, 4, 15, 20, 11, 0, time.UTC))
	if err != nil {
		t.Fatalf("签名面应当可用（密钥刚生成）：%v", err)
	}
	var b strings.Builder
	b.WriteString("rc=" + strconv.Itoa(rc) + "\n")
	b.WriteString("[EXEC " + execID + "] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它，没带即视为未取证\n")
	b.WriteString(sigLine + "\n")
	b.WriteString("--- stdout ---\n")
	b.WriteString(stdout)
	return b.String()
}

// TestExecReceiptSignedVerifiesOK —— ① 真回执 ⇒ ok（且不是靠「有 SIG 行」蒙过去的：
// 同一段只要有一个字段变，就必红 —— 见下面两条反控）。
func TestExecReceiptSignedVerifiesOK(t *testing.T) {
	execSigTestKey(t)
	txt := execSigReceiptText(t, []string{"zerg", "gap", "show", "GAP-20261030-03"}, 0,
		"已写 2 件 · sha 2fa251c62571ea2e → db01d92e4d372b28\n", "x-1a2b3c4d")
	key, err := LoadExecSigKey() // 签名面刚生成的那把（用例里不许碰真机 `~/.zerg`）
	if err != nil {
		t.Fatalf("读密钥失败：%v", err)
	}
	rs := ExtractExecReceipts(txt, "3489", "assistant")
	if len(rs) != 1 {
		t.Fatalf("应抽出 1 条回执，实得 %d 条\n原文：\n%s", len(rs), txt)
	}
	if !rs[0].HasSig {
		t.Fatalf("签名行没被认出来（解析器与产出面脱节）\n原文：\n%s", txt)
	}
	if st, d := VerifyExecReceipt(rs[0], key); st != ExecReceiptOK {
		t.Fatalf("真回执必须 ok，实得 state=%s detail=%s", st, d)
	}
	// argv 原文在场且完整 ⇒ 摘要自洽（不然「argv 绑死」只是句空话）。
	if rs[0].ArgvShown == "" || strings.HasSuffix(rs[0].ArgvShown, "…") {
		t.Fatalf("短 argv 应当整段出示（实得 %q）", rs[0].ArgvShown)
	}
}

// TestExecReceiptTamperIsBad —— ② 改一个字节 ⇒ bad，且**点名**改的是哪一格。
//
// 三刀：rc 行（模型最爱改的那格）· 签名里的 stdout_sha256（假 sha 的来源）· argv（换一条命令冒充）。
func TestExecReceiptTamperIsBad(t *testing.T) {
	execSigTestKey(t)
	base := execSigReceiptText(t, []string{"zerg", "gap", "show", "GAP-1"}, 0, "ok\n", "x-1a2b3c4d")
	key, err := LoadExecSigKey()
	if err != nil {
		t.Fatalf("读密钥失败：%v", err)
	}
	cases := []struct {
		name   string
		mutate func(string) string
		want   string
	}{
		{"改 rc（rc=0 → rc=1）", func(s string) string { return strings.Replace(s, "rc=0\n", "rc=1\n", 1) }, "rc_mismatch"},
		{"改 stdout_sha256 一位", func(s string) string {
			// 只改签名行里的那一格（第一处 `stdout_sha256=` 是签名行里的）
			i := strings.Index(s, "stdout_sha256=")
			if i < 0 {
				t.Fatalf("回执里没有 stdout_sha256 字段")
			}
			j := i + len("stdout_sha256=")
			flip := byte('0')
			if s[j] == '0' {
				flip = '1'
			}
			return s[:j] + string(flip) + s[j+1:]
		}, "hmac_mismatch"},
		{"改 argv（换一条命令）", func(s string) string {
			return strings.Replace(s, `argv=["zerg","gap","show","GAP-1"]`, `argv=["zerg","gap","show","GAP-2"]`, 1)
		}, "argv_mismatch"},
		{"改 exec_id（签名行与凭据行对不上）", func(s string) string {
			return strings.Replace(s, "exec_id=x-1a2b3c4d", "exec_id=x-99999999", 1)
		}, "exec_id_mismatch"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutated := c.mutate(base)
			if mutated == base {
				t.Fatalf("这刀没切到东西（变异无效 ⇒ 用例是假绿）")
			}
			rs := ExtractExecReceipts(mutated, "3489", "assistant")
			if len(rs) != 1 {
				t.Fatalf("应抽出 1 条回执，实得 %d 条", len(rs))
			}
			st, d := VerifyExecReceipt(rs[0], key)
			if st != ExecReceiptBad {
				t.Fatalf("改过的回执必须 bad，实得 state=%s detail=%s", st, d)
			}
			if d != c.want {
				t.Fatalf("判据名不符：want=%s got=%s（判据名是机器面唯一可读的因）", c.want, d)
			}
		})
	}
}

// TestExecReceiptUnsignedNeverOK —— ③ 旧回执 / 模型自编的回执 ⇒ unsigned，**绝不是 ok**。
//
// 两段：旧格式（GAP-20261018-25 那代，压根没有签名行）· 模型整段编造（连 exec_id 都是自己编的）。
func TestExecReceiptUnsignedNeverOK(t *testing.T) {
	execSigTestKey(t)
	if _, err := EnsureExecSigKey(); err != nil { // 密钥在不在不该影响「unsigned 判 unsigned」
		t.Fatalf("备一把密钥：%v", err)
	}
	key, err := LoadExecSigKey()
	if err != nil {
		t.Fatalf("读密钥失败：%v", err)
	}
	old := "rc=0\n[EXEC x-1a2b3c4d] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它，没带即视为未取证\n--- stdout ---\n已写 1 件 · sha deadbeef\n"
	for name, txt := range map[string]string{
		"旧格式（无签名行）":     old,
		"模型自编（凭据号也是编的）": "rc=0\n[EXEC x-deadbeef] 已写 3 件\n--- stdout ---\n已写 3 件 · sha 1234\n",
	} {
		rs := ExtractExecReceipts(txt, "3470", "assistant")
		if len(rs) != 1 {
			t.Fatalf("%s：应抽出 1 条回执，实得 %d 条", name, len(rs))
		}
		st, d := VerifyExecReceipt(rs[0], key)
		if st != ExecReceiptUnsigned {
			t.Fatalf("%s：必须 unsigned（未签名 ≠ ok），实得 state=%s detail=%s", name, st, d)
		}
		if d != "" {
			t.Fatalf("%s：unsigned 不该带 bad 判据名（实得 %q）", name, d)
		}
	}
}

// TestExecSigKeyMissingIsErrorAndGeneratedIs0600 —— ④ 密钥面：
// 缺失 ⇒ 读密钥**报错**（CLI 据此退 8；✗ 不许返回空密钥）；签名面按需生成 0600；
// 已存在 ⇒ 复用（不覆盖 —— 覆盖等于把历史签全作废）。
func TestExecSigKeyMissingIsErrorAndGeneratedIs0600(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k", "exec-receipt.key")
	t.Setenv(ExecSigKeyEnv, p)

	k, err := LoadExecSigKey()
	if err == nil || len(k) != 0 {
		t.Fatalf("密钥缺失时必须报错且**不返回密钥**（防降级成空密钥），实得 err=%v len=%d", err, len(k))
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("「没有密钥」要能与「密钥坏了」分辨（errors.Is fs.ErrNotExist），实得 %v", err)
	}

	k1, err := EnsureExecSigKey()
	if err != nil {
		t.Fatalf("签名面应当按需生成密钥：%v", err)
	}
	if len(k1) < execSigKeyMinBytes {
		t.Fatalf("生成的密钥太短：%d 字节", len(k1))
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatalf("密钥件没落盘：%v", err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("密钥件权限必须是 0600，实得 %#o", perm)
	}
	k2, err := EnsureExecSigKey()
	if err != nil {
		t.Fatalf("二次取密钥失败：%v", err)
	}
	if string(k1) != string(k2) {
		t.Fatalf("密钥被覆盖了（历史签名会整批作废）")
	}
	// 换了密钥签的回执，用旧密钥验 ⇒ bad（密钥就是信任根）。
	sigLine, err := ExecReceiptSigLine(ZergCmdToolName, []string{"zerg", "help"}, 0, sha256HexOf("x"), "x-1a2b3c4d", time.Now())
	if err != nil {
		t.Fatalf("签名失败：%v", err)
	}
	rs := ExtractExecReceipts("rc=0\n[EXEC x-1a2b3c4d] …\n"+sigLine+"\n--- stdout ---\nx\n", "1", "tool")
	if len(rs) != 1 {
		t.Fatalf("应抽出 1 条回执，实得 %d 条", len(rs))
	}
	other := make([]byte, 32)
	for i := range other {
		other[i] = byte(i + 7)
	}
	if st, d := VerifyExecReceipt(rs[0], other); st != ExecReceiptBad || d != "hmac_mismatch" {
		t.Fatalf("拿别的密钥验必须 bad/hmac_mismatch，实得 state=%s detail=%s", st, d)
	}
}

// TestChatZergCommandReceiptIsSigned —— 真跑一条虫族命令，**产出面**的回执必须自带可验的签名。
//
// 这是四态之外的那一条真火腿：前面三条都是「拿手搓的回执喂验签器」，这一条走
// `ChatZergCommand` 的**真产出路径**（真二进制 · 真 rc · 真 stdout）⇒ 签名面/解析面/验签面
// 三处若有一处口径漂了（比如签名行插错位置、执行器没带上 argv），这里必红。
func TestChatZergCommandReceiptIsSigned(t *testing.T) {
	execSigTestKey(t)
	if _, err := zergBinaryPath(); err != nil {
		t.Skipf("跳过（本机没有 zerg 可执行件）：%v", err)
	}
	res := ExecuteChatTool(ZergCmdToolName, map[string]any{"command": "zerg version"}, ChatToolsWorkDir)
	if res.Error != "" {
		t.Fatalf("zerg version 执行失败：%s", res.Error)
	}
	rs := ExtractExecReceipts(res.Content, "0", "tool")
	if len(rs) != 1 {
		t.Fatalf("回执应恰好 1 条，实得 %d 条\n原文：%.600s", len(rs), res.Content)
	}
	if !rs[0].HasSig {
		t.Fatalf("真回执没有 `[SIG …]` 行 ⇒ 签名没接进产出面\n原文：%.600s", res.Content)
	}
	key, err := LoadExecSigKey()
	if err != nil {
		t.Fatalf("读密钥失败：%v", err)
	}
	if st, d := VerifyExecReceipt(rs[0], key); st != ExecReceiptOK {
		t.Fatalf("真回执必须 ok，实得 state=%s detail=%s\n原文：%.600s", st, d, res.Content)
	}
	t.Logf("真回执样例：\n%.700s", res.Content)
	// 关键回归面：**rc= 仍然是首行**、`[EXEC …]` 仍在第二位（既有契约一字不动）。
	if !strings.HasPrefix(res.Content, "rc=0\n[EXEC x-") {
		t.Fatalf("回执头部契约被破坏（应以 `rc=0` + `[EXEC x-…]` 起头）：%.200s", res.Content)
	}
}
