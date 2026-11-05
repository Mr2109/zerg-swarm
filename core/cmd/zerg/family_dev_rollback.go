// family_dev_rollback.go —— ★ D3 **受限**回退门（`zerg dev rollback` · 任务单 task-1793721994829989000）。
//
// 病灶（缺口逐字）：「`dev edit` 改前**不留原件**（只记 sha256），回退无正门 ⇒ 只能重写。」
// 现状复核（本枚实测，非转述）：`dev edit` 真写前**有**一道「退点前置」
// （`devEditLandReturnPoint` ⇒ `<状态目录>/退点归档-<日期>/<压平件名>`，逐字节 = 写前整件 · 同目录另落
// 一枚可执行 `*.恢复.sh`）—— 所以「改前内容」**有时**在盘上；但读它回来的**命令面出口不存在**
// （`dev rollback` 此前是 `cmdGuarded` 的空壳：只出计划件、真跑一律拒），人只能手抄 `cp`。
// 本件补的就是这一扇**受限**的门：只退**本 session 自己改过的件**、只退**一步**、**双 sha** 留痕。
//
// ── 判据表（每一条都是拒执点，顺序 = 代码里的顺序）────────────────────────────────
//
//	① 件必须**仓内相对**且作用域合法（`declaredFilesWhy`：绝对路径 / `..` ⇒ 2）；
//	② **session 身份必须可判**：`--session <id>` > `ZERG_CHAT_SESSION` > `ZERG_SUBAGENT_SESSION`；
//	   三个都空 ⇒ **2 并点名**（不猜「大概是我」）；
//	③ 审计里该件**必须有一条本 session 的写记录**（`edit` / `fs_file_written` / 本门自己的
//	   `fs_file_rolled_back`）—— 无任何记录 ⇒ **2 点名**；有记录但**没有本 session 的** ⇒ **2 点名跨 session**
//	   （并把**末次写是谁**打出来：会话 id + 时刻）。作用域 = **只此一件**、**只此一步**：取末行，✗ 不递归历史；
//	④ 盘面**必须还是那一笔改完之后的样子**：现盘 sha256 ≠ 记录里的 `after` ⇒ **1 点名「已被他人改过，拒退」**
//	   （件一个字不动 · 不落审计）。这条是「不碰别人的改动」的牙；
//	⑤ 改前**必须有可用内容**：`before` 指纹在 `<状态目录>/退点归档-*` 里**查得到同 sha 的整件**才算可用；
//	   当时只记了 sha、没存内容（fs 写面不落退点件 / 归档被清）⇒ **2 拒执并说明** ——
//	   ✗ 绝不拿空件覆盖（那等于把「没内容」写成「内容是空的」）；
//	⑥ 改前**不在盘**（新件）⇒ **2 拒执并说明**：那种「回退」= 删件，本门**不做删件**（✗ 不把 rm 藏进回退）；
//	⑦ 真写前置与 `dev edit` 同一套**角色闸**（子代理正门 `--by subagent:<id>` ＋ `ZERG_SUBAGENT_SESSION`；
//	   其余走 `writeActorGuard`）+ 提交窗口只读（`writeGateWindowGuard` 在 `writeActorGuard` 内）；
//	⑧ 写盘 = 同目录临时件 + `rename`（原子）→ **读回对拍**（现读 sha256 必须 == 记录里的 `before`）→
//	   不等 ⇒ 按回退前内容写回并退 1；最后才落审计行。
//
// ── 审计（只增、自己的事件名、自己的字段名）───────────────────────────────────────
//
// `event = fs_file_rolled_back`，落**同一件** `edit_audit.jsonl`（`editAuditPath()` 唯一真源）。
// 两枚 sha **都是当趟实测值**：`before_sha256` = 回退前现盘（= 上一笔写的 `after`）、
// `after_sha256` = 回退后现盘（= 上一笔写的 `before`）—— 写后读回核过才落行。
// 另记**回指**：`source_event` / `source_at` / `source_before_sha256`（退的是哪一行、退到哪个指纹）
// 与 `content_path`（内容取自哪一枚退点件）。
// ★ 计划绑定（L1-T5b）：`plan_id,omitempty` —— 取值与 `fs write` / `dev edit` 同一函数 `planTraceID`（`--plan` 优先 · 缺则 `$ZERG_PLAN_ID`）；没有计划 ⇒ 键不出现（老记录形状逐字不变）。★ 不复用 `editAuditLine`（那是既有格式 ⇒ **不动**），
// 照 `fs_file_written` / `gap_ledger_written` / `approve_signed` 的先例**只增自己的键**。
//
// ★ 次序与 `dev edit` 的差别（**有意的**，理由逐条）：`dev edit` 是「审计先落盘 → 再写件」；
// 本门是「写件 → 读回核 → 再落审计」。因为回退行的两枚 sha 是**证据**（判据④就是拿 `after` 去对现盘），
// 先落行只能落「打算退成什么样」，而写坏一次就留下一条**说了谎的行**。本门的次序保证：
// **行存在 ⟺ 回退真的发生过**；审计落不下 ⇒ **按回退前内容写回**（净变化为零）—— 「没有记录的回退」
// 与「记录里没有的回退」都不留。
//
// 硬约束（本单）：✗ 不引入「保存所有旧版本」的归档机制（内容来源**只用**既有的 `退点归档-*`）；
// ✗ 不放宽任何一条既有安全判据；✗ 不动 `main.go`（命令树登记在 `cmdtable_dev.go`）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ── `--json` 字段表（K1：机器面先定 · 闭集）─────────────────────────────────────
var devRollbackFields = []string{"file", "session", "result", "source_event", "source_at",
	"before_sha256", "after_sha256", "before_bytes", "after_bytes",
	"content_path", "restore_path", "audit_path"}

// devRollbackEvent —— 本门自己的事件名（`edit_audit.jsonl` 里既有事件一位不动）。
const devRollbackEvent = "fs_file_rolled_back"

// devRollbackAuditLine —— 回退事件的审计行（**自己的**字段名 · 只增键）。
//
// 两枚 sha 都是**事实**（写后读回核过）：`Before` = 回退前现盘、`After` = 回退后现盘。
// `Source*` 三格回指「退的是哪一行」：`source_event` + `source_at` 定位行，
// `source_before_sha256` 是那一行的 `before`（= 本行的 `after` ⇒ 两行能对上账）。
type devRollbackAuditLine struct {
	At           string `json:"at"`
	Event        string `json:"event"`
	Cmd          string `json:"rollback_cmd"`
	File         string `json:"file"`
	BeforeSHA256 string `json:"before_sha256"`
	AfterSHA256  string `json:"after_sha256"`
	BeforeBytes  int64  `json:"before_bytes"`
	AfterBytes   int    `json:"after_bytes"`
	SourceEvent  string `json:"source_event"`
	SourceAt     string `json:"source_at"`
	SourceSHA256 string `json:"source_before_sha256"`
	ContentPath  string `json:"content_path"`
	RestorePath  string `json:"restore_path"`
	By           string `json:"by"`
	Actor        string `json:"actor,omitempty"`
	Session      string `json:"session,omitempty"`
	PlanID       string `json:"plan_id,omitempty"`
	AuditPath    string `json:"audit_path"`
}

// devRollbackWrite —— 审计账里「对该件的一次写」归一化后的形态。
//
// 三种事件归一（各自的字段名不同，**只在读面归一** ⇒ ✗ 不改任何既有事件格式）：
//
//	`edit`                ⇒ file / before_sha256 / after_sha256（新件那行带 `note=新建件…`）
//	`fs_file_written`      ⇒ fs_path / fs_before_sha256 / fs_after_sha256 / fs_existed
//	`fs_file_rolled_back`  ⇒ file / before_sha256 / after_sha256（本门自己落的行）
type devRollbackWrite struct {
	Event   string
	At      string
	File    string
	Before  string
	After   string
	Session string
	Existed bool
}

// devRollbackWrites 读出该件的**全部**写事件（按账内次序；坏行跳过 —— 不是本门的行）。
type devRollbackWrites struct {
	all []devRollbackWrite
}

// devRollbackReadWrites —— 读 `edit_audit.jsonl`，只留该件的写事件。整账读不到 ⇒ 错（调用方判 8）。
func devRollbackReadWrites(auditPath, fileRel string) (devRollbackWrites, error) {
	var out devRollbackWrites
	raw, err := os.ReadFile(auditPath)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil // 账还没建 ⇒ 「无记录」，不是「读不到」
		}
		return out, err
	}
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var raw struct {
			At          string `json:"at"`
			Event       string `json:"event"`
			File        string `json:"file"`
			FsPath      string `json:"fs_path"`
			BeforeSHA   string `json:"before_sha256"`
			AfterSHA    string `json:"after_sha256"`
			FsBeforeSHA string `json:"fs_before_sha256"`
			FsAfterSHA  string `json:"fs_after_sha256"`
			FsExisted   *bool  `json:"fs_existed"`
			Note        string `json:"note"`
			Session     string `json:"session"`
		}
		if json.Unmarshal([]byte(ln), &raw) != nil {
			continue
		}
		w := devRollbackWrite{At: raw.At, Session: strings.TrimSpace(raw.Session)}
		switch raw.Event {
		case "edit":
			if raw.File != fileRel {
				continue
			}
			w.Event, w.File, w.Before, w.After = "edit", raw.File, raw.BeforeSHA, raw.AfterSHA
			// 新件那一行由 `dev edit` 明写 `note=新建件（写前不存在）`（`beforeMissing` 唯一标记）。
			w.Existed = !strings.Contains(raw.Note, "新建件")
		case "fs_file_written":
			if raw.FsPath != fileRel {
				continue
			}
			w.Event, w.File, w.Before, w.After = "fs_file_written", raw.FsPath, raw.FsBeforeSHA, raw.FsAfterSHA
			w.Existed = raw.FsExisted == nil || *raw.FsExisted
		case devRollbackEvent:
			if raw.File != fileRel {
				continue
			}
			w.Event, w.File, w.Before, w.After = devRollbackEvent, raw.File, raw.BeforeSHA, raw.AfterSHA
			w.Existed = true // 本门不做删件档 ⇒ 回退行必然是「写前在盘」
		default:
			continue // 别的事件（提案 / 缺口账 / 批准件 …）不属写面
		}
		if w.After == "" || w.Before == "" {
			continue
		}
		out.all = append(out.all, w)
	}
	return out, nil
}

// devRollbackFindContent —— 在既有退点归档里按 **sha256** 找回「改前整件」。
//
// 落点规则与 `devEditLandReturnPoint` **同源**（`<状态目录>/退点归档-<日期>/<压平件名>`），
// 本函数只做**只读反查**：按日期倒序扫，逐件现算 sha256，命中才认。
// ✗ 不按 mtime / 不按「最近一次」猜 —— 认的是指纹，不是时间。
func devRollbackFindContent(stateDir, fileRel, wantSHA string) string {
	if strings.TrimSpace(stateDir) == "" || strings.TrimSpace(wantSHA) == "" {
		return ""
	}
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		return ""
	}
	dirs := []string{}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "退点归档-") {
			continue
		}
		dirs = append(dirs, e.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	safe := devEditSafeName(fileRel)
	for _, d := range dirs {
		p := filepath.Join(stateDir, d, safe)
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		if sha256Of(b) == wantSHA {
			return p
		}
	}
	return ""
}

// devRollbackAppendAudit —— 追加一行（O_APPEND · 一行一事件 · 失败即报给调用方）。
func devRollbackAppendAudit(path string, line devRollbackAuditLine) error {
	if path == "" {
		return fmt.Errorf("审计落点解析不出来（HOME / ZERG_STATE_DIR 都取不到）")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := json.Marshal(line)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(body, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// devRollbackSessionCell —— 报面上的 session 格（空 ⇒ 明写「空」，✗ 借 `orDash`：那句是「位置参数没给」）。
func devRollbackSessionCell(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（空 · 那一笔没记 session）"
	}
	return s
}

// devRollbackSessionOf —— 判「我是哪个 session」：`--session` > `ZERG_CHAT_SESSION` > `ZERG_SUBAGENT_SESSION`。
// 返回 (id, 来源说明)。全空 ⇒ ("","")，调用方据此退 2（**不猜**）。
func devRollbackSessionOf(inv *invocation) (string, string) {
	if inv.hasFlag("--session") {
		if v := strings.TrimSpace(inv.flagVal("--session")); v != "" {
			return v, "`--session`"
		}
	}
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_SESSION")); v != "" {
		return v, "ZERG_CHAT_SESSION"
	}
	if v := strings.TrimSpace(os.Getenv(fsSubagentSessionEnv)); v != "" {
		return v, fsSubagentSessionEnv
	}
	return "", ""
}

// devRollbackActorGate —— 真写的角色闸（与 `fs write` / `dev edit` **同一套**，不另立）。
// `--by subagent:<id>` ⇒ 子代理正门（要求派单方注入 `ZERG_SUBAGENT_SESSION`，返回 actor）；
// 其余 ⇒ `writeActorGuard`（含提交窗口只读）。返回 (by, actor, rc)。
func devRollbackActorGate(inv *invocation, stderr io.Writer) (string, string, int) {
	by := strings.TrimSpace(inv.flagVal("--by"))
	if strings.HasPrefix(by, fsSubagentByPrefix) {
		actor := strings.TrimSpace(strings.TrimPrefix(by, fsSubagentByPrefix))
		if actor == "" {
			inv.setErr("usage", "subagent_actor_missing", "`--by subagent:<id>` 缺子代理 id")
			fmt.Fprintf(stderr, "%s: ★ 拒执 —— `--by subagent:` 后面必须跟**子代理 id**（进审计行的 `actor`）⇒ 退码 2\n", progName)
			return "", "", exitUsage
		}
		if strings.TrimSpace(os.Getenv(fsSubagentSessionEnv)) == "" {
			inv.setErr("usage", "subagent_session_missing", "子代理正门缺 "+fsSubagentSessionEnv)
			fmt.Fprintf(stderr, "%s: ★ 拒执 —— 子代理正门要求环境变量 `%s` 非空（由**派单方**注入）⇒ 退码 2\n", progName, fsSubagentSessionEnv)
			return "", "", exitUsage
		}
		if rc := writeGateWindowGuard(inv, stderr); rc != exitOK {
			return "", "", rc
		}
		return by, actor, exitOK
	}
	if rc := writeActorGuard(inv, stderr); rc != exitOK {
		return "", "", rc
	}
	return by, "", exitOK
}

// cmdDevRollback —— `zerg dev rollback <件> [--session <id>] [--dry-run | --yes]`。
// 三态：可回退 ⇒ 0（`--dry-run` / 缺 `--yes` 只出计划件，同样 0 · 零副作用）·
// 无 session / 跨 session / 无记录 / 无内容 / 新件 ⇒ 2（逐条点名）· 盘面已被改过 ⇒ 1（拒退）。
func cmdDevRollback(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) != 1 {
		inv.setErr("usage", "bad_arity", "`dev rollback` 只收一个件路径")
		fmt.Fprintf(stderr, "%s: `dev rollback` 只收**一个**件（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		fmt.Fprintf(stderr, "用法：%s dev rollback <仓内相对件> [--session <id>] [--dry-run | --yes]\n", progName)
		return exitUsage
	}
	fileRel := strings.TrimSpace(inv.args[0])
	if why := declaredFilesWhy([]string{fileRel}); why != "" {
		inv.setErr("usage", "bad_file_path", why)
		fmt.Fprintf(stderr, "%s: %s（回退只认**仓内相对路径**）\n", progName, why)
		return exitUsage
	}
	// ② session 身份（全空 ⇒ 2 点名 · 不猜）
	sid, sidSrc := devRollbackSessionOf(inv)
	if sid == "" {
		inv.setErr("usage", "session_absent", "判不出 session")
		fmt.Fprintf(stderr, "%s: **判不出 session ⇒ 拒执**（退码 2）：`dev rollback` 只退**本 session 改过的件** —— 没有身份就判不了「谁改的」\n", progName)
		fmt.Fprintf(stderr, "  给法：`--session <会话 id>`，或让环境变量 `ZERG_CHAT_SESSION` / `%s` 非空\n", fsSubagentSessionEnv)
		return exitUsage
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		return exitBlocked
	}
	auditPath := editAuditPath()
	if auditPath == "" {
		inv.setErr("blocked", "audit_path_absent", "审计落点解析不出来")
		fmt.Fprintf(stderr, "%s: 审计落点解析不出来 ⇒ 不给结论（退码 8）\n", progName)
		return exitBlocked
	}
	abs := filepath.Join(root, filepath.FromSlash(fileRel))

	writes, werr := devRollbackReadWrites(auditPath, fileRel)
	if werr != nil {
		inv.setErr("blocked", "audit_unreadable", werr.Error())
		fmt.Fprintf(stderr, "%s: 读不了审计账 %s：%v ⇒ 不给结论（退码 8）\n", progName, auditPath, werr)
		return exitBlocked
	}
	// ③ 作用域：必须有写记录，且必须有**本 session** 的（末行 = 只退一步）
	if len(writes.all) == 0 {
		inv.setErr("usage", "no_edit_record", "该件没有写记录")
		fmt.Fprintf(stderr, "%s: **无记录 ⇒ 拒退**（退码 2）：`edit_audit.jsonl` 里没有 %s 的任何写记录（`edit` / `fs_file_written`）\n", progName, fileRel)
		fmt.Fprintf(stderr, "  口径：本门只退**走过写面**的件（`dev edit` / `fs write`）；手改直写没有前态可退 ⇒ 先走 `dev reclaim` 补审计链\n")
		return exitUsage
	}
	var mine *devRollbackWrite
	for i := len(writes.all) - 1; i >= 0; i-- {
		if writes.all[i].Session == sid {
			mine = &writes.all[i]
			break
		}
	}
	if mine == nil {
		last := writes.all[len(writes.all)-1]
		inv.setErr("usage", "cross_session", "该件不是本 session 改的")
		fmt.Fprintf(stderr, "%s: **跨 session ⇒ 拒退**（退码 2）：本 session(%s，取自 %s) 没改过 %s\n", progName, sid, sidSrc, fileRel)
		fmt.Fprintf(stderr, "  末次写是：session=%s · %s · 事件 %s\n", devRollbackSessionCell(last.Session), last.At, last.Event)
		fmt.Fprintf(stderr, "  口径：回退**只碰自己改过的件**（别人的改动用它自己的 session 退，别拿这一门替别人回滚）\n")
		return exitUsage
	}
	src := *mine

	// ④ 盘面必须还是「那一笔改完之后」的样子（不碰别人的改动）
	disk, rerr := os.ReadFile(abs)
	if rerr != nil {
		inv.setErr("failed", "target_unreadable", rerr.Error())
		fmt.Fprintf(stderr, "%s: **件读不到 ⇒ 拒退**（退码 1）：%s（%v）\n", progName, abs, rerr)
		return exitFail
	}
	diskSHA := sha256Of(disk)
	if diskSHA != src.After {
		inv.setErr("failed", "disk_changed", "现盘 sha 与记录的 after 不符")
		fmt.Fprintf(stderr, "%s: **已被他人改过，拒退**（退码 1）：%s 现盘 sha256=%s ≠ 本 session 那笔写完时的 %s（`%s` @ %s）\n",
			progName, fileRel, shortSHA(diskSHA), shortSHA(src.After), src.Event, src.At)
		fmt.Fprintf(stderr, "  口径：盘上已经不是「我改完之后」的那一版 ⇒ 再退会**顺手盖掉别人的改动** ⇒ 一个字都不动\n")
		return exitFail
	}
	// ⑥ 新件档：这种「回退」= 删件 —— 本门不做删件（✗ 不把 rm 藏进回退）
	if !src.Existed {
		inv.setErr("usage", "new_file_no_rollback", "改前不在盘（新件）")
		fmt.Fprintf(stderr, "%s: **改前不在盘（新件）⇒ 拒退**（退码 2）：%s 是 %s 那一笔**新建**的，回到改前态 = **删件**\n", progName, fileRel, src.Event)
		fmt.Fprintf(stderr, "  口径：本门只做「写回改前内容」，✗ 不做删件（删件有它自己的正门与判据，不塞进回退里）\n")
		return exitUsage
	}
	// ⑤ 改前必须有**可用内容**（按指纹在退点归档里反查；查不到 ⇒ 拒，绝不用空件覆盖）
	contentPath := devRollbackFindContent(stateDirOf(), fileRel, src.Before)
	if contentPath == "" {
		inv.setErr("usage", "content_unavailable", "改前内容不在了")
		fmt.Fprintf(stderr, "%s: **无内容可回 ⇒ 拒执**（退码 2）：%s 那笔写前的指纹是 %s，但 `<状态目录>/退点归档-*` 里**没有同 sha 的整件**\n",
			progName, src.Event, shortSHA(src.Before))
		fmt.Fprintf(stderr, "  为什么拒：当时**只记了 sha、没存内容**（`fs_file_written` 不落退点件 / 归档已被清 / 那是手改直写）—— 拿空件或猜一份内容覆盖 = 把「不知道」写成「是空的」\n")
		fmt.Fprintf(stderr, "  下一步：拿真前态件走 `%s dev reclaim <件> --pre <件>=<改前整件>` 补审计链，或按 `%s` 的 `before_sha256` 自己找回那一版\n", progName, src.Event)
		return exitUsage
	}
	content, cerr := os.ReadFile(contentPath)
	if cerr != nil || sha256Of(content) != src.Before {
		inv.setErr("usage", "content_unverified", "退点件内容对不上指纹")
		fmt.Fprintf(stderr, "%s: **内容对不上指纹 ⇒ 拒执**（退码 2）：退点件 %s 读不回 / 现算 sha256 ≠ %s\n", progName, contentPath, shortSHA(src.Before))
		return exitUsage
	}

	real := inv.yes && !inv.dryRun
	row := map[string]string{
		"file": fileRel, "session": sid, "source_event": src.Event, "source_at": src.At,
		"before_sha256": shortSHA(diskSHA), "after_sha256": shortSHA(src.Before),
		"before_bytes": fmt.Sprintf("%d", len(disk)), "after_bytes": fmt.Sprintf("%d", len(content)),
		"content_path": contentPath, "restore_path": "", "audit_path": auditPath, "result": "planned",
	}
	// 计划面（干跑 / 缺 --yes）：零副作用 —— 不建目录、不落审计、不碰件
	if !real {
		fmt.Fprintf(stdout, "计划件：回退 %s\n", fileRel)
		// ★ L1-T8：计划件表头补**计划号**那一格（取值口 `planTraceID` · 只呈现不拦 —— 本命令干跑零副作用）。
		fmt.Fprintf(stdout, "  计划件   : %s\n", planTraceLabel(planTraceID(inv)))
		fmt.Fprintf(stdout, "  判据 ①②③④⑤ 全过：session=%s（%s）· 记录=%s @ %s\n", sid, sidSrc, src.Event, src.At)
		fmt.Fprintf(stdout, "  前（现盘）  : sha256=%s · %d 字节\n", diskSHA, len(disk))
		fmt.Fprintf(stdout, "  后（改前态）: sha256=%s · %d 字节（内容件 %s）\n", src.Before, len(content), contentPath)
		fmt.Fprintf(stderr, "%s: （--dry-run / 缺 --yes：只出计划件 · 零副作用 —— 未退、未落审计）\n", progName)
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row})
		}
		return exitOK
	}

	// ⑦ 真写角色闸（与 dev edit / fs write 同一套）
	by, actor, rc := devRollbackActorGate(inv, stderr)
	if rc != exitOK {
		return rc
	}
	if by == "" {
		by = "（未声明）"
	}
	mode := os.FileMode(0o644)
	if st, serr := os.Stat(abs); serr == nil {
		mode = st.Mode().Perm()
	}
	// 本次回退也落一枚自己的退点（改前 = 现盘内容）⇒ 一步一档、可被下一次回退打开（✗ 递归抓历史）
	_, restorePath, rpErr := devEditLandReturnPoint(abs, fileRel, disk, diskSHA, false)
	if rpErr != nil {
		inv.setErr("failed", "rollback_point_unlanded", rpErr.Error())
		fmt.Fprintf(stderr, "%s: **本次退点落不下 ⇒ 拒退**（fail-closed）：%v（件一个字节未动）\n", progName, rpErr)
		return exitFail
	}
	// 原子写：同目录临时件 + rename
	tmp := abs + fmt.Sprintf(".zergrollback-tmp-%d", os.Getpid())
	if werr := os.WriteFile(tmp, content, mode); werr != nil {
		inv.setErr("failed", "write_failed", "临时件写不进")
		fmt.Fprintf(stderr, "%s: 临时件写不进（%s）：%v ⇒ 一个字节都没落\n", progName, tmp, werr)
		return exitFail
	}
	if werr := os.Rename(tmp, abs); werr != nil {
		_ = os.Remove(tmp)
		inv.setErr("failed", "write_failed", "rename 落件失败")
		fmt.Fprintf(stderr, "%s: rename 落件失败（%s）：%v ⇒ 临时件已删、目标件未动\n", progName, abs, werr)
		return exitFail
	}
	// ⑧ 读回对拍：现读 sha256 必须 == 记录里那一笔写前的指纹
	back, berr := os.ReadFile(abs)
	if berr != nil || sha256Of(back) != src.Before {
		_ = os.WriteFile(abs, disk, mode)
		inv.setErr("failed", "readback_mismatch", "写后读回对拍不等 ⇒ 已写回")
		got := ""
		if berr == nil {
			got = shortSHA(sha256Of(back))
		}
		fmt.Fprintf(stderr, "%s: **写后读回对拍不等 ⇒ 已按回退前内容写回**（退码 1）：现读 %s ≠ 期望 %s\n", progName, orDash(got), shortSHA(src.Before))
		return exitFail
	}
	// 审计：行存在 ⟺ 回退真发生过；落不下 ⇒ 写回（净变化为零）
	line := devRollbackAuditLine{
		At: time.Now().Format(time.RFC3339), Event: devRollbackEvent, Cmd: "dev rollback",
		File: fileRel, BeforeSHA256: diskSHA, AfterSHA256: src.Before,
		BeforeBytes: int64(len(disk)), AfterBytes: len(back),
		SourceEvent: src.Event, SourceAt: src.At, SourceSHA256: src.Before,
		ContentPath: contentPath, RestorePath: restorePath,
		By: by, Actor: actor, Session: sid, AuditPath: auditPath,
		PlanID: planTraceID(inv),
	}
	if aerr := devRollbackAppendAudit(auditPath, line); aerr != nil {
		_ = os.WriteFile(abs, disk, mode)
		inv.setErr("failed", "audit_unwritable", aerr.Error())
		fmt.Fprintf(stderr, "%s: **审计落不下 ⇒ 已按回退前内容写回**（退码 1 · 不收无记录的回退）：%v\n", progName, aerr)
		return exitFail
	}
	row["result"] = "rolled_back"
	row["restore_path"] = restorePath
	fmt.Fprintf(stdout, "已回退 %s · %d → %d 字节\n", fileRel, len(disk), len(back))
	fmt.Fprintf(stdout, "  前（回退前现盘）: sha256=%s\n", diskSHA)
	fmt.Fprintf(stdout, "  后（回到改前态）: sha256=%s\n", src.Before)
	fmt.Fprintf(stdout, "  退的是      : %s @ %s（session=%s）\n", src.Event, src.At, src.Session)
	fmt.Fprintf(stdout, "  内容来源    : %s\n", contentPath)
	fmt.Fprintf(stdout, "  本次退点    : %s（下一次 `dev rollback` 可退回这一版）\n", restorePath)
	fmt.Fprintf(stdout, "  审计        : %s（event=%s · 只增一行 · 双 sha）\n", auditPath, devRollbackEvent)
	if actor != "" {
		fmt.Fprintf(stderr, "%s: ★ 子代理正门（actor=%s · session=%s）—— 回退已落审计 %s\n", progName, actor, sid, devRollbackEvent)
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row})
	}
	return exitOK
}
