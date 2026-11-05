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

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ── ① 统一回执行 ────────────────────────────────────────────────────────────

// writeReceiptEmit —— 写面末尾的**那一行**（两种写面同一形状 · 同一处渲染）。
//
// `beforeMissing`：写前件不在盘 ⇒ 打 `before=empty`（**不是**空串的 sha256 —— 那会被读成「改前有个空件」）。
func writeReceiptEmit(w io.Writer, session, actor, file string, beforeMissing bool, before, after string, bytes int) {
	beforeCell := "empty"
	if !beforeMissing && strings.TrimSpace(before) != "" {
		beforeCell = fsToolSHA16(before)
	}
	if strings.TrimSpace(session) == "" {
		session = "-"
	}
	if strings.TrimSpace(actor) == "" {
		actor = "-"
	}
	fmt.Fprintf(w, "[WRITE] session=%s actor=%s file=%s before=%s after=%s bytes=%d\n",
		session, actor, file, beforeCell, fsToolSHA16(after), bytes)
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
