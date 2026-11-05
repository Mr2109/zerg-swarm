package main

// family_write_receipt.go —— 写面 **session 回执** 与只读对账命令 `zerg fs receipt`。
//
// 病灶：两条写面（`fs write` / `dev edit`）本来就都往 `<状态目录>/edit_audit.jsonl` 落一行，
// 但「谁写的、写了哪件、改前/改后 sha、字节差」只在**各自的**输出里散着：
//
//	`fs write`  → 人面 `已写 <件> · N 字节 · sha x → y`（没有 session）
//	`dev edit`  → 人面一行四格 TSV（没有 session/actor）
//	机器面      → 两个命令各有各的 `--json` 字段名（`fs_path` vs `file` …）
//
// 于是事后要核「某个 session 到底写了什么、盘上还是不是那一版」得自己拼两条口径。
//
// 本件做两件事，**都不新造审计格式**：
//
//	① `writeReceiptEmit` —— 两条写面在末尾打**同一形状**的一行（`[WRITE] session=… actor=… file=… before=… after=… bytes=…`）；
//	   取值全部来自**已经落盘的那一行审计**（同一趟读数 ⇒ 人面与审计不会各说一套）。
//	② `cmdFSReceipt`   —— 只读：按 session 读 `edit_audit.jsonl`，把两种事件的字段**归一化**成一行一写，
//	   并对**每件最后一次写**现算盘上 sha256 对账。三态退码：
//	     · 无记录 ⇒ rc=0（空表）
//	     · 全对得上 ⇒ rc=0
//	     · 有对不上（或件已不在盘）⇒ rc=1，逐件点名
//
// ★ 只读：本命令**不写**审计、不碰件、不落任何状态；它连判据都只读审计件与目标件。

// ★ 回执行**带内核签名**（缺口 GAP-20261030-03）：行尾追加 ` sig_alg=hmac-sha256 signed_at=… sig=…`，
// 签名覆盖该行 ` sig_alg=` 之前的**全部字节**（file / before / after / bytes / session / actor 一格不漏）
// ⇒ 模型抄回执可以，改一个字段就验不过（抄全行则那些数字本来是真的）。验签面是
// `verifyReceiptSignature`，三态 ok / bad / unsigned（没有签名行 ≠ ok）。
//
// 三条口径：
//
//	① **只增不改**：签名是**行尾新增的三格**，老字段与老形状一个字节不动（老解析器照旧按 `key=value` 取）；
//	② **密钥同一把**：与工具执行回执共用本机密钥（`chat.EnsureExecSigKey` · `~/.zerg/exec-receipt.key`）——
//	   ✗ 不另造第二把（两把钥匙只会让「哪个面谁签的」变成新的说不清）；
//	③ **签不出来不拦写**：密钥读不到 / 建不了 ⇒ 退回老形态那一行 ＋ 一行「未签名」提醒（fail-loud），
//	   写面本身照旧落盘落审计 —— 签名的价值是「可验」，✗ 不是「拿签名当写面的闸」。

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// ── ① 统一回执行 ────────────────────────────────────────────────────────────

// writeReceiptEmit —— 写面末尾的**那一行**（两种写面同一形状 · 同一处渲染）。
//
// `beforeMissing`：写前件不在盘 ⇒ 打 `before=empty`（**不是**空串的 sha256 —— 那会被读成「改前有个空件」）。
// 行尾带内核签名（GAP-20261030-03）；签不出来 ⇒ 退回未签名那一行并出声，✗ 不拦写。
func writeReceiptEmit(w io.Writer, session, actor, file string, beforeMissing bool, before, after string, bytes int) {
	if strings.TrimSpace(session) == "" {
		session = "-"
	}
	if strings.TrimSpace(actor) == "" {
		actor = "-"
	}
	head := writeReceiptHead(session, actor, file, writeReceiptBeforeCell(beforeMissing, before), fsToolSHA16(after), bytes)
	line, err := signWriteReceipt(head, time.Now())
	if err != nil {
		fmt.Fprintln(w, head)
		fmt.Fprintf(w, "%s: ⚠ 写面回执**未签名**（%v）—— 只能按回读 sha / edit_audit.jsonl 那一行兜底（GAP-20261030-03）\n",
			progName, err)
		return
	}
	fmt.Fprintln(w, line)
}

// writeReceiptBeforeCell —— 写前那一格：件不在盘 ⇒ `empty`（✗ 不用空串的 sha256 —— 那会被读成「改前有个空件」）。
func writeReceiptBeforeCell(beforeMissing bool, before string) string {
	if beforeMissing || strings.TrimSpace(before) == "" {
		return "empty"
	}
	return fsToolSHA16(before)
}

// writeReceiptHead —— 回执的**未签名**那一段（人面与签名面读同一份取值 ⇒ 两处不会各说一套）。
func writeReceiptHead(session, actor, file, beforeCell, afterCell string, bytes int) string {
	return fmt.Sprintf("[WRITE] session=%s actor=%s file=%s before=%s after=%s bytes=%d",
		session, actor, file, beforeCell, afterCell, bytes)
}

// ── 回执签名（GAP-20261030-03）──────────────────────────────────────────────

const (
	// writeReceiptSigAlg — 写面回执的签名算法（与工具执行回执同一档 · `chat.ExecSigAlg`）。
	writeReceiptSigAlg = chat.ExecSigAlg
	// writeReceiptSigMark — 签名面的分界：` sig_alg=` **之前**的全部字节才是被签的内容。
	writeReceiptSigMark = " sig_alg="
	// 验签三态（对外字符串＝`verifyReceiptSignature` 的返回值；改一个字母都是破坏面）。
	writeReceiptSigOK       = "ok"
	writeReceiptSigBad      = "bad"
	writeReceiptSigUnsigned = "unsigned"
)

// writeReceiptCanonical —— 被签内容的唯一真源：领域前缀 ＋ 回执行前缀 ＋ 换行。
//
// 为什么绑**整行前缀**而不是逐格再拼一遍：这一行的字段里有 `file=`（可能带空格 / 全角标点），
// 逐格重拼就得先按空白切词，切错了签名两边会**稳定对不上**；而「把行前那段原样喂给 HMAC」
// 不经过任何解析 ⇒ 签名与被签字节天然一致。领域前缀防「同一串在别的面被重放到本面」。
func writeReceiptCanonical(signedPrefix string) string {
	return "write_receipt\n" + signedPrefix + "\n"
}

// signWriteReceipt —— 给回执行前缀签一行（返回**带签名**的整行）。
//
// 签名格顺序固定：` sig_alg=… signed_at=… sig=…`；签完当场自验一遍（`verifyReceiptSignature`）——
// 自验不过说明签名面自己坏了，此时**返回错误**（调用方退回未签名那一行并出声），✗ 不把一枚验不过的签发出去。
func signWriteReceipt(head string, at time.Time) (string, error) {
	key, err := chat.EnsureExecSigKey()
	if err != nil {
		return "", err
	}
	prefix := head + writeReceiptSigMark + writeReceiptSigAlg + " signed_at=" + at.UTC().Format(time.RFC3339)
	line := prefix + " sig=" + chat.ExecReceiptMAC(key, writeReceiptCanonical(prefix))
	if state, why := verifyReceiptSignature(line, key); state != writeReceiptSigOK {
		return "", fmt.Errorf("签名自检不过（%s %s）", state, why)
	}
	return line, nil
}

// verifyReceiptSignature —— 一行写面回执的验签面（三态 · 明细）。
//
// 明细只在 `bad` 时非空，且是**判据名**（机器面读它，人面读一句话），✗ 不写「可能 / 大概」。
//
// 判序（任一不过即 bad，✗ 不继续往下猜）：
//
//	① 是不是 `[WRITE] ` 开头的回执行；
//	② 有没有签名面 —— 没有 ⇒ `unsigned`（旧历史 · 模型自己编的那一行都是这一档；✗ 不当 ok）；
//	③ `sig` 必须是**行尾最后一格**且是 64 位 hex（后面再挂字就是被拼接过）；
//	④ `sig_alg` 只认一种；`signed_at` 必须在场；
//	⑤ 回执六格（session / actor / file / before / after / bytes）**一格都不能少** ——
//	   防「把整段字段删掉、只留一枚签」这种形态；
//	⑥ 重算 HMAC，常数时间比。
func verifyReceiptSignature(line string, key []byte) (string, string) {
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "[WRITE] ") {
		return writeReceiptSigBad, "not_write_receipt"
	}
	if !strings.Contains(line, writeReceiptSigMark) {
		return writeReceiptSigUnsigned, ""
	}
	cut := strings.LastIndex(line, " sig=")
	if cut < 0 {
		return writeReceiptSigBad, "missing_sig"
	}
	signedPrefix, sig := line[:cut], line[cut+len(" sig="):]
	if sig == "" || strings.ContainsAny(sig, " \t") {
		return writeReceiptSigBad, "sig_not_last"
	}
	if raw, err := hex.DecodeString(sig); err != nil || len(raw) != sha256.Size {
		return writeReceiptSigBad, "sig_not_hex64"
	}
	alg, signedAt, ok := writeReceiptSigTail(signedPrefix)
	switch {
	case !ok || signedAt == "":
		return writeReceiptSigBad, "incomplete_sig_fields"
	case alg != writeReceiptSigAlg:
		return writeReceiptSigBad, "unsupported_sig_alg:" + alg
	}
	for _, cell := range []string{" session=", " actor=", " file=", " before=", " after=", " bytes="} {
		if !strings.Contains(signedPrefix, cell) {
			return writeReceiptSigBad, "incomplete_receipt_fields"
		}
	}
	want := chat.ExecReceiptMAC(key, writeReceiptCanonical(signedPrefix))
	if !hmac.Equal([]byte(want), []byte(sig)) {
		return writeReceiptSigBad, "hmac_mismatch"
	}
	return writeReceiptSigOK, ""
}

// writeReceiptSigTail —— 从被签前缀里解出 `sig_alg` / `signed_at`：` sig_alg=` 之后**恰好两格**，别无他物。
func writeReceiptSigTail(signedPrefix string) (alg, signedAt string, ok bool) {
	i := strings.Index(signedPrefix, writeReceiptSigMark)
	if i < 0 {
		return "", "", false
	}
	fields := strings.Fields(signedPrefix[i:])
	if len(fields) != 2 {
		return "", "", false
	}
	for _, f := range fields {
		k, v, has := strings.Cut(f, "=")
		if !has {
			return "", "", false
		}
		switch k {
		case "sig_alg":
			alg = v
		case "signed_at":
			signedAt = v
		default:
			return "", "", false
		}
	}
	return alg, signedAt, alg != ""
}

// ── ② 只读对账：`zerg fs receipt --session <id>` ─────────────────────────────

// writeReceiptRec —— 审计行**归一化**后的一行（两种事件的字段名不同，这里只做映射，不新造格式）。
type writeReceiptRec struct {
	At       string
	Source   string // "fs" / "dev"
	File     string
	Sibling  string // 兄弟仓根（有 ⇒ 落点 = Sibling + File）
	SibName  string // 兄弟仓名（有 ⇒ 人面显示 `<仓名>/<件>`，与写面回执的 `label` 同形）
	Proposal string
	Before   string
	After    string
	Bytes    int64
	Session  string
	Actor    string
}

// writeReceiptAbs —— 审计行里的件路径 → 盘上绝对落点（**只读解析** · 不碰允许根判据）。
//
// 三种形态与两条写面自己的解析口径同源：
//
//	① 兄弟仓（审计行带 `sibling_root`）⇒ `<兄弟仓根>/<件>`；
//	② 绝对路径（`fs write` 写状态目录 / 追加根时审计里就是绝对值）⇒ 原样；
//	③ 其余 ⇒ `<仓根>/<件>`。
func writeReceiptAbs(root string, r writeReceiptRec) string {
	if r.Sibling != "" {
		return filepath.Clean(filepath.Join(r.Sibling, filepath.FromSlash(r.File)))
	}
	if filepath.IsAbs(r.File) {
		return filepath.Clean(r.File)
	}
	return filepath.Clean(filepath.Join(root, filepath.FromSlash(r.File)))
}

// writeReceiptOfLine —— 一条审计行 → 归一化记录（不是写面事件 ⇒ 第二返回值 false）。
func writeReceiptOfLine(raw []byte) (writeReceiptRec, bool) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return writeReceiptRec{}, false
	}
	str := func(k string) string {
		if v, ok := m[k].(string); ok {
			return v
		}
		return ""
	}
	num := func(k string) int64 {
		if v, ok := m[k].(float64); ok {
			return int64(v)
		}
		return 0
	}
	r := writeReceiptRec{
		At:      str("at"),
		Sibling: str("sibling_root"),
		SibName: str("sibling_repo"),
		Session: str("session"),
		Actor:   str("actor"),
	}
	switch str("event") {
	case "fs_file_written":
		// 字段名照 `fsWriteAuditLine`（既有格式 · 一格不改）。
		r.Source, r.File = "fs", str("fs_path")
		r.Before, r.After = str("fs_before_sha256"), str("fs_after_sha256")
		r.Bytes = num("fs_bytes")
		// 默认档没有 `actor` 格（那是子代理正门才有的机器可读身份）⇒ 回落到自由文本 `by`。
		if r.Actor == "" {
			r.Actor = str("by")
		}
	case "edit":
		// 字段名照 `editAuditLine`（既有格式 · 一格不改）。
		r.Source, r.File = "dev", str("file")
		r.Before, r.After = str("before_sha256"), str("after_sha256")
		r.Bytes = num("after_bytes")
		r.Proposal = str("proposal")
		if r.Actor == "" {
			r.Actor = str("by")
		}
	default:
		return writeReceiptRec{}, false
	}
	if r.File == "" {
		return writeReceiptRec{}, false
	}
	return r, true
}

// writeReceiptLoad —— 读整份审计件，只留**该 session** 的写面事件（文件序 = 发生序）。
// 审计件不存在 ⇒ 空表（不是错：从没写过就是没有记录）。
func writeReceiptLoad(path, session string) ([]writeReceiptRec, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []writeReceiptRec
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		ln := sc.Bytes()
		if len(strings.TrimSpace(string(ln))) == 0 {
			continue
		}
		r, ok := writeReceiptOfLine(ln)
		if !ok {
			continue
		}
		if r.Session != session {
			continue
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// writeReceiptVerdict —— 一件的盘上对账判决：`ok` / `mismatch` / `missing`。
// 只要读不到或 sha 不等 ⇒ 都算「对不上」（退码 1 的那一档）；两档在输出里分开点名。
func writeReceiptVerdict(abs, wantAfter string) (verdict, disk string) {
	b, err := os.ReadFile(abs)
	if err != nil {
		return "missing", "missing"
	}
	got := fsToolSHA256(b)
	if got != wantAfter {
		return "mismatch", got
	}
	return "ok", got
}

// writeReceiptDisp —— 人面件路径（与写面回执的 `label` 同形：兄弟仓写带 `<仓名>/` 前缀）。
func writeReceiptDisp(r writeReceiptRec) string {
	if r.SibName != "" {
		return r.SibName + "/" + r.File
	}
	return r.File
}

// writeReceiptCell —— 回执列里的空格：`-`（**不**借 `orDash` —— 那句是「位置参数没给」的
// 专用判词，用在对账列上会把「这一格不适用」读成「你少给了参数」）。
func writeReceiptCell(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// cmdFSReceipt —— `zerg fs receipt --session <id>`：只读对账（三态退码见件首注释）。
func cmdFSReceipt(inv *invocation, stdout, stderr io.Writer) int {
	session := strings.TrimSpace(inv.flagVal("--session"))
	if session == "" {
		inv.setErr("usage", "session_required", "`fs receipt` 要一个 session id")
		fmt.Fprintf(stderr, "%s: `fs receipt` 只按 **session** 对账 —— 缺 `--session <id>` ⇒ 退码 2\n", progName)
		fmt.Fprintf(stderr, "  例：`%s fs receipt --session sess-20261105-01`\n", progName)
		fmt.Fprintf(stderr, "  session 从哪来：`fs write` 取 `ZERG_CHAT_SESSION`（子代理正门取 `ZERG_SUBAGENT_SESSION`）· `dev edit` 取 `ZERG_CHAT_SESSION`\n")
		return exitUsage
	}
	if len(inv.args) != 0 {
		inv.setErr("usage", "bad_arity", "`fs receipt` 不收位置参数")
		fmt.Fprintf(stderr, "%s: `fs receipt` 不收位置参数（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		return exitUsage
	}
	auditPath := editAuditPath()
	recs, err := writeReceiptLoad(auditPath, session)
	if err != nil {
		inv.setErr("blocked", "audit_unreadable", "审计件读不动")
		fmt.Fprintf(stderr, "%s: 审计件读不动（%s）：%v ⇒ 不给结论（退码 8）\n", progName, auditPath, err)
		return exitBlocked
	}

	// 零记录 = **有结论的「没有」**（不是错）：
	if len(recs) == 0 {
		fmt.Fprintf(stdout, "对账 session=%s：无写面记录（0 条）· 审计件 %s\n", session, auditPath)
		return exitOK
	}

	root := repoRoot()
	// 每件的**最后一次写**才是盘上该有的那一版；更早的写标 `superseded`（否则同一件写两次必然误报）。
	lastIdx := map[string]int{}
	absOf := make([]string, len(recs))
	for i, r := range recs {
		absOf[i] = writeReceiptAbs(root, r)
		lastIdx[absOf[i]] = i
	}

	okN, badN, supN := 0, 0, 0
	seen := map[string]bool{}
	for i, r := range recs {
		abs := absOf[i]
		verdict, disk := "superseded", ""
		switch {
		case lastIdx[abs] != i:
			supN++
		default:
			verdict, disk = writeReceiptVerdict(abs, r.After)
			if verdict == "ok" {
				okN++
			} else {
				badN++
			}
		}
		seen[abs] = true
		beforeCell := "empty"
		if strings.TrimSpace(r.Before) != "" {
			beforeCell = fsToolSHA16(r.Before)
		}
		propCell := ""
		if r.Proposal != "" {
			propCell = " proposal=" + r.Proposal
		}
		// 人面件路径与写面回执**同形**：兄弟仓写显示 `<仓名>/<件>`（否则同一笔写在两个面里
		// 会是两个不同的 `file=` 值 —— 那就不叫「统一回执」了）。
		disp := writeReceiptDisp(r)
		fmt.Fprintf(stdout, "[RECEIPT] verdict=%s source=%s file=%s before=%s after=%s bytes=%d disk=%s actor=%s session=%s%s at=%s\n",
			verdict, r.Source, disp, beforeCell, fsToolSHA16(r.After), r.Bytes, writeReceiptCell(disk), writeReceiptCell(r.Actor), r.Session, propCell, r.At)
	}

	fmt.Fprintf(stdout, "对账 session=%s：记录 %d 条 / 件 %d 件 · 对得上 %d · 不符 %d · 被后写覆盖 %d\n",
		session, len(recs), len(seen), okN, badN, supN)
	if badN == 0 {
		return exitOK
	}
	// 逐件点名（rc=1 的那一档：件被改过 / 件已不在盘）。
	for i, r := range recs {
		if lastIdx[absOf[i]] != i {
			continue
		}
		if v, disk := writeReceiptVerdict(absOf[i], r.After); v != "ok" {
			fmt.Fprintf(stderr, "%s: ★ 对不上 —— %s（源 %s · 审计 after=%s · 盘上=%s · 落点 %s）\n",
				progName, writeReceiptDisp(r), r.Source, fsToolSHA16(r.After), writeReceiptCell(disk), absOf[i])
		}
	}
	return exitFail
}
