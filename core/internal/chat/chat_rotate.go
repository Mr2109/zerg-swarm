// chat_rotate.go — P95 会话自动换血（task-1793899372328337000）。
//
// 病灶：长会话跑着跑着就撞收尾闸（E07）——同一条任务在新会话一次就过、在老会话反复失败，
// 现在只能靠人手工「一任务一开会话」。本件把这一步做成机器动作：
//
//	① 阈值监测：轮次入口读「本会话消息条数 / 字节量」，超阈值 ⇒ 需换血
//	   （`ZERG_CHAT_ROTATE_AT_MSGS` / `ZERG_CHAT_ROTATE_AT_BYTES` 覆盖；≤0 = 关掉该轴）；
//	② 交接头：**结构化**、逐条有数据来源 —— 证据型原文（`cmd=… · rc=… · reading=…`）
//	   取自会话库、关键件取自 `edit_audit.jsonl` 的 `session` 列、原目标取自末条用户消息。
//	   ✗ 不让模型自己总结：交接头里只有「从库里/账里/盘上读到的原样」+ 一句固定的下一步指引；
//	③ 新会话接线：同 model 同 machine、`parent_session_id` = 旧会话；首条消息 = 交接头 ＋ 用户本轮正文；
//	   旧会话末尾追加一行「已自动换血 ⇒ 新会话 <id>」。
//
// 硬约束（逐条有判据）：
//
//	· 阈值内**零副作用**：不建会话、不写消息、不落审计（`TestRotate_BelowThresholdNoSideEffect`）；
//	· 建会话失败 ⇒ **不切**、就地继续（`TestRotate_CreateFailsNoSwitch`）；
//	· 每次真换血都有一行审计（旧 id / 新 id / 触发原因 / 阈值读数），失败也有一行（result=failed）；
//	· 同一会话**只换一次**（末尾那行标记即幂等键）—— 否则客户端还拿着旧 id 时每轮都会再换一个。
package chat

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// 缺省阈值（保守档：本机现读分布 —— 1614 个会话里最大 183 条 / 891 KB（content+reasoning+tool_calls），
	// 极端单件 14.5 MB/7 条）⇒ 200 条 / 4 MiB 不碰正常会话，只接住「越跑越长」的那一类。
	DefaultRotateAtMsgs  = 200
	DefaultRotateAtBytes = 4 << 20

	// RotateMarkerPrefix — 旧会话末尾那行的开头（换血幂等键，也是人面「去哪了」的指针）。
	RotateMarkerPrefix = "已自动换血 ⇒ 新会话 "

	rotateAuditFile   = "chat_rotate_audit.jsonl"
	rotateAuditEvent  = "chat_session_rotated"
	rotateEvidenceN   = 5        // 交接头里证据行的条数（最近 N 条）
	rotateFilesCap    = 12       // 关键件清单上限
	rotateLineMaxRune = 200      // 单条证据/状态行的字数上限（超了截断加 …）
	rotateGoalMaxRune = 120      // 原目标字数上限
	rotateCountCapB   = 16 << 20 // 数行数时只读这么多字节（再大就只报大小，不数行）
)

// RotatePolicy — 换血阈值（轴值 ≤0 = 该轴关闭；两轴都 ≤0 = 整个换血关闭）。
type RotatePolicy struct {
	MaxMsgs  int
	MaxBytes int
}

// RotatePolicyFromEnv — 每轮现读环境（测试与运维都能当场改，无需重启）。
func RotatePolicyFromEnv() RotatePolicy {
	p := RotatePolicy{MaxMsgs: DefaultRotateAtMsgs, MaxBytes: DefaultRotateAtBytes}
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_ROTATE_AT_MSGS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			p.MaxMsgs = n
		} else {
			log.Printf("[chat] ⚠ ZERG_CHAT_ROTATE_AT_MSGS=%q 不是整数 ⇒ 忽略，仍用缺省 %d", v, DefaultRotateAtMsgs)
		}
	}
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_ROTATE_AT_BYTES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			p.MaxBytes = n
		} else {
			log.Printf("[chat] ⚠ ZERG_CHAT_ROTATE_AT_BYTES=%q 不是整数 ⇒ 忽略，仍用缺省 %d", v, DefaultRotateAtBytes)
		}
	}
	return p
}

// Enabled — 至少一条轴开着。
func (p RotatePolicy) Enabled() bool { return p.MaxMsgs > 0 || p.MaxBytes > 0 }

// RotateReading — 一次测量的读数（含阈值，便于审计行自解释）。
type RotateReading struct {
	Msgs       int
	Bytes      int
	LimitMsgs  int
	LimitBytes int
}

// Exceeds — 任一条轴超阈值（严格大于：等于阈值不换）。
func (r RotateReading) Exceeds() bool {
	return (r.LimitMsgs > 0 && r.Msgs > r.LimitMsgs) || (r.LimitBytes > 0 && r.Bytes > r.LimitBytes)
}

// String — 一格可粘进审计/回执的读数。
func (r RotateReading) String() string {
	return fmt.Sprintf("msgs=%d/%d · bytes=%d/%d", r.Msgs, r.LimitMsgs, r.Bytes, r.LimitBytes)
}

// Reason — 触发原因（只点名**真超**的那条轴；没超 ⇒ 空串）。
func (r RotateReading) Reason() string {
	var why []string
	if r.LimitMsgs > 0 && r.Msgs > r.LimitMsgs {
		why = append(why, fmt.Sprintf("msgs %d > %d", r.Msgs, r.LimitMsgs))
	}
	if r.LimitBytes > 0 && r.Bytes > r.LimitBytes {
		why = append(why, fmt.Sprintf("bytes %d > %d", r.Bytes, r.LimitBytes))
	}
	return strings.Join(why, " + ")
}

// Footprint — 会话体量（**全部**消息，不只看 active）。
//
// 为什么数全部：压缩会把老消息标成 inactive，但「这个会话已经跑多长了」才是换血要判的东西；
// 只数 active 会让换血阈值被压缩悄悄顶回去（永远够不着）。字节 = content+reasoning+tool_calls
// 的 **UTF-8 字节数**（CAST 成 BLOB 才是字节，SQLite 的 LENGTH(text) 是字符数）。
func (s *ChatStore) Footprint(sessionID string) (msgs, bytes int, err error) {
	var b int64
	err = s.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(
		     LENGTH(CAST(COALESCE(content,'') AS BLOB))
		   + LENGTH(CAST(COALESCE(reasoning,'') AS BLOB))
		   + LENGTH(CAST(COALESCE(tool_calls,'') AS BLOB))), 0)
		 FROM messages WHERE session_id = ?`, sessionID).Scan(&msgs, &b)
	if err != nil {
		return 0, 0, fmt.Errorf("chat: 读会话体量失败: %w", err)
	}
	return msgs, int(b), nil
}

// Rotation — 一次成功换血的结果（调用方据此把本轮接到新会话上，并把事实回报给客户端）。
type Rotation struct {
	From      string
	To        string
	Reason    string
	Reading   RotateReading
	At        string
	Handoff   string   // 交接头全文（= 新会话首条消息的前半段，后面接用户本轮正文）
	HandoffID int64    // 交接头那条消息的 id（轮次入口把用户本轮正文接在它后面）
	Files     []string // 关键件（交接头里那批，已带「:行」）
	AuditPath string
}

// Rotator — 换血的执行器。三个注入点只为**测试/负控**（生产走缺省）。
type Rotator struct {
	Store *ChatStore
	// CreateSession — 建会话（负控注入点：返回错 ⇒ 必须「不切」）。
	CreateSession func(model, source, parentID, title, machine string) (*Session, error)
	// AuditPath — 换血审计落点（缺省 <状态目录>/chat_rotate_audit.jsonl）。
	AuditPath func() string
	// EditAuditPath — 写审计账（关键件清单的唯一来源）。
	EditAuditPath func() string
	Now           func() time.Time
	EvidenceN     int
}

// NewRotator — 生产档（注入点全部走真落点）。
func NewRotator(s *ChatStore) *Rotator {
	return &Rotator{
		Store: s,
		CreateSession: func(model, source, parentID, title, machine string) (*Session, error) {
			return s.CreateSessionPinned(model, source, parentID, title, machine)
		},
		AuditPath:     func() string { return statepath.File(rotateAuditFile) },
		EditAuditPath: editAuditLedgerPath,
		Now:           time.Now,
		EvidenceN:     rotateEvidenceN,
	}
}

// editAuditLedgerPath — 写审计账路径（`ZERG_EDIT_AUDIT` 覆盖优先，与 CLI 侧同一口径）。
func editAuditLedgerPath() string {
	if p := strings.TrimSpace(os.Getenv("ZERG_EDIT_AUDIT")); p != "" {
		return p
	}
	return statepath.File("edit_audit.jsonl")
}

// rotationAuditLine — 换血审计行（自己的事件名 + 自己的字段名，落自己的件；只增不改）。
type rotationAuditLine struct {
	At           string `json:"at"`
	Event        string `json:"event"`
	From         string `json:"from_session_id"`
	To           string `json:"to_session_id,omitempty"`
	Result       string `json:"result"` // ok | failed
	Error        string `json:"error,omitempty"`
	Reason       string `json:"reason"`
	Msgs         int    `json:"msgs"`
	Bytes        int    `json:"bytes"`
	LimitMsgs    int    `json:"limit_msgs"`
	LimitBytes   int    `json:"limit_bytes"`
	HandoffBytes int    `json:"handoff_bytes,omitempty"`
	Files        int    `json:"files,omitempty"`
	AuditPath    string `json:"audit_path"`
}

// openRotateAudit — 追加式审计句柄。打不开 ⇒ 换血**不做**（「没记录的动作」比「没做的动作」坏）。
func openRotateAudit(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("chat: 建审计目录失败: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("chat: 打开换血审计失败: %w", err)
	}
	return f, nil
}

func writeRotateAudit(f *os.File, ln rotationAuditLine) {
	if f == nil {
		return
	}
	b, err := json.Marshal(ln)
	if err != nil {
		log.Printf("[chat] ⚠ 换血审计序列化失败（%v）—— 这一行没落", err)
		return
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		log.Printf("[chat] ⚠ 换血审计写不进 %s：%v —— 这一行没落", ln.AuditPath, err)
	}
}

// AlreadyRotated — 该会话里已有换血标记（幂等键：同一会话只换一次）。
//
// 用「存在」而不是「末条」：客户端还拿旧 id 继续发时，旧会话可能又落了别的东西；
// 只要标记还在，就不许再换（否则一次长会话会被切成 N 个孤儿）。
func (s *ChatStore) AlreadyRotated(sessionID string) bool {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE session_id = ? AND content LIKE ?`,
		sessionID, RotateMarkerPrefix+"%").Scan(&n)
	return err == nil && n > 0
}

// MaybeRotate — 阈值判定 + 换血。返回 (nil, nil) = 没换（阈值内 / 已换过 / 轴关着）。
//
// 失败语义（硬约束）：**不切**。建会话失败、首条消息写不进、旧会话标记写不进 —— 任一步失败都把
// 新会话删掉（不留半截）、落一行 result=failed 审计、返回 error；调用方只打一行 stderr 就地继续。
func (r *Rotator) MaybeRotate(fromID string, p RotatePolicy) (*Rotation, error) {
	if !p.Enabled() || strings.TrimSpace(fromID) == "" {
		return nil, nil
	}
	se, err := r.Store.GetSession(fromID)
	if err != nil {
		return nil, err
	}
	msgs, nbytes, err := r.Store.Footprint(fromID)
	if err != nil {
		return nil, err
	}
	rd := RotateReading{Msgs: msgs, Bytes: nbytes, LimitMsgs: p.MaxMsgs, LimitBytes: p.MaxBytes}
	if !rd.Exceeds() {
		return nil, nil
	}
	// 幂等：已换过 ⇒ 静默不换（连审计也不落 —— 否则客户端还拿旧 id 时每轮都多一行噪音）。
	if r.Store.AlreadyRotated(fromID) {
		return nil, nil
	}
	at := r.Now()
	atStr := at.Format(time.RFC3339)
	apath := r.AuditPath()
	af, aerr := openRotateAudit(apath)
	if aerr != nil {
		return nil, aerr
	}
	defer af.Close()

	failed := func(stage string, cause error) (*Rotation, error) {
		writeRotateAudit(af, rotationAuditLine{
			At: atStr, Event: rotateAuditEvent, From: fromID, Result: "failed",
			Error: stage + ": " + cause.Error(), Reason: rd.Reason(),
			Msgs: rd.Msgs, Bytes: rd.Bytes, LimitMsgs: rd.LimitMsgs, LimitBytes: rd.LimitBytes,
			AuditPath: apath,
		})
		return nil, fmt.Errorf("chat: 换血未成（%s）⇒ 未切、就地继续: %w", stage, cause)
	}

	all, err := r.Store.ListMessages(fromID)
	if err != nil {
		return failed("读会话消息", err)
	}
	to, cerr := r.CreateSession(se.Model, "rotate", fromID, se.Title, se.Machine)
	if cerr != nil {
		return failed("建新会话", cerr)
	}
	n := r.EvidenceN
	if n <= 0 {
		n = rotateEvidenceN
	}
	text, files := buildHandoff(fromID, to.ID, atStr, se, all, rd, n, r.EditAuditPath())
	// 时间戳：标记必须排在旧会话**所有**消息之后（ORDER BY timestamp,id）——同一毫秒内落多条时
	// 光用 now() 会排到中间，让 AlreadyRotated 的「末尾一行」语义飘。取 max(now, 末条+1ms)。
	ts := now()
	if n := len(all); n > 0 && all[n-1].Timestamp >= ts {
		ts = all[n-1].Timestamp + 0.001
	}
	// 首条消息 = 交接头（末尾即「【继续】原目标：…」）——用户本轮正文由调用方接在同一格里。
	hid, err := r.Store.AddMessage(&Message{
		SessionID: to.ID, Role: "user", Content: text, Active: true, Timestamp: ts,
	})
	if err != nil {
		_ = r.Store.DeleteSession(to.ID) // 回滚：不留空壳会话
		return failed("写交接头", err)
	}
	// 旧会话末尾一行（Active=false ⇒ 永不进上下文，只给人和 `AlreadyRotated` 看）。
	if _, err := r.Store.AddMessage(&Message{
		SessionID: fromID, Role: "system", Content: RotateMarkerPrefix + to.ID,
		Active: false, Timestamp: ts,
	}); err != nil {
		_ = r.Store.DeleteSession(to.ID)
		return failed("写旧会话标记", err)
	}
	writeRotateAudit(af, rotationAuditLine{
		At: atStr, Event: rotateAuditEvent, From: fromID, To: to.ID, Result: "ok",
		Reason: rd.Reason(), Msgs: rd.Msgs, Bytes: rd.Bytes,
		LimitMsgs: rd.LimitMsgs, LimitBytes: rd.LimitBytes,
		HandoffBytes: len(text), Files: len(files), AuditPath: apath,
	})
	log.Printf("[chat] 会话自动换血：%s ⇒ %s · 触发 %s · 读数 %s · 关键件 %d",
		fromID, to.ID, rd.Reason(), rd.String(), len(files))
	return &Rotation{
		From: fromID, To: to.ID, Reason: rd.Reason(), Reading: rd,
		At: atStr, Handoff: text, HandoffID: hid, Files: files, AuditPath: apath,
	}, nil
}

// buildHandoff — 交接头正文（**每个字都有来源**，✗ 无模型自述）。
//
// 来源三面：
//
//	证据行  ← 会话库里最近 N 条证据（`cmd=… rc=… reading=…` 原文，或由 `rc=`+`[EXEC]`+`argv=` 回执还原）
//	关键件  ← <状态目录>/edit_audit.jsonl 里 `session == 旧会话` 的写事件（件:行 = 现读盘上行数）
//	原目标  ← **第一条**用户消息首行；末轮状态 ← 末条助手消息末行（原样）
func buildHandoff(fromID, toID, atStr string, se *Session, msgs []*Message, rd RotateReading, n int, auditPath string) (string, []string) {
	ev := evidenceLines(msgs, n)
	goal := lastUserGoal(msgs, se.Title)
	status := lastAssistantLine(msgs)
	files := changedFiles(auditPath, fromID)

	var b strings.Builder
	fmt.Fprintf(&b, "【自动换血交接】旧会话 %s ⇒ 新会话 %s\n", fromID, toID)
	fmt.Fprintf(&b, "触发：%s（阈值读数 %s · 时刻 %s）\n", rd.Reason(), rd.String(), atStr)
	b.WriteString("✔ 已完成（证据型 · 最近 " + strconv.Itoa(len(ev)) + " 条 · 原文取自会话库，✗ 非总结）\n")
	if len(ev) == 0 {
		b.WriteString("  · （本会话库里没有 cmd=/rc=/reading= 形态的证据行）\n")
	}
	for _, l := range ev {
		b.WriteString("  · " + l + "\n")
	}
	b.WriteString("✗ 未完成（原样取自末轮）\n")
	b.WriteString("  · 原目标：" + goal + "\n")
	b.WriteString("  · 末轮状态：" + status + "\n")
	b.WriteString("关键件:行（本会话改过 · 取自 " + auditPath + " 的 session 列）\n")
	if len(files) == 0 {
		b.WriteString("  · （审计账里没有本会话的写记录）\n")
	}
	for _, l := range files {
		b.WriteString("  · " + l + "\n")
	}
	b.WriteString("下一步：接着「原目标」做；动手前先复核上列证据（cmd/rc 原样），再动关键件。\n")
	b.WriteString("【继续】原目标：" + goal)
	return b.String(), files
}

// evidenceLines — 最近 N 条证据行（新→旧扫，按库里顺序输出：旧的在前）。
func evidenceLines(msgs []*Message, n int) []string {
	var out []string
	for i := len(msgs) - 1; i >= 0 && len(out) < n; i-- {
		if ev, ok := evidenceOf(msgs[i].Content); ok {
			out = append(out, ev)
		}
	}
	// 反转成「旧→新」，读起来是时间序
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

var (
	reRC     = regexp.MustCompile(`\brc=(-?\d+)\b`)
	reArgv   = regexp.MustCompile(`argv=\[([^\]]*)\]`)
	reExec   = regexp.MustCompile(`\[EXEC (x-[0-9A-Za-z]+)\]`)
	reExecID = regexp.MustCompile(`\bexec_id=([0-9A-Za-z_-]+)`)
)

// evidenceOf — 从一条消息里取一格证据（**只摘原文，不推断**）。
//
// 两种真实现形态（都从库里读到，✗ 不是模型自述）：
//
//	① `cmd=… · rc=… · reading=…`（显式三格，任务/交接里手写的形态）
//	② 内核工具回执：`rc=0` ＋ `[EXEC x-…]` ＋ `[SIG] … argv=["zerg","code","find",…]`
//	   —— 现读真库（7252 条消息）里证据就是这个形态；`cmd=` 那格由 `argv=` 还原。
//
// 还原后的串统一成 `cmd=<argv> · rc=<n> · reading=EXEC <id>`：三格都是原文数据。
func evidenceOf(content string) (string, bool) {
	for _, ln := range strings.Split(content, "\n") {
		ln = strings.TrimSpace(ln)
		if isEvidenceLine(ln) {
			return clipRunes(ln, rotateLineMaxRune), true
		}
	}
	if !strings.Contains(content, "rc=") {
		return "", false
	}
	m := reRC.FindStringSubmatch(content)
	if m == nil {
		return "", false
	}
	cmd := "?"
	if a := reArgv.FindStringSubmatch(content); a != nil {
		// 库里存的是嵌套 JSON 串 ⇒ argv 里的引号带反斜杠（`\"zerg\"`），先还原再解。
		raw := strings.ReplaceAll(strings.ReplaceAll(a[1], `\"`, `"`), `\\`, `\`)
		var argv []string
		if json.Unmarshal([]byte("["+raw+"]"), &argv) == nil && len(argv) > 0 {
			cmd = strings.Join(argv, " ")
		}
	}
	id := ""
	if e := reExec.FindStringSubmatch(content); e != nil {
		id = e[1]
	} else if e := reExecID.FindStringSubmatch(content); e != nil {
		id = e[1]
	}
	if cmd == "?" && id == "" {
		return "", false // 只有 rc= 没有命令/凭据 ⇒ 不算证据（宁缺勿造）
	}
	reading := "（无凭据 id）"
	if id != "" {
		reading = "EXEC " + id
	}
	return clipRunes(fmt.Sprintf("cmd=%s · rc=%s · reading=%s", cmd, m[1], reading), rotateLineMaxRune), true
}

// isEvidenceLine — 一行同时带 cmd= / rc= / reading= 三格才算证据（与 `task done` 的证据口径同形）。
func isEvidenceLine(ln string) bool {
	return strings.Contains(ln, "cmd=") && strings.Contains(ln, "rc=") && strings.Contains(ln, "reading=")
}

// lastUserGoal — 原目标 = 本会话**第一条**用户消息首行（跳过换血交接头自身）；空则退会话标题。
//
// 为什么取第一条而不是末条：末条是「继续/再来」，不是目标；换血要交的是这条会话为什么存在。
func lastUserGoal(msgs []*Message, title string) string {
	for i := 0; i < len(msgs); i++ {
		if msgs[i].Role != "user" {
			continue
		}
		c := strings.TrimSpace(msgs[i].Content)
		if c == "" || strings.Contains(c, "【自动换血交接】") {
			continue
		}
		for _, ln := range strings.Split(c, "\n") {
			if ln = strings.TrimSpace(ln); ln != "" {
				return clipRunes(ln, rotateGoalMaxRune)
			}
		}
	}
	if t := strings.TrimSpace(title); t != "" {
		return clipRunes(t, rotateGoalMaxRune)
	}
	return "（会话里没有可读的用户目标）"
}

// lastAssistantLine — 末条助手消息的最后一行（原样；不推断「做到哪了」）。
func lastAssistantLine(msgs []*Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		lines := strings.Split(strings.TrimSpace(msgs[i].Content), "\n")
		for j := len(lines) - 1; j >= 0; j-- {
			if ln := strings.TrimSpace(lines[j]); ln != "" {
				return clipRunes(ln, rotateLineMaxRune)
			}
		}
	}
	return "（会话里没有助手回复）"
}

// changedFiles — 本会话改过的件（来自写审计账；三种事件归一）。
//
// 输出形如 `path:行数 行 · <event> @ <at>` —— 行数是**现读盘上件**数出来的（审计账里没有行号，
// 不编一个）。同一件多条写记录只留最后一条。
func changedFiles(auditPath, sessionID string) []string {
	raw, err := os.ReadFile(auditPath)
	if err != nil {
		return nil
	}
	type hit struct{ file, ev, at string }
	last := map[string]hit{}
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var r struct {
			At      string `json:"at"`
			Event   string `json:"event"`
			Session string `json:"session"`
			File    string `json:"file"`
			FsPath  string `json:"fs_path"`
		}
		if json.Unmarshal([]byte(ln), &r) != nil || r.Session != sessionID {
			continue
		}
		switch r.Event {
		case "edit", "fs_file_written", "fs_file_rolled_back":
		default:
			continue
		}
		f := strings.TrimSpace(r.FsPath)
		if f == "" {
			f = strings.TrimSpace(r.File)
		}
		if f == "" {
			continue
		}
		last[f] = hit{file: f, ev: r.Event, at: r.At}
	}
	if len(last) == 0 {
		return nil
	}
	keys := make([]string, 0, len(last))
	for k := range last {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > rotateFilesCap {
		keys = keys[:rotateFilesCap]
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		h := last[k]
		out = append(out, fmt.Sprintf("%s:%s 行 · %s @ %s", k, fileLines(k), h.ev, h.at))
	}
	return out
}

// fileLines — 现读盘上件的行数（相对路径按仓根解析）；读不到 ⇒ "?"（不猜）。
func fileLines(rel string) string {
	p := rel
	if !filepath.IsAbs(p) {
		p = filepath.Join(statepath.WorkspaceRoot(), rel)
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return "?"
	}
	if st.Size() > rotateCountCapB {
		return fmt.Sprintf("≥%d", 1)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "?"
	}
	if len(b) == 0 {
		return "0"
	}
	n := strings.Count(string(b), "\n")
	if !strings.HasSuffix(string(b), "\n") {
		n++
	}
	return strconv.Itoa(n)
}

// clipRunes — 按字符截断（CJK 安全）。
func clipRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
