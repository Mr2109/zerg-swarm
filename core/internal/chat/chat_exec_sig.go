// chat_exec_sig.go —— 工具回执的**服务端签名**（缺口 GAP-20261030-03 · P2）。
//
// 病灶（实测 · 今晚多次撞上）：`[EXEC x-1a2b3c4d]` 只是一枚**随机 8 位 hex 短号**
// （`zergNewExecID`），没有任何密码学绑定 —— 谁都能写出「rc=0 · sha … · 已写 N 件」
// 一段与真回执**逐字同形**的文本。今晚识破伪造靠的是人肉比盘上 sha，不是机制。
//
// 本件补的就是这一层：内核发回执时用**本机密钥**对固定字段做 HMAC-SHA256，
// 回执里多一行 `[SIG …]`；验签面（`zerg chat verify`）逐条重算 —— 三态：
//
//	ok        签对得上（内核真发的）
//	bad       签对不上 / rc 自相矛盾 / 同一 exec_id 出现多次
//	unsigned  压根没有签名行（旧历史、或模型自己编的）
//
// ★ 三条硬口径：
//
//	① **只增不改**：老回执格式（`rc=N` / `[EXEC x-…]` / `--- stdout ---`）一个字节不动，
//	   `[SIG …]` 是**新增的第三行**；旧消息因此天然是 `unsigned`（✗ 不回填、✗ 不当 ok）。
//	② **密钥缺失不降级**：签名面**按需生成本机密钥**（0600，`~/.zerg/exec-receipt.key`）；
//	   验签面读不到密钥 ⇒ 退 8（`blocked`），**✗ 不默认空密钥**、✗ 不把「验不了」当「过了」。
//	③ **签名不绑正文**（故意）：`chat show` 走的 `normalizeChatContent` 会把正文里的字面
//	   `\n` / `\"` 还原（`core/internal/api/chat_handlers.go:1121`）⇒ 拿服务端回的正文复算
//	   正文字节必然漂移，绑定正文会**稳定误报 bad**。签名绑的是「内核发过的那些**数字**」：
//	   rc / stdout_sha256 / argv_sha256 / exec_id / signed_at —— 这正是被编造的那几个值。
//	   正文与 sha 的一致性由读的人自己复核（本机复算 sha 与回执里的 stdout_sha256 比）。
package chat

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// ExecSigAlg — 唯一算法的名字（进 `sig_alg` 字段；验签只认这一种，别的一律 bad）。
	ExecSigAlg = "hmac-sha256"
	// ExecSigKeyEnv — 密钥落点的覆盖旋钮（测试 / 多机部署用；缺省 `~/.zerg/exec-receipt.key`）。
	ExecSigKeyEnv = "ZERG_EXEC_SIG_KEY"
	// execSigKeyFile — 缺省密钥件名（落在 `~/.zerg/` 下 · 0600）。
	execSigKeyFile = "exec-receipt.key"
	// execSigKeyMinBytes — 密钥最短字节数（16 = 128 位；短于此的件按「不合规」拒，✗ 不凑合用）。
	execSigKeyMinBytes = 16
)

// ExecSigKeyPath —— 本机回执签名密钥的落点（env 覆盖 ＞ `~/.zerg/exec-receipt.key`）。
func ExecSigKeyPath() string {
	if v := strings.TrimSpace(os.Getenv(ExecSigKeyEnv)); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".zerg", execSigKeyFile)
}

// LoadExecSigKey —— 读密钥；**读不到 / 解不开 / 太短 ⇒ 错误**（✗ 绝不返回空密钥）。
//
// 错误带 `%w` 包住底层错误 ⇒ 调用方可 `errors.Is(err, fs.ErrNotExist)` 分辨「没有」与「坏了」。
// 权限不是安全边界（文件在用户家里），但如果他人可读，**出声**一次（不拒）：
// 悄悄用一把别人读得到的密钥签「服务端回执」等于自欺。
func LoadExecSigKey() ([]byte, error) {
	p := ExecSigKeyPath()
	if p == "" {
		return nil, fmt.Errorf("找不到回执签名密钥落点（HOME 不可用且未设 %s）", ExecSigKeyEnv)
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, fmt.Errorf("读不到回执签名密钥 %s：%w", p, err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		fmt.Fprintf(os.Stderr, "⚠ 回执签名密钥 %s 权限 %#o（他人可读）——建议 `chmod 600`\n", p, st.Mode().Perm())
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("读不到回执签名密钥 %s：%w", p, err)
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, fmt.Errorf("回执签名密钥 %s 不是 hex（坏了，别凑合用）：%w", p, err)
	}
	if len(k) < execSigKeyMinBytes {
		return nil, fmt.Errorf("回执签名密钥 %s 只有 %d 字节（< %d）——重生成，✗ 不拿短密钥签",
			p, len(k), execSigKeyMinBytes)
	}
	return k, nil
}

// EnsureExecSigKey —— 读密钥；缺失则**当场生成**（32 字节 CSPRNG · 0600 · O_EXCL 防并发覆盖）。
//
// 只在**签名面**用：回执得有签可发。验签面一律 `LoadExecSigKey`（缺失 ⇒ 8），
// 否则「验证」会把「没有密钥」悄悄变成「新生成一把 ⇒ 谁都验不过」。
func EnsureExecSigKey() ([]byte, error) {
	k, err := LoadExecSigKey()
	if err == nil {
		return k, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return generateExecSigKey(ExecSigKeyPath())
}

// generateExecSigKey —— 生成并落盘（O_EXCL：两路并发时后到者**读**先建好的那把，不覆盖）。
func generateExecSigKey(p string) ([]byte, error) {
	if p == "" {
		return nil, fmt.Errorf("找不到回执签名密钥落点（HOME 不可用且未设 %s）", ExecSigKeyEnv)
	}
	if dir := filepath.Dir(p); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("建不了密钥目录 %s：%w", dir, err)
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("取不到 CSPRNG 随机（%v）——✗ 不用可预测密钥签回执", err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return LoadExecSigKey() // 并发：别人先建好了 ⇒ 用那一把（回执签名必须全机同一把）
		}
		return nil, fmt.Errorf("建不了密钥件 %s：%w", p, err)
	}
	_, werr := f.WriteString(hex.EncodeToString(buf) + "\n")
	cerr := f.Close()
	if werr != nil {
		return nil, fmt.Errorf("写密钥件 %s 失败：%w", p, werr)
	}
	if cerr != nil {
		return nil, fmt.Errorf("收尾密钥件 %s 失败：%w", p, cerr)
	}
	_ = os.Chmod(p, 0o600) // 显式再说一次（umask 挡不住显式 600，但读的人别看走眼）
	return buf, nil
}

// ExecArgvSHA256 —— argv 的规范 sha256（argv 以 JSON 数组入签：带空格的参数不会被拼串拼糊）。
func ExecArgvSHA256(argv []string) string {
	if argv == nil {
		argv = []string{}
	}
	b, err := json.Marshal(argv)
	if err != nil { // []string 不会失败；fail-closed：给空串 ⇒ 这一条不签（调用方按无签处理）
		return ""
	}
	return sha256HexOf(string(b))
}

// ExecReceiptCanonical —— 签名覆盖面的**唯一真源**：固定字段、固定顺序、`k=v` 逐行、以 `\n` 收尾。
//
// 顺序（改一个字节都要两边一起改，且**旧签全部作废**）：
//
//	tool → argv_sha256 → rc → stdout_sha256 → exec_id → signed_at
//
// 为什么 argv 走 sha256 而不是原文：`zerg fs write --replace-inline <补丁JSON>` 的载荷动辄
// 数千字节 ⇒ 原文进回执会把模型上下文吃掉（回执上限 8KB）。argv_sha256 与原文一样**绑死**
// 参数（改一个字节 argv_sha 就变），只是不重复占版面；回执里另附 ≤200 字的原文便于人读。
func ExecReceiptCanonical(tool, argvSHA string, rc int, stdoutSHA, execID, signedAt string) string {
	var b strings.Builder
	b.WriteString("tool=" + tool + "\n")
	b.WriteString("argv_sha256=" + argvSHA + "\n")
	b.WriteString("rc=" + strconv.Itoa(rc) + "\n")
	b.WriteString("stdout_sha256=" + stdoutSHA + "\n")
	b.WriteString("exec_id=" + execID + "\n")
	b.WriteString("signed_at=" + signedAt + "\n")
	return b.String()
}

// ExecReceiptMAC — 对规范串求 HMAC-SHA256（hex 小写）。
func ExecReceiptMAC(key []byte, canonical string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(canonical))
	return hex.EncodeToString(m.Sum(nil))
}

// ExecReceiptSigLine — 渲染回执行（`[SIG …]`，**单行**，紧跟 `[EXEC …]` 之后）。
//
// 字段：`sig_alg` `tool` `rc` `exec_id` `signed_at` `stdout_sha256` `argv_sha256` `sig`，
// 末尾**可选** `argv=<JSON 原文>`（>200 字裁断并加省略号；裁剪只影响人读，不影响验签）。
func ExecReceiptSigLine(tool string, argv []string, rc int, stdoutSHA, execID string, at time.Time) (string, error) {
	if strings.TrimSpace(stdoutSHA) == "" {
		return "", fmt.Errorf("stdout_sha256 为空 ⇒ 不签（空摘要等于没绑正文）")
	}
	if strings.TrimSpace(execID) == "" {
		return "", fmt.Errorf("exec_id 为空 ⇒ 不签")
	}
	argvSHA := ExecArgvSHA256(argv)
	if argvSHA == "" {
		return "", fmt.Errorf("argv 摘要算不出来 ⇒ 不签")
	}
	key, err := EnsureExecSigKey()
	if err != nil {
		return "", err
	}
	signedAt := at.UTC().Format(time.RFC3339)
	mac := ExecReceiptMAC(key, ExecReceiptCanonical(tool, argvSHA, rc, stdoutSHA, execID, signedAt))
	var b strings.Builder
	fmt.Fprintf(&b, "[SIG] sig_alg=%s tool=%s rc=%d exec_id=%s signed_at=%s stdout_sha256=%s argv_sha256=%s sig=%s",
		ExecSigAlg, tool, rc, execID, signedAt, stdoutSHA, argvSHA, mac)
	if shown := execArgvShown(argv); shown != "" {
		b.WriteString(" argv=" + shown)
	}
	return b.String(), nil
}

// execArgvShown — 回执里给人看的 argv 原文（JSON 数组；>200 字截断）。
func execArgvShown(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	b, err := json.Marshal(argv)
	if err != nil {
		return ""
	}
	r := []rune(string(b))
	if len(r) <= 200 {
		return string(r)
	}
	return string(r[:200]) + "…"
}

// ---- 解析与验签 ---------------------------------------------------------------------------

// ExecReceipt — 从任意文本里抽出来的**一段回执**（一个 `[EXEC …]` 块）。
//
// `RCPrefix` = 紧邻其上的 `rc=N` 行（可能没有：有的模型引用时只抄了凭据行）；
// `Sig*` = `[SIG …]` 行里的字段（没有该行 ⇒ `HasSig=false` ⇒ 三态里的 `unsigned`）。
type ExecReceipt struct {
	MessageID    string
	Role         string
	ExecID       string
	RCPrefix     string // `rc=` 行的值（原样字符串，可能为空）
	HasSig       bool
	SigAlg       string
	SigTool      string
	SigRC        string
	SigExecID    string
	SigSignedAt  string
	SigStdoutSHA string
	SigArgvSHA   string
	SigMAC       string
	ArgvShown    string
}

var (
	execReceiptLineRe = regexp.MustCompile(`^\[EXEC (x-[0-9a-f]{8})\]`)
	execSigLineRe     = regexp.MustCompile(`^\[SIG\] (.*)$`)
	execRCLineRe      = regexp.MustCompile(`^rc=(-?\d+)\s*$`)
)

// ExtractExecReceipts — 从一条消息正文里抽出全部回执块（顺序 = 出现顺序）。
//
// 认法（宽松但可判）：任一行形如 `[EXEC x-<8hex>]` 即一个块；`rc=N` 只认**紧邻上一行**；
// `[SIG …]` 只认**紧邻下一行** —— 与签名面写出的形态逐字对应（错位即视为 unsigned，
// ✗ 不到处乱找「附近的 SIG 行」：那会给拼接伪造留口子）。
func ExtractExecReceipts(content, messageID, role string) []ExecReceipt {
	lines := strings.Split(content, "\n")
	var out []ExecReceipt
	for i, ln := range lines {
		m := execReceiptLineRe.FindStringSubmatch(strings.TrimSpace(ln))
		if m == nil {
			continue
		}
		r := ExecReceipt{MessageID: messageID, Role: role, ExecID: m[1]}
		if i > 0 {
			if rm := execRCLineRe.FindStringSubmatch(strings.TrimSpace(lines[i-1])); rm != nil {
				r.RCPrefix = rm[1]
			}
		}
		if i+1 < len(lines) {
			if sm := execSigLineRe.FindStringSubmatch(strings.TrimSpace(lines[i+1])); sm != nil {
				r.HasSig = true
				parseExecSigFields(sm[1], &r)
			}
		}
		out = append(out, r)
	}
	return out
}

// parseExecSigFields — 拆 `[SIG]` 行：标量键一律 `\S+`；`argv=` **必须是最后一格**
// （原文含空格/引号 ⇒ 只按「最后一次出现的 ` argv=`」切开，前面那段按标量读）。
func parseExecSigFields(rest string, r *ExecReceipt) {
	if i := strings.Index(rest, " argv="); i >= 0 {
		r.ArgvShown = strings.TrimSpace(rest[i+len(" argv="):])
		rest = rest[:i]
	}
	for _, f := range strings.Fields(rest) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		switch k {
		case "sig_alg":
			r.SigAlg = v
		case "tool":
			r.SigTool = v
		case "rc":
			r.SigRC = v
		case "exec_id":
			r.SigExecID = v
		case "signed_at":
			r.SigSignedAt = v
		case "stdout_sha256":
			r.SigStdoutSHA = v
		case "argv_sha256":
			r.SigArgvSHA = v
		case "sig":
			r.SigMAC = v
		}
	}
}

// 三态（对外字符串 = `--json state` 的取值，改一个字母都是破坏面）。
const (
	ExecReceiptOK       = "ok"
	ExecReceiptBad      = "bad"
	ExecReceiptUnsigned = "unsigned"
)

// VerifyExecReceipt — 单条回执验签（不跨消息；重号检查在调用方）。
//
// 返回（三态 · 明细）。明细只在 `bad` 时非空 —— 它是**判据名**（`integrity-attestation` 口径：
// 机器面读 kind，人面读一句话），✗ 不写「可能」「大概」这类软话。
func VerifyExecReceipt(r ExecReceipt, key []byte) (string, string) {
	if !r.HasSig {
		return ExecReceiptUnsigned, ""
	}
	switch {
	case r.SigAlg == "":
		return ExecReceiptBad, "missing_sig_alg"
	case r.SigAlg != ExecSigAlg:
		return ExecReceiptBad, "unsupported_sig_alg:" + r.SigAlg
	case r.SigMAC == "":
		return ExecReceiptBad, "missing_sig"
	case r.SigExecID == "" || r.SigRC == "" || r.SigSignedAt == "" ||
		r.SigStdoutSHA == "" || r.SigArgvSHA == "" || r.SigTool == "":
		return ExecReceiptBad, "incomplete_sig_fields"
	}
	// ① 回执内部自洽：`[EXEC x-…]` 与 `[SIG … exec_id=…]` 必须是同一枚；
	//    `rc=` 行（若有）必须等于被签的那个 rc —— 这两格正是「只改一行就能造出假象」的地方。
	if r.SigExecID != r.ExecID {
		return ExecReceiptBad, "exec_id_mismatch"
	}
	if r.RCPrefix != "" && r.RCPrefix != r.SigRC {
		return ExecReceiptBad, "rc_mismatch"
	}
	rcN, err := strconv.Atoi(r.SigRC)
	if err != nil {
		return ExecReceiptBad, "rc_not_int"
	}
	// ② argv 原文在场且**没被裁** ⇒ 摘要必须对得上（裁过（带 `…`）就跳过：那不是判据面）。
	if r.ArgvShown != "" && !strings.HasSuffix(r.ArgvShown, "…") {
		var argv []string
		if err := json.Unmarshal([]byte(r.ArgvShown), &argv); err == nil {
			if ExecArgvSHA256(argv) != r.SigArgvSHA {
				return ExecReceiptBad, "argv_mismatch"
			}
		}
	}
	// ③ 重算 HMAC（常数时间比）。
	want := ExecReceiptMAC(key, ExecReceiptCanonical(r.SigTool, r.SigArgvSHA, rcN,
		r.SigStdoutSHA, r.SigExecID, r.SigSignedAt))
	if !hmac.Equal([]byte(want), []byte(r.SigMAC)) {
		return ExecReceiptBad, "hmac_mismatch"
	}
	return ExecReceiptOK, ""
}
