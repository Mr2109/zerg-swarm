// family_memory.go —— `zerg memory` 族：虫族记忆（MEMORY.md / USER.md）的**命令面**（ls / add / rm / show）。
//
// 病灶（现读）：记忆**早就在运行期** —— `core/internal/memory` 是完整的叶子包
// （条目式存储 · 2200/1375 预算 · 批量原子 `Apply` · 威胁扫描 ＋ 出处分级 `provenance`），
// 而**命令面零对应** ⇒ 人看不见记住了什么、也改不了一条（只能指望模型自己调工具）。
// 本件把 `Entries`（读）与 `Apply`（写）两个现成口接出正门。
//
// 四条硬口径：
//
//	① **零第二份口径**：条目切分 / 去重 / 预算 / 歧义判定 / 威胁扫描**只由 memory 包做**。
//	   本件不解析 MEMORY.md、不自己算总量（用量一律取 `Apply` 回带的 `Result.Usage`），
//	   也**不复制**包的条目分隔符与文件名字面量（路径只报 `ScopeDir`）。
//	② **序号 = `Entries` 下标 + 1**（文件顺序 = 显示顺序）：`ls` 打的就是 `rm <序号>` / `show <序号>`
//	   认的那个数 —— 两个面同一把尺，不各数一套。
//	③ **写面 D2 三态**（同 `skill new|rm`）：`--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 ·
//	   审计先落盘（写不进 `<状态目录>/memory_audit.jsonl` 就不改记忆）· 写完**回读核对**。
//	④ **超容量不许原地失败**：`add` 撞 2200/1375 ⇒ rc=10 并明说「**要同批腾位**」——
//	   单条 add 腾不出空间，得先 `rm` 腾位，或走模型侧一条 `Apply` 里「删旧 ＋ 加新」一次落盘。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mr2109/zerg-swarm/core/internal/memory"
	"github.com/Mr2109/zerg-swarm/core/internal/redact"
)

// ── 显示面 ──────────────────────────────────────────────────────────────────
// ★ `--json` 字段表**不在这里**：`cmdtable_memory.go` 每条 `fields:` 写 `[]string{…}` 字面量
// （契约脚本直读那一行）。本件只放**人面**的列（与 `skill ls` 同形：显示列 ⊂ 字段面）。
var (
	// memoryLsDisplay —— **缺省**列（`--usage` 不给时的唯一样子）。
	// ★ 这一份是兼容面：一个字段都不许动/加 —— 加了就等于改了旧输出。
	memoryLsDisplay = []string{"index", "target", "chars", "text"}
	// memoryLsUsageDisplay —— `--usage` 档的列（旧四列 ＋ 出处）。
	// 为什么要另一份而不是直接加进上面：T3 只要求「`--usage` 能看到总量与出处」，
	// 而兼容口径要求**不带旗标时逐字不变** ⇒ 两档各一份，比在输出里做条件拼接更干净。
	memoryLsUsageDisplay = []string{"index", "target", "chars", "source", "text"}
	memoryAddDisplay     = []string{"result", "index", "target", "scope", "usage", "text"}
	memoryRmDisplay      = []string{"result", "index", "target", "scope", "usage", "text"}
	memoryShowDisplay    = []string{"index", "target", "scope", "chars", "text"}
)

const (
	memoryScopeDefault  = "global" // 缺省作用域（与 memory 包 `scopeGlobal` 同值）
	memoryTargetDefault = "memory" // 缺省目标：个人笔记（`user` = 用户画像，另一份）
)

// memoryStore —— 唯一打开口：`memory.Open("")` 走包自己的根解析
// （`ZERG_MEMORY_DIR` → 默认 `~/.zerg/memory`）。本件 ✗ 不另立第二个默认根。
func memoryStore() *memory.Store { return memory.Open("") }

// memoryScopeOf —— `--scope` 的**结构性校验**（执行前判）。
//
// 为什么先判而不是交给包去 normalize：`normalizeScope` 会把 `../x` 悄悄吃掉变成 `x`,
// 于是「人以为写到了 A、其实落在 B」永远查不出来。本件只放行包**承诺过**的两种形状
// （`global` | `agents/<id>`），其余一律退 2 并说清形状。
func memoryScopeOf(inv *invocation) (string, string) {
	s := strings.TrimSpace(inv.flagVal("--scope"))
	if s == "" {
		return memoryScopeDefault, ""
	}
	if s == "global" {
		return s, ""
	}
	if id, ok := strings.CutPrefix(s, "agents/"); ok &&
		id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`) {
		return s, ""
	}
	return "", "`--scope` 只认 `global` 或 `agents/<id>`（一层 · 不含 `..` 与路径分隔符）"
}

// memoryTargetOf —— `--target` 的现读（`memory` = MEMORY.md · `user` = USER.md）。
func memoryTargetOf(inv *invocation) (memory.Target, string) {
	switch t := strings.ToLower(strings.TrimSpace(inv.flagVal("--target"))); t {
	case "", memoryTargetDefault:
		return memory.TargetMemory, ""
	case "user":
		return memory.TargetUser, ""
	default:
		return "", fmt.Sprintf("`--target %s` 不认（只认 memory / user）", t)
	}
}

// memoryLimitOf —— 该 target 的预算（唯一真源 = `memory.Limits()`）。
func memoryLimitOf(t memory.Target) int {
	m, u := memory.Limits()
	if t == memory.TargetUser {
		return u
	}
	return m
}

// memoryRows —— 条目 → 机器行（序号从 1 起 · 与 `rm <序号>` 同一把尺）。
func memoryRows(scope string, t memory.Target, es []string) []map[string]string {
	rows := make([]map[string]string, 0, len(es))
	for i, e := range es {
		rows = append(rows, map[string]string{
			"index":  strconv.Itoa(i + 1),
			"scope":  scope,
			"target": string(t),
			"chars":  strconv.Itoa(utf8.RuneCountInString(e)),
			"text":   e,
		})
	}
	return rows
}

// memoryIndexOf —— 条目文本 → 序号（1 起 · 不在册 ⇒ 0）。
func memoryIndexOf(es []string, text string) int {
	for i, e := range es {
		if e == text {
			return i + 1
		}
	}
	return 0
}

// ── 出处（provenance）读取 ───────────────────────────────────────────────────
//
// 为什么命令面自己读这份件：memory 包把 provenance 的**写**面（`writeProvenanceLocked`）与
// **渲染**面留给自己，读口 `loadProvenance` **未导出** ⇒ 命令面拿不到出处。本件只读、不写、
// 不建件，口径**逐字照包内实现**（`core/internal/memory/memory.go:474-498`）：
//
//	· 位置 = `<ScopeDir(scope)>/provenance.json`（**scope 级**，一份覆盖 MEMORY.md 与 USER.md）；
//	· 形状 = `map[条目内容 sha256]{source, ts, sum}`（本件只取 source）；
//	· 键   = `sha256(条目原文)` 的小写十六进制 —— 与 `memoryEntrySHA` **同算法**（同包同值）。
//
// 缺失 / 损坏 / 非 JSON ⇒ 空表（与包内 `loadProvenance` 同宽容：provenance 是增量元数据，
// 丢了不阻断读写）⇒ 显示面落 `-`，**不猜**出处（猜出来的「model」比「不知道」更坏）。
func memoryProvenance(dir string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(filepath.Join(dir, "provenance.json"))
	if err != nil {
		return out
	}
	var raw map[string]struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return out
	}
	for sum, v := range raw {
		if v.Source != "" {
			out[sum] = v.Source
		}
	}
	return out
}

// memorySourceOf —— 条目原文 → 出处（不在册 ⇒ `-`）。
func memorySourceOf(prov map[string]string, text string) string {
	if s, ok := prov[memoryEntrySHA(text)]; ok && s != "" {
		return s
	}
	return "-"
}

// memoryReadBlocked —— 「读不到 ≠ 没有」：`Entries` 报错 ⇒ rc=8，**绝不**当成空清单往下走
// （当成空会让后面的 add 在「以为记忆是空的」基础上覆盖既有内容）。
func memoryReadBlocked(inv *invocation, stderr io.Writer, scope string, t memory.Target, err error) int {
	inv.setErr("blocked", "memory_unreadable", err.Error())
	fmt.Fprintf(stderr, "%s: 读不了 scope=%s target=%s 的记忆（%v）⇒ 不给结论（退码 8）\n", progName, scope, t, err)
	fmt.Fprintf(stderr, "下一步：`%s memory ls --scope %s --target %s` 重试；仍报错就看 <记忆根>/%s 的权限与编码\n",
		progName, scope, t, scope)
	return exitBlocked
}

// cmdMemoryLs —— `zerg memory ls [--usage] [--scope <s>] [--target memory|user] [--grep <词>] [--limit <N>] [--json <字段>]`。
//
// `--usage`（T3）：先打**一行**用量汇总（`用量 x/上限 字符 · n 条`），并把 `source` 列摊开。
// 不带这枚旗标 ⇒ 列与行、stdout / stderr **逐字节**都是改前那一份（兼容面，单测用固定输入对拍）。
func cmdMemoryLs(inv *invocation, stdout, stderr io.Writer) int {
	scope, why := memoryScopeOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_scope", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		fmt.Fprintf(stderr, "形态：%s memory ls [--scope global|agents/<id>] [--target memory|user] [--json <字段>]\n", progName)
		return exitUsage
	}
	tgt, why := memoryTargetOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_target", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	st := memoryStore()
	es, err := st.Entries(scope, tgt)
	if err != nil {
		return memoryReadBlocked(inv, stderr, scope, tgt, err)
	}
	rows := memoryRows(scope, tgt, es)
	// `--usage` 档：列换成「旧四列 ＋ source」，并把每条出处补进行里。
	// ★ `inv.hasFlag` 只认**解析面收下**的旗标（kv）⇒ 不给就是 false，旧路径一个字节不动。
	display := memoryLsDisplay
	if inv.hasFlag("--usage") {
		display = memoryLsUsageDisplay
		prov := memoryProvenance(st.ScopeDir(scope))
		for _, r := range rows {
			r["source"] = memorySourceOf(prov, r["text"])
		}
	}
	// 统一收窄口（T84）：`--grep` 逐行文本滤 · `--limit` 保尾砍头（缺省 20 · 0 = 不分页 · 砍条自报）。
	narrowed, nrc := listNarrow(inv, stderr, display, rows)
	if nrc != exitOK {
		return nrc
	}
	fmt.Fprintf(stderr, "%s: 记忆根 %s · scope %s · target %s · %d 条（序号 = `rm <序号>` / `show <序号>` 认的那个数 · 上限 %d chars）\n",
		progName, st.Root(), scope, tgt, len(es), memoryLimitOf(tgt))
	if inv.hasFlag("--usage") {
		// 用量数字**只由包算**：`Store.Usage` = 条目数以 `"\n§\n"` 连接后的 rune 数 ＋ 该 target 的预算
		// ⇒ 与 `Apply` 回带的 `Result.Usage` / `memory.Limits()` 同一把尺；本件不自己 join、
		// 不自己数（口径①：零第二份口径）。
		n, chars, limit := st.Usage(scope, tgt)
		// 机器面（`--json`）的 stdout 只许是 JSON 信封 ⇒ 汇总行走 stderr（人面才进 stdout）。
		if inv.jsonGiven {
			fmt.Fprintf(stderr, "用量 %d/%d 字符 · %d 条\n", chars, limit, n)
		} else {
			fmt.Fprintf(stdout, "用量 %d/%d 字符 · %d 条\n", chars, limit, n)
		}
	}
	return listCmd(inv, stdout, stderr, display, narrowed)
}

// cmdMemoryShow —— `zerg memory show <序号> [--scope <s>] [--target memory|user] [--json <字段>]`。
//
// 正文走 stdout（说明行走 stderr）⇒ 可 `zerg memory show 3 | pbcopy`，也可与 `ls` 的 `text` 列逐字对拍。
func cmdMemoryShow(inv *invocation, stdout, stderr io.Writer) int {
	scope, why := memoryScopeOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_scope", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	tgt, why := memoryTargetOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_target", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	st := memoryStore()
	es, err := st.Entries(scope, tgt)
	if err != nil {
		return memoryReadBlocked(inv, stderr, scope, tgt, err)
	}
	arg := ""
	if len(inv.args) > 0 {
		arg = strings.TrimSpace(inv.args[0])
	}
	idx, aerr := strconv.Atoi(arg)
	if arg == "" || aerr != nil || idx < 1 || idx > len(es) {
		inv.setErr("usage", "bad_index", "序号不在册")
		if arg == "" {
			fmt.Fprintf(stderr, "%s: `memory show` 要给序号（`%s memory ls` 的 `index` 列就是它）⇒ 退码 2\n", progName, progName)
		} else {
			fmt.Fprintf(stderr, "%s: 序号 %q 不在册（scope %s · target %s 现读 %d 条 · 序号从 1 起）⇒ 退码 2\n",
				progName, arg, scope, tgt, len(es))
			fmt.Fprintf(stderr, "可用序号：1..%d\n", len(es))
		}
		return exitUsage
	}
	text := es[idx-1]
	// 出处（T3）：取 `<scope>/provenance.json` 的 source；不在册 ⇒ `-`。
	src := memorySourceOf(memoryProvenance(st.ScopeDir(scope)), text)
	row := map[string]string{
		"index":  strconv.Itoa(idx),
		"scope":  scope,
		"target": string(tgt),
		"chars":  strconv.Itoa(utf8.RuneCountInString(text)),
		"text":   text,
		"source": src,
		"dir":    st.ScopeDir(scope),
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, fieldListOf(inv.path), row)
	}
	fmt.Fprint(stdout, text)
	fmt.Fprint(stdout, "\n")
	fmt.Fprintf(stderr, "%s: scope %s · target %s · 第 %d 条 · %d chars · 出处 %s · 落点 %s\n",
		progName, scope, tgt, idx, utf8.RuneCountInString(text), src, st.ScopeDir(scope))
	return exitOK
}

// cmdMemoryAdd —— `zerg memory add --text <一句> [--scope <s>] [--target memory|user] [--source user|model|tool|web] [--dry-run | --yes]`。
//
// 一条 add 只落**一条**条目（含分隔符的文本 ⇒ 退 2：那等于一次塞两条，序号面会错乱）。
// 幂等：同一条已在册 ⇒ `result=unchanged`，不写审计、不碰件（同 `skill edit` 的 P-031 口径）。
func cmdMemoryAdd(inv *invocation, stdout, stderr io.Writer) int {
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	text := strings.TrimSpace(inv.flagVal("--text"))
	// 危险档 ⇒ dispatch 不叫 posarity 闸（`main.go:685-687`）⇒ 位置参数在这里自己点名：
	// `memory add 某条` 不许静默忽略（正文只认 `--text`）。
	if len(inv.args) > 0 {
		quoted := make([]string, 0, len(inv.args))
		for _, a := range inv.args {
			quoted = append(quoted, fmt.Sprintf("%q", a))
		}
		inv.setErr("usage", "extra_positional", "多余位置参数")
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s memory add` 不收位置参数 —— 正文走 `--text <一句>`）⇒ 退码 2 · 未写任何条目\n",
			progName, strings.Join(quoted, " "), progName)
		return exitUsage
	}
	if text == "" {
		inv.setErr("usage", "text_required", "缺 --text")
		fmt.Fprintf(stderr, "%s: `memory add` 要给 `--text <一句话事实>` ⇒ 退码 2（空条目等于没记）\n", progName)
		fmt.Fprintf(stderr, "形态：%s memory add --text <一句> [--scope global|agents/<id>] [--dry-run | --yes]\n", progName)
		return exitUsage
	}
	if strings.Contains(text, "\n§\n") {
		inv.setErr("usage", "text_multi_entry", "--text 含条目分隔符")
		fmt.Fprintf(stderr, "%s: `--text` 里含条目分隔符（一段 `§` 独占一行）—— 一条 add 只落一条条目；要记两件事就发两次 ⇒ 退码 2\n", progName)
		return exitUsage
	}
	scope, why := memoryScopeOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_scope", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	tgt, why := memoryTargetOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_target", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	src := strings.ToLower(strings.TrimSpace(inv.flagVal("--source")))
	switch src {
	case "":
		src = "user" // 人在终端敲的 ⇒ 可信出处（勿把人的话记成 model 自己编的）
	case "user", "model", "tool", "web":
	default:
		inv.setErr("usage", "bad_source", "--source 只认 user/model/tool/web")
		fmt.Fprintf(stderr, "%s: `--source %s` 不认（只认 user / model / tool / web）⇒ 退码 2\n", progName, src)
		return exitUsage
	}

	st := memoryStore()
	before, err := st.Entries(scope, tgt)
	if err != nil {
		return memoryReadBlocked(inv, stderr, scope, tgt, err)
	}
	limit := memoryLimitOf(tgt)
	sha := memoryEntrySHA(text)
	row := map[string]string{
		"result": "", "index": strconv.Itoa(len(before) + 1), "scope": scope, "target": string(tgt),
		"chars": strconv.Itoa(utf8.RuneCountInString(text)), "text": redact.String(text),
		"usage": "（未写 —— 本次不动盘）", "entry_count": strconv.Itoa(len(before)),
	}
	if at := memoryIndexOf(before, text); at > 0 {
		row["result"], row["index"] = "unchanged", strconv.Itoa(at)
		fmt.Fprintf(stderr, "%s: 这一条已在册（第 %d 条 · 逐字相同）⇒ 一个字节都不写\n", progName, at)
		return listCmd(inv, stdout, stderr, memoryAddDisplay, []map[string]string{row})
	}
	if !inv.yes {
		row["result"] = "planned"
		fmt.Fprintf(stderr, "%s: 干跑 —— 将在 scope %s target %s 追加第 %d 条（%d chars · 上限 %d · sha256 %s）· **零写**\n",
			progName, scope, tgt, len(before)+1, utf8.RuneCountInString(text), limit, shortSHA(sha))
		return listCmd(inv, stdout, stderr, memoryAddDisplay, []map[string]string{row})
	}

	auditPath := memoryAuditPath()
	line := memoryAuditLine{At: time.Now().Format(time.RFC3339), Event: "memory_add", Scope: scope, Target: string(tgt),
		Index: len(before) + 1, Chars: utf8.RuneCountInString(text), SHA256: sha, Root: st.Root(),
		By: memoryBy(inv), AuditPath: auditPath}
	if err := appendMemoryAudit(auditPath, line); err != nil {
		inv.setErr("blocked", "audit_unwritable", err.Error())
		fmt.Fprintf(stderr, "%s: **审计落不下盘 ⇒ 拒执**：%v（退码 8 · 记忆未改动）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`%s doctor`（看状态目录/审计落点可写性）\n", progName)
		return exitBlocked
	}
	res := st.Apply(scope, tgt, []memory.Op{{Action: "add", Content: text, Source: src}})
	if !res.Success {
		return memoryApplyFail(inv, stderr, res, tgt)
	}
	// 回读核对（写面报成功的唯一依据：盘上真读得到这一条）
	//
	// ★ 2026-11-07（记忆与技能批次 · T12 收口）：写入路径会把凭据形态打码成 [REDACTED]，
	//   所以这里必须**两趟比**：先按原文，再按脱敏后的形态。只比原文会把「脱敏成功」误报成写失败
	//   （实测：`zerg memory add --text 'token=abcdef123456'` 曾因此 rc=1）。
	after, rerr := st.Entries(scope, tgt)
	if rerr != nil {
		inv.setErr("failed", "writeback_unreadable", rerr.Error())
		fmt.Fprintf(stderr, "%s: 写后回读失败（%v）⇒ 报失败、不报成功（审计已留痕 %s）\n", progName, rerr, auditPath)
		return exitFail
	}
	if memoryIndexOf(after, text) == 0 && memoryIndexOf(after, redact.String(text)) == 0 {
		inv.setErr("failed", "writeback_mismatch", "回读不到刚写入的条目")
		fmt.Fprintf(stderr, "%s: **回读不到刚写的那一条** ⇒ 报失败、不报成功（审计 %s）\n", progName, auditPath)
		return exitFail
	}
	row["result"], row["index"] = "created", strconv.Itoa(memoryIndexOf(after, text))
	row["usage"], row["entry_count"] = res.Usage, strconv.Itoa(res.EntryCount)
	fmt.Fprintf(stderr, "%s: 已记第 %d 条（scope %s · target %s · 用量 %s）· 审计 %s\n",
		progName, memoryIndexOf(after, text), scope, tgt, res.Usage, auditPath)
	return listCmd(inv, stdout, stderr, memoryAddDisplay, []map[string]string{row})
}

// cmdMemoryRm —— `zerg memory rm <序号> | --text <片段> [--scope <s>] [--target memory|user] [--dry-run | --yes]`。
//
// **唯一命中才删**：`--text` 命中多条不同条目 ⇒ 退 2 并**列出候选**（序号 ＋ 原文），不赌第一条。
// 删的是整条（memory 包的 remove 语义），不做「条目内改字」（那归模型侧 replace）。
func cmdMemoryRm(inv *invocation, stdout, stderr io.Writer) int {
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	scope, why := memoryScopeOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_scope", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	tgt, why := memoryTargetOf(inv)
	if why != "" {
		inv.setErr("usage", "bad_target", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	arg := ""
	if len(inv.args) > 0 {
		arg = strings.TrimSpace(inv.args[0])
	}
	// 危险档命令 dispatch 不叫 posarity 闸（见 posarity_test.go 的闸外棘轮）⇒ 多余位置参数
	// 必须在这里自己点名，否则 `rm 1 2` 会静默吞掉第二枚（本族最恨的那种病）。
	if len(inv.args) > 1 {
		quoted := make([]string, 0, len(inv.args)-1)
		for _, a := range inv.args[1:] {
			quoted = append(quoted, fmt.Sprintf("%q", a))
		}
		inv.setErr("usage", "extra_positional", "多余位置参数")
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s memory rm` 只收 1 个位置参数）⇒ 退码 2 · 未删任何条目\n",
			progName, strings.Join(quoted, " "), progName)
		return exitUsage
	}
	frag := strings.TrimSpace(inv.flagVal("--text"))
	if (arg == "") == (frag == "") {
		inv.setErr("usage", "target_required", "序号与 --text 必须恰好给一个")
		fmt.Fprintf(stderr, "%s: 给且只给一种定位：`memory rm <序号>` 或 `memory rm --text <片段>` ⇒ 退码 2\n", progName)
		fmt.Fprintf(stderr, "形态：%s memory rm <序号|--text <片段>> [--scope global|agents/<id>] [--dry-run | --yes]\n", progName)
		return exitUsage
	}

	st := memoryStore()
	before, err := st.Entries(scope, tgt)
	if err != nil {
		return memoryReadBlocked(inv, stderr, scope, tgt, err)
	}
	idx, text := 0, ""
	if arg != "" {
		n, aerr := strconv.Atoi(arg)
		if aerr != nil || n < 1 || n > len(before) {
			inv.setErr("usage", "bad_index", "序号不在册")
			fmt.Fprintf(stderr, "%s: 序号 %q 不在册（scope %s · target %s 现读 %d 条 · 序号从 1 起）⇒ 退码 2\n",
				progName, arg, scope, tgt, len(before))
			fmt.Fprintf(stderr, "可用序号：1..%d\n", len(before))
			return exitUsage
		}
		idx, text = n, before[n-1]
	} else {
		hits := make([]int, 0, 2)
		for i, e := range before {
			if strings.Contains(e, frag) {
				hits = append(hits, i)
			}
		}
		switch {
		case len(hits) == 0:
			inv.setErr("usage", "text_absent", "没有条目含该片段")
			fmt.Fprintf(stderr, "%s: 没有条目含 %q（scope %s · target %s 现读 %d 条）⇒ 退码 2\n", progName, frag, scope, tgt, len(before))
			fmt.Fprintf(stderr, "下一步：`%s memory ls --scope %s --target %s` 看原文\n", progName, scope, tgt)
			return exitUsage
		case len(hits) > 1:
			inv.setErr("usage", "text_ambiguous", "--text 命中多条")
			fmt.Fprintf(stderr, "%s: `--text %s` 命中 %d 条不同条目 —— **不删**（退码 2）；请用序号或更长的片段：\n",
				progName, frag, len(hits))
			for _, i := range hits {
				fmt.Fprintf(stderr, "  第 %d 条：%s\n", i+1, memoryClip(before[i]))
			}
			return exitUsage
		}
		idx, text = hits[0]+1, before[hits[0]]
	}

	sha := memoryEntrySHA(text)
	row := map[string]string{
		"result": "", "index": strconv.Itoa(idx), "scope": scope, "target": string(tgt),
		"chars": strconv.Itoa(utf8.RuneCountInString(text)), "text": text,
		"usage": "（未写 —— 本次不动盘）", "entry_count": strconv.Itoa(len(before)),
	}
	auditPath := memoryAuditPath()
	if !inv.yes {
		row["result"] = "planned"
		fmt.Fprintf(stderr, "%s: 干跑 —— 将删第 %d 条（%d chars · sha256 %s）· **零写**；删后 %d 条\n",
			progName, idx, utf8.RuneCountInString(text), shortSHA(sha), len(before)-1)
		return listCmd(inv, stdout, stderr, memoryRmDisplay, []map[string]string{row})
	}
	line := memoryAuditLine{At: time.Now().Format(time.RFC3339), Event: "memory_rm", Scope: scope, Target: string(tgt),
		Index: idx, Chars: utf8.RuneCountInString(text), SHA256: sha, Root: st.Root(),
		By: memoryBy(inv), AuditPath: auditPath}
	if err := appendMemoryAudit(auditPath, line); err != nil {
		inv.setErr("blocked", "audit_unwritable", err.Error())
		fmt.Fprintf(stderr, "%s: **审计落不下盘 ⇒ 拒执**：%v（退码 8 · 记忆未改动）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`%s doctor`（看状态目录/审计落点可写性）\n", progName)
		return exitBlocked
	}
	res := st.Apply(scope, tgt, []memory.Op{{Action: "remove", OldText: text}})
	if !res.Success {
		return memoryApplyFail(inv, stderr, res, tgt)
	}
	// 回读核对：那一条真没了 ＋ 只少了这一条（防「删多了」）
	after, rerr := st.Entries(scope, tgt)
	if rerr != nil {
		inv.setErr("failed", "writeback_unreadable", rerr.Error())
		fmt.Fprintf(stderr, "%s: 写后回读失败（%v）⇒ 报失败、不报成功（审计已留痕 %s）\n", progName, rerr, auditPath)
		return exitFail
	}
	if memoryIndexOf(after, text) != 0 {
		inv.setErr("failed", "writeback_mismatch", "回读仍看得到刚删的条目")
		fmt.Fprintf(stderr, "%s: **回读仍看得到刚删那一条** ⇒ 报失败、不报成功（审计 %s）\n", progName, auditPath)
		return exitFail
	}
	if len(after) != len(before)-1 {
		inv.setErr("failed", "writeback_mismatch", "删后条数不符（疑似多删/少删）")
		fmt.Fprintf(stderr, "%s: 删前 %d 条 / 删后 %d 条（应 %d）⇒ 报失败、不报成功（审计 %s）\n",
			progName, len(before), len(after), len(before)-1, auditPath)
		return exitFail
	}
	row["result"], row["usage"], row["entry_count"] = "removed", res.Usage, strconv.Itoa(res.EntryCount)
	fmt.Fprintf(stderr, "%s: 已删第 %d 条（scope %s · target %s · 剩 %d 条 · 用量 %s）· 审计 %s\n",
		progName, idx, scope, tgt, len(after), res.Usage, auditPath)
	fmt.Fprintf(stderr, "（memory 包是原子写、无备份：要留底就先 `%s memory show %d` 抄走）\n", progName, idx)
	return listCmd(inv, stdout, stderr, memoryRmDisplay, []map[string]string{row})
}

// ── 失败面 ──────────────────────────────────────────────────────────────────

// memoryApplyFail —— `Apply` 被拒的落点。**超预算单列一档**（资源不足 10 ＋ 明说「要同批腾位」），
// 其余按 memory 包回带的 `Error`/`Hint` 原样报（✗ 本件不改写它的措辞、不另造判据）。
func memoryApplyFail(inv *invocation, stderr io.Writer, res memory.Result, tgt memory.Target) int {
	limit := memoryLimitOf(tgt)
	fmt.Fprintf(stderr, "%s: %s\n", progName, res.Error)
	if res.Usage != "" {
		fmt.Fprintf(stderr, "现用量 %s（target %s 上限 %d chars）\n", res.Usage, tgt, limit)
	}
	if strings.Contains(res.Error, "超预算") {
		// 单条 add 腾不出空间：memory 包只在**同一批**的最终结果上校验预算
		// ⇒ 唯一的合法出路是「同批腾位」（先删再加）或先删后加两趟。
		inv.setErr("insufficient_resource", "over_budget", res.Error)
		fmt.Fprintf(stderr, "%s: 超容量 ⇒ **要同批腾位**：先 `%s memory rm <序号> --yes` 删掉旧条目再 add，\n", progName, progName)
		fmt.Fprintf(stderr, "  或走模型侧一条 Apply 里「删旧 ＋ 加新」一次落盘（批量原子：全成或全不落）。\n")
		fmt.Fprintf(stderr, "error.kind=insufficient_resource · detail=over_budget · retryable=true · remedy=unload_occupant\n")
		return exitResource
	}
	kind, detail, rc := "failed", "memory_rejected", exitFail
	switch {
	case strings.Contains(res.Error, "不可读") || strings.Contains(res.Error, "锁") || strings.Contains(res.Error, "写盘"):
		kind, detail, rc = "blocked", "memory_io", exitBlocked
	case strings.Contains(res.Error, "被拦截"):
		kind, detail, rc = "failed", "threat_rejected", exitFail
	}
	inv.setErr(kind, detail, res.Error)
	if res.Hint != "" {
		fmt.Fprintf(stderr, "下一步：%s\n", res.Hint)
	}
	fmt.Fprintf(stderr, "error.kind=%s · detail=%s · retryable=%t\n", kind, detail, rc != exitBlocked)
	return rc
}

// ── 审计（D2 写面 · 同 skill 族的 `skill_audit.jsonl` 形态）────────────────────

// memoryAuditPath —— 审计落点（本机状态目录 · 不入仓）。
func memoryAuditPath() string { return filepath.Join(stateDirOf(), "memory_audit.jsonl") }

// memoryAuditLine —— 一行一事件。`sha256` 是**整条条目文本**的全 64 位（人面只打前 16 位）。
type memoryAuditLine struct {
	At        string `json:"at"`
	Event     string `json:"event"` // memory_add / memory_rm
	Scope     string `json:"scope"`
	Target    string `json:"target"`
	Index     int    `json:"index"`
	Chars     int    `json:"chars"`
	SHA256    string `json:"sha256"`
	Root      string `json:"root"`
	By        string `json:"by"`
	AuditPath string `json:"audit_path"`
}

// appendMemoryAudit —— 追加一行；**失败即拒**（调用方据此不改记忆）。
func appendMemoryAudit(path string, line memoryAuditLine) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// memoryEntrySHA —— 条目文本的 sha256（审计记账用；与 memory 包的 provenance 同算法不同用途）。
func memoryEntrySHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// memoryBy —— `--by` 的现读（缺省「（未声明）」· 与 `skill`/`doc meta fill` 同形）。
func memoryBy(inv *invocation) string {
	if by := strings.TrimSpace(inv.flagVal("--by")); by != "" {
		return by
	}
	return "（未声明）"
}

// memoryClip —— 候选行的截断（只为在歧义档里并排看，不改变匹配口径）。
func memoryClip(s string) string {
	s = strings.ReplaceAll(s, "\n", "⏎")
	if utf8.RuneCountInString(s) <= 80 {
		return s
	}
	r := []rune(s)
	return string(r[:80]) + "…"
}
