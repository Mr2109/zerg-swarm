// family_chat.go —— `zerg chat` 族（**人类正门** · `P-1` 乙案 · 设计稿 v0.3 §5 / §7 / §9.5）。
//
// ★ 它是什么（一句话）：把服务端**已注册**的 `/api/chat/*` 面做成**人能用的 CLI 正门**；
// 首版 **7 条**子命令（`F-1` 拍定）= `new` / `ls` / `send` / `show` / `abort` / `steer` / `rm`。
//
// ★ 三条硬边界（照 §0 第一原则与 §9.1 逐条落，本件只做这些）：
//
//	① **只做「打请求 + 渲染」**：会话 / 租约 / 压缩 / 工具循环 / 中断落库 / steer 挂点
//	   这些语义**全在服务端**（`core/internal/api/chat_handlers.go` · `core/internal/chat/**`）——
//	   本件一个字都不重写（✗ 不做会话状态机 · ✗ 不自建旁路端点 · ✗ 不直连模型端口）。
//	② **只经 `client`**（`statepath.CoreBaseURL()` + `X-Auth-Token`）：✗ 不走
//	   `/v1/chat/completions`、✗ 不 spool 文件互传 —— 与 `ui/` **同一面**（§9.1 第 1 条）。
//	③ **✗ 不动 `core/internal/**`**（首版命令面那一笔的硬边界）：本件只消费**现成**端点。
//
// ★ 落点与出处（逐条可核 · ✗ 不自由发挥）：
//
//	· 命令表 = 稿 §5.1 · 旗标口径 = §5.2 · `--json` 字段 = §5.4；
//	· 退码 = §5.3（**一律取自既有码 · ✗ 不新增码**；租约 409 ⇒ `14`）；
//	· 非交互 / 管道 / stdout 纪律 = §5.5 · 非 TTY 与 `--json` ⇒ **非流式** = §7.5；
//	· 事件全表（13 类）与分帧口径 = §7.1 / §7.2（按空行分帧 · 事件块内**全部** `data:` 行拼接）。
//
// ★ 已拍口径（本件逐条兑现）：`F-1` 七条 · `O-2` 只用 `--new`（✗ 不加 `--once`）·
// `O-3`＋`O-25` `--json` **强制非流式**且包封单 blob · `O-4` 接 `steer`（字段名 `steer_queued`）·
// `O-5` `regenerate`/`message_edit`/`search` **三条都不接**（✗ 不登记 ⇒ 真敲 = 未知命令 2）·
// `O-6` ✗ 不接 `send-tool` · `O-9` 默认纯文本 ＋ `--markdown` opt-in ·
// `O-12` 只认**完整**会话 id（✗ 不调 `session-resolve` 解析）· `O-16` `--last` ✗ 不默认按 cwd，
// 加 `--last-in-cwd` 收紧 · `O-14` 生成中回车默认 `queue`（**REPL 键位面 · 归 T9**，本件不落）·
// `O-7` Go × 非全屏行式（**REPL/TUI 骨架归 T9** —— 本件 = 命令壳，7 条子命令逐条可脚本化）。

// ★ **2026-10-28 订正（`GAP-20261028-01…08` · 本件第二批）：`O-5` 那三条 + 五条 UI 有 CLI 没有的**
//
//	UI（`ui/src/api.rs` 的 16 个 `chat_*_async`）能打的 `/api/chat/*` 面比 CLI 宽 **8 项**
//	⇒ 本件补登 `model` / `regenerate` / `rename` / `pin` / `archive` / `search` / `compact-reset` /
//	`edit` 八条子命令（实现见本文件中段「会话/消息管理面」那一节）。三条不变：
//
//	· **端点不新造**（`chat_handlers.go:190-205` 现读清单，逐条对得上）；
//	· **不直连 SQLite**（`chat.db` 只有服务端写）；
//	· **写面回读确认**（`POST /model|/title|/pinned|/archive` 只回 `{"ok":true}` ⇒ 一律再 GET 一次比对，
//	  不符 ⇒ 8 · 见 `chatWriteNotEffective`）。
//
//	`send-tool`（`O-6`）**仍未接**；`chat edit --truncate`（服务端有、要动 `main.go` 名字表）**未开**，
//	⇒ 截断其后消息这一档由 `chat regenerate` 承担；`chat regenerate` **不替用户打第二轮**
//	（`--send` 这类组合旗标未开：它要动 `main.go` 名字表，而那是共享热件）。

// ★ **2026-10-17 新拍定（Mr2109）· 裸 `zerg chat` 按 TTY 分流**（它**作废**了「裸条归 T9 ⇒ 不登记」）：
//
//	· **有 TTY** ⇒ 裸跑**进 REPL**（骨架归 T9 · 入口落点 = 本件的 `chatEnterREPL`）；
//	· **无 TTY** ⇒ 裸跑**退 2** ＋ 提示写 **stderr**（「请加子命令，或进 TTY 使用交互模式」）；
//	· **`--help`** ⇒ 走派发层（`main.go` 的 `if inv.wantHelp` 那一格）⇒ **rc=0**，与 TTY 无关
//	  （裸条在册即自动成立 —— 本函数**不**碰这一态）；
//	· **防线**：裸条 `len(inv.args) > 0` **一律退 2**（✗ 否则 `zerg chat <未知名>` 会误进 REPL）；
//	· **命令树 path 数 248 → 256**（**+8** 条 = 7 条子命令 ＋ 裸条 `chat`）——
//	  ★ 别处若出现 **255**，那是 T9 勘定给的旧值、**已被本拍定作废**。
//
// ★ 两条**现读差异**（本件照现读落地；差异已逐条列进本路报告待裁）：
//
//	① `--resume <ref>` **本件不登记**：`--resume` 在 `main.go` 已是**全局布尔**
//	  （`zerg context ls --resume` 在用 · `parseInvocation` 专用 case），而 `valueFlagName` 是
//	  **取值**名字表 ⇒ 同一名字两态并存必撞门73 判据丙（「名字表按取值收 ⇒ 值/无值两态不一致」）。
//	  ⇒ 续接语义由 `--session <完整 id>` 承担，与 `O-12`「只认完整 id · ✗ 不走 `session-resolve`」同口径。
//	② `--timeout <时长>` **不写进本族用法串**：它是**全局**旗标（真消费点 = `wallclock.go` 的
//	  `wallclockFlag` · 派发层 · 全命令），对本族**照样生效**（到点退 `11`）；写进用法串会让门73
//	  面④ 新增一条「用法串有、实现件不读」⇒ rc=1，而豁免表在**禁碰**的 `check_*.go` 里。
//
// ★ **`--json` 语义（2026-10-17 Mr2109 拍定 · 本件逐条兑现）**：**单 blob**（一个包封）·
// **列表类**（`chat ls` / `chat show`）出 `items[] ＋ meta{count,total}`（`total` = **截尾前**条数 ·
// 见两处 `metaAddJSON("total", …)`）· **字段表外 ⇒ rc=2 ＋ stdout 零字节**（走 `requireFields` /
// `emitSelected` 的**唯一**出口）· **`--json` 强制非流式**（`O-3`＋`O-25`）。
//
// ★ 扁平化口径（`--json` · 照机制现读）：出口 `marshalObject` 只收 `map[string]string`
// ⇒ §5.4 的嵌套形态（`usage{…}` / `tool_calls[]{…}` / `messages[]{…}`）落成**扁平字段名**
// （`input_tokens` 一类**逐字取服务端载荷键**，✗ 不自造词汇；`tool_calls` 收**一个** JSON 文本格）。
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ---- 常量（族名 / 会话面 / 落点）------------------------------------------------------------

const (
	// chatLastKey —— `global` 桶里那一格的键名（`chatLastFile.Global` 是 map ⇒ 键写死一处）。
	chatLastKey = "session_id"
	// chatFamily —— 族名（`zerg chat …`）。本族是**新族**（`P-1` 乙案：人类正门 = `zerg chat`）。
	chatFamily = "chat"
	// chatSourceCLI —— 本客户端建会话时显式传给服务端的 `source`（§9.2：终端 `cli`／GUI `desktop`）——
	// ★ **显式传**（✗ 不靠服务端缺省 `desktop`）：否则将来改缺省值会**静默改写历史标注**。
	chatSourceCLI = "cli"
	// chatLastFileName —— `--last` 的落点（§5.2「本机记住的最后会话」）：
	// `<状态目录>/chat-last.json`（状态目录真源 = `statepath.Dir()` · ✗ 不写死 `~/.zerg`）。
	chatLastFileName = "chat-last.json"
	// chatListLimitDefault —— `chat ls` 的默认列数（与现读服务端 `ListSessions(100)` 同值 · §5.1 的 `--limit`）。
	chatListLimitDefault = 100
	// chatWindowLimitDefault —— `chat show --window <mid>` 的窗口半径（服务端缺省 20 · 上限 100，见 `chat_window_handler.go`）。
	chatWindowLimitDefault = 20
	// chatAliasFileName —— **会话别名表**的落点（`<状态目录>/chat-aliases.json` · 缺省 `~/.zerg/state/…`）：
	// 「长期对话记不住 `chat_xxx` 那串 id」的正解 —— 名字 ↔ 会话 id 的**一张平表**（见 `chatAliasMutate`）。
	chatAliasFileName = "chat-aliases.json"
	// chatAliasNameMaxRunes —— 别名长度上限（人面表格一列放得下；✗ 不是安全边界，只是可读性闸）。
	chatAliasNameMaxRunes = 64
)

// ---- 退出码的**名字**（码值本身一处不写：真源 = `exitcodes.go` 的表）------------------------

// 本件用到的码（逐条照 §5.3；✗ 不新增码 · 一个裸数字都不落）：
//
//	0 `exitOK` · 1 `exitFail` · 2 `exitUsage` · 4（未认证 · `codeOfKind` 投影）·
//	8 `exitBlocked` · 10 `exitInsufficientResource` · 11 `exitTimeout` · 12 `exitUnreachable` ·
//	14 `exitConflict` · 130 `exitInterrupted`（由 `main.go` 的信号处理器给）。

// ---- 会话语义：id 形状 / 短引用展开（一处真源：§5.2「展开规则要落一处真源」）-------------------

// chatSessionIDRe —— **完整**会话 id 的形状（`O-12` 只认完整 id；真源 = `internal/chat/chat_session.go:61`
// 的 `NewSessionID()` 逐字 `chat_YYYYMMDD_HHMMSS_6hex`）。
var chatSessionIDRe = regexp.MustCompile(`^chat_[0-9]{8}_[0-9]{6}_[0-9a-f]{6}$`)

// chatNormalizeSessionRef —— 短引用 `#<id>` 的**唯一**展开处（§5.2：CLI 侧自行展开成完整 id；
// ✗ 不许两个客户端各写一套）。展开 = 去掉前导 `#`（**只去一个**）；形状仍按完整 id 判。
func chatNormalizeSessionRef(s string) (string, bool) {
	s = strings.TrimSpace(s)
	// 注释里出现 `#` 是为了让人面文案与 `--session` 口径一致：见 `chatUsageHints`。
	if strings.HasPrefix(s, "#") {
		s = strings.TrimPrefix(s, "#")
	}
	if !chatSessionIDRe.MatchString(s) {
		return "", false
	}
	return s, true
}

// ---- 裸 `zerg chat`（TTY 分流入口 · 2026-10-17 拍定）-------------------------------------

// cmdChatRoot —— **裸 `zerg chat`** 的入口（2026-10-17 Mr2109 拍定：**按 TTY 分流**）。
//
// 形态（逐条照拍定 · ✗ 不自由发挥）：
//
//	· **有 TTY** ⇒ 裸跑**进 REPL**（人机交互面 —— 骨架归 **T9**，落点 = `chatEnterREPL`）；
//	· **无 TTY** ⇒ 裸跑**退 2** ＋ 提示走 **stderr**（「请加子命令，或进 TTY 使用交互模式」）；
//	· **`--help`** ⇒ 派发层那一格（`inv.wantHelp` ⇒ `cmdUsageHelp`）⇒ **rc=0**，与 TTY 无关
//	  ⇒ 本函数**这条路径一个字节都不碰**（裸条在册即自动成立）。
//
// ★ 防线（拍定第 2 条）：**`len(inv.args) > 0` 一律退 2** —— 裸条会把未知名收成位置参数
// （同族先例 `help` 裸条：未知名由 `cmdHelp` 自己判）⇒ 不判的话 `zerg chat news` 会**误进 REPL**。
//
// ★★ **Ctrl-C 共存（2026-10-17 Mr2109 已拍 · 本路只登记现状与口径 · ✗ 不实现）**
//
// ① **现读全局面**（`main.go` · 一处三信号）：`sigs := make(chan os.Signal, 1)`（`:55`）⇒
// `signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)`（`:62`）⇒ 收信号即
// 打印一行判词 + `removeActiveMaterialized()` ⇒ `os.Exit(exitInterrupted)`（`:76` · **130**）。
// 语义逐字 = 「默认只退订、不取消」（`--cancel-on-interrupt` 才真取消）。
//
// ② **已拍口径 · ✗ 不改全局 `signal.Notify`**（它管**所有族**的 Ctrl-C 语义；为 `chat` 一家改 =
// 动别族的 Ctrl-C）—— 与 Hermes 经典 CLI（`full_screen=False` ＋ `patch_stdout`）**同样不改全局信号**；
// 裸跑**进 REPL（有 TTY 档）时由裸条入口显式接管 / 退出时恢复 SIGINT**；**非 TTY 档完全不动**
// （那一档裸跑本就退 2）。
//
// ③ **T9 的落点建议（件:行）**：
//
//	· ★ **前置一处**：`core/cmd/zerg/main.go:55` 的 `sigs` 是**`main()` 的局部变量** ⇒ 本件**拿不到句柄**
//	  做 `signal.Stop` ⇒ T9 必须先在 `main.go` 把这一枚**提为包级**（如 `var cliSigs = make(chan os.Signal, 1)`）
//	  或加一枚包级 `func stopCLISignalHandlers()`（★ 这一处是**唯一**需要动 `main.go` 信号面的地方）。
//	· **接管点** = `core/cmd/zerg/family_chat.go` 的 `chatEnterREPL`（本函数下一段）——
//	  进 raw mode **之前**：`signal.Stop(cliSigs)` ⇒（可选）自建 `signal.Notify(own, SIGTERM, SIGHUP)`
//	  的小处理面，收到即 **先 `term.Restore(fd, oldState)` 再 `os.Exit(exitInterrupted)`**（与全局**同码 130**）。
//	· **退出点**：`defer` 里 **先 `term.Restore` 再 `signal.Notify(cliSigs, SIGINT, SIGTERM, SIGHUP)`**（顺序见 ④）。
//
// ④ **raw-mode 与它的先后顺序（写死）**：`signal.Stop` ⇒ **在** `term.MakeRaw` **之前**；
// `term.Restore` ⇒ **在** `signal.Notify` 恢复**之前**。理由：反序会在窗口期留下「终端已 raw / 处理器已装」
// 或「终端未复原 / 处理器已卸」的中间态 —— 前者让 `SIGTERM` 走 `os.Exit(130)` 而**终端留在 raw**。
// ⑤ **残留风险（✗ 不掩）**：ⓐ `signal.Stop` 是**整枚通道**语义（当前只有 `main()` 用 ⇒ 安全，将来若别处复用
// 同一通道，REPL 期的 Stop 会把它们一起停掉）；ⓑ **只 Stop SIGINT 而不管 SIGTERM/SIGHUP** ⇒ 关窗/登出
// 仍 `os.Exit(130)` 且**不恢复终端**（残留 raw mode：shell 回显错乱）；ⓒ panic/异常退出路径不经过 `defer`
// ⇒ 需顶层 recover 兜；ⓓ raw mode 下 Ctrl-C **不再产生 SIGINT**（是 stdin 的 `\x03` 字节）⇒ §7.4 的
// 「Ctrl-C 三格」（草稿优先清空 / 2s 双按强退 / 生成中打的字搬回队列）**必须由 REPL 自己读 `\x03` 实现**，
// 与全局处理器**无关**（这也是本拍定「接管」的落点）。
func cmdChatRoot(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) > 0 {
		return chatReportErr(inv, stderr, "usage", "not_a_chat_action",
			fmt.Sprintf("`zerg chat %s` 不是本族的动作 —— 子命令：new · ls · send · show · abort · steer · rm · ask · alias set|ls|rm · model · regenerate · rename · pin · archive · search · compact-log · compact-reset · edit（族级帮助：`%s help chat`）",
				inv.args[0], progName)+
				// `task-1793000453495801000`：动作层敲错字数一样给「不知道 …；你是不是要：」+ 最多 3 条
				// **本族**动作候选 + 固定指引（候选只在本族动作集里找 · 退码仍 2 · ✗ 不把候选当成功）。
				strings.TrimSuffix(nearSuggestBlock("chat "+inv.args[0], nearActionNames([]string{"chat"}, inv.args[0], nearSuggestMax)), "\n"),
			exitCodeOf("usage"))
	}
	// ★ `inv.tty` 只看 **stdout**；REPL 还要**能读**：stdin 不是真终端（`zerg chat < /dev/null`）时
	// 进 REPL 只会立刻读到 EOF ⇒ 与「无 TTY」同一档收口（同 rc 2 · 同一句提示）。
	if !inv.tty || !isTTYFile(os.Stdin) {
		return chatReportErr(inv, stderr, "usage", "subcommand_required",
			"非交互（无 TTY）下裸跑 `zerg chat` 没有意义：请加子命令（`zerg chat new|ls|send|show|abort|steer|rm|ask|alias|model|regenerate|rename|pin|archive|search|compact-log|compact-reset|edit`），或进 TTY 使用交互模式",
			exitCodeOf("usage"))
	}
	return chatEnterREPL(inv, stdout, stderr)
}

// chatEnterREPL —— **REPL 入口**（T9 已落地 · 实现在 `family_chat_repl.go` 的 `chatREPLRun`）。
//
// ★ 形态（`O-7` 已拍）：**Go × 非全屏行式**（✗ 全屏 TUI · ✗ 引依赖：骨架手写，借系统的 `stty`）。
// 本函数只做一件薄事 —— 把进程的三个标准流交给 REPL（✗ 在这里塞行为：键位面 / 会话选择 /
// 流式渲染全在 `family_chat_repl.go`，一处实现一处可核）。
//
// ★ 退码：正常退出（`/exit` · `/quit` · Ctrl-D · 连按两次 Ctrl-C）一律 `0`；会话建不出来 /
// 续接 id 形状不对 ⇒ 那一档自己的码（`2` / `8` / `12` …，由 `chatReportErr` 给）。
func chatEnterREPL(inv *invocation, stdout, stderr io.Writer) int {
	return chatREPLRun(inv, os.Stdin, stdout, stderr)
}

// ---- 错误分类（照 `fetchInv` 同一口径 · 补 404/409/507/400 四档 —— §5.3）--------------------
// ---- 错误分类（照 `fetchInv` 同一口径 · 补 404/409/507/400 四档 —— §5.3）--------------------

// chatErrToCode —— 把「主控返回」翻译成 (kind, detail, rc)。**判据一处**（✗ 各命令不许各判）。
//
// 与 `readonly.go:fetchInv` 同源，只**按 §5.3 补四档**（本族特有语义）：
//
//	· 404 ⇒ `usage` / `session_not_found` / **2**（§5.3：「会话解析不到 ⇒ 不给结论」）；
//	· 409 ⇒ `conflict` / `turn_running` / **14**（会话租约：同会话并发轮次被拒 —— ✗ 不是 2）；
//	· 507 ⇒ `insufficient_resource` / `upstream_507` / **10**（子端无可用槽 · 原样转出）；
//	· 400 ⇒ `usage` / `bad_request` / **2**（请求体文法/取值不对）。
func chatErrToCode(status int) (string, string, int) {
	switch {
	case status == http.StatusUnauthorized:
		return "unauthenticated", fmt.Sprintf("http_%d", status), exitCodeOf("unauthenticated")
	case status == http.StatusForbidden:
		return "forbidden", fmt.Sprintf("http_%d", status), exitCodeOf("forbidden")
	case status == http.StatusNotFound:
		return "usage", "session_not_found", exitCodeOf("usage")
	case status == http.StatusConflict:
		return "conflict", "turn_running", exitCodeOf("conflict")
	case status == http.StatusInsufficientStorage || status == http.StatusTooManyRequests:
		return "insufficient_resource", "upstream_507", exitCodeOf("insufficient_resource")
	case status == http.StatusBadRequest:
		return "usage", "bad_request", exitCodeOf("usage")
	case status >= 500:
		return "upstream_error", fmt.Sprintf("http_%d", status), exitCodeOf("failed")
	}
	return "upstream_error", fmt.Sprintf("http_%d", status), exitCodeOf("failed")
}

// chatReportErr —— 一处统一的错误出口（人面 + 机器面 + 退码）。
func chatReportErr(inv *invocation, stderr io.Writer, kind, detail, msg string, rc int) int {
	if inv != nil {
		inv.setErr(kind, detail, msg)
	}
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	if inv != nil {
		fmt.Fprintf(stderr, "error.kind=%s · detail=%s · retryable=%t · remedy=%s（§九 M7：重试判定只读 kind）\n",
			kind, detail, retryableOf(kind), remedyOf(kind))
	}
	return rc
}

// chatCall —— 本族**唯一**HTTP 出口（`sendJSON` 之上只加三件事：退码分档 / 解析失败算 BLOCKED / 原样回显）。
//
// ★ 解析失败 ⇒ `8`（`blocked`）：§5.3 逐字「打到了主控但返回体解析不了 ⇒ 8」——
// **✗ 不许把「读不到真源」当健康**（拿空载荷当「零条」= 假绿）。
func chatCall(inv *invocation, c *client, method, path, body string, out *jsonObj, stderr io.Writer) int {
	return chatCallNF(inv, c, method, path, body, out, stderr, exitCodeOf("usage"))
}

// chatCallNF —— 同 `chatCall`，只多一格「404 归哪一档」。
//
// ★ 为什么需要：硬约束把「会话不存在」定成 **8**（BLOCKED），而本族其它命令沿用的
// `chatErrToCode` 把 404 一律当用法错 2（`session_not_found`）。`chat model` 走 NF 变体
// 把它落到 8；**其余命令的 404 口径一个字节不动**（默认参数 = 原来的 2）。
func chatCallNF(inv *invocation, c *client, method, path, body string, out *jsonObj, stderr io.Writer, notFoundRC int) int {
	status, respBody, err := sendJSON(c, method, path, body)
	if err != nil {
		var he *httpError
		if !asHTTP(err, &he) {
			return chatReportErr(inv, stderr,
				"unreachable", "dial_failed",
				fmt.Sprintf("打不到主控 %s%s（endpoint 来源: %s）：%v", c.base, path, baseFromBuiltin, err),
				exitCodeOf("unreachable"))
		}
		status, respBody = he.status, he.body
	}
	if status == http.StatusNotFound && notFoundRC != exitCodeOf("usage") {
		return chatReportErr(inv, stderr, "blocked", "not_found",
			fmt.Sprintf("主控 %s%s 返回 http_404（资源不存在 · 退码 %d）· 原样响应: %s",
				method, path, notFoundRC, firstLine(strings.TrimSpace(respBody))),
			notFoundRC)
	}
	if status >= 400 {
		kind, detail, rc := chatErrToCode(status)
		// ★ 主控的原样响应**逐字带回来**（§4.1 K7「逐字透传」要能拿到原文）—— ✗ 不吞不翻译。
		return chatReportErr(inv, stderr, kind, detail,
			fmt.Sprintf("主控 %s%s 返回 http_%d · code=%s · 原样响应: %s",
				method, path, status, orDash(errorCodeOf(respBody)), firstLine(strings.TrimSpace(respBody))),
			rc)
	}
	if out != nil {
		var v jsonObj
		if err := json.Unmarshal([]byte(respBody), &v); err != nil {
			return chatReportErr(inv, stderr, "blocked", "response_unparsable",
				fmt.Sprintf("主控 %s 的响应不是合法 JSON ⇒ 不给结论（退码 8）：%v", path, err),
				exitCodeOf("blocked"))
		}
		*out = v
	}
	return exitOK
}

// ---- 会话解析（`--session` / 位置参数 / `--last` / `--last-in-cwd`）-------------------------

// chatLastEntry —— `chat-last.json` 的一条（`global` 与 `by_cwd` 两处同形）。
type chatLastEntry struct {
	SessionID string `json:"session_id"`
	At        string `json:"at"`
}

// chatLastFile —— 状态文件内容（`global` = 本机全局；`by_cwd` = 按工作区收紧的那一档 · `O-16`）。
type chatLastFile struct {
	Global map[string]chatLastEntry `json:"global,omitempty"`
	ByCwd  map[string]chatLastEntry `json:"by_cwd,omitempty"`
}

// chatWorkspaceKey —— 工作区键（`--last-in-cwd` 的分桶键）：git root 否则 cwd（与 Hermes 的
// `--resume latest` 工作区作用域同口径 · §5.5 ④）。✗ 不用整条路径当「全局」。
func chatWorkspaceKey() string {
	root := repoRoot()
	if root != "" {
		return root
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

// chatLastRead —— 读 `--last` 记录；**读不到 ⇒ 不给结论**（`8`）——「状态目录读不到」是 §5.3 的 8 档。
func chatLastRead(inv *invocation, stderr io.Writer, inCwd bool) (string, int) {
	path := statepath.File(chatLastFileName)
	b, err := os.ReadFile(path)
	if err != nil {
		return "", chatReportErr(inv, stderr, "blocked", "last_unreadable",
			fmt.Sprintf("读不到 `--last` 落点 %s（先跑一次 `zerg chat new` 或 `zerg chat send --new`）⇒ 不给结论（退码 8）", path),
			exitCodeOf("blocked"))
	}
	var f chatLastFile
	if err := json.Unmarshal(b, &f); err != nil {
		return "", chatReportErr(inv, stderr, "blocked", "last_unparsable",
			fmt.Sprintf("`--last` 落点 %s 不是合法 JSON ⇒ 不给结论（退码 8）：%v", path, err),
			exitCodeOf("blocked"))
	}
	if inCwd {
		e, ok := f.ByCwd[chatWorkspaceKey()]
		if !ok || e.SessionID == "" {
			return "", chatReportErr(inv, stderr, "blocked", "last_absent_in_cwd",
				fmt.Sprintf("`--last-in-cwd` 在本工作区（%s）没有记录 ⇒ 不给结论（退码 8）", chatWorkspaceKey()),
				exitCodeOf("blocked"))
		}
		return e.SessionID, exitOK
	}
	e, ok := f.Global[chatLastKey]
	if !ok || e.SessionID == "" {
		return "", chatReportErr(inv, stderr, "blocked", "last_absent",
			"`--last` 记录里没有会话 id ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	return e.SessionID, exitOK
}

// chatLastWrite —— 记一笔「最后的会话」（`new` 与 `send` 成功之后各写一次）。
// ★ 写失败**不吞**：退回 stderr 一行告警，但**不改本命令的退码**（语义面已完成 · 记账面是附加物）。
func chatLastWrite(sessionID string, stderr io.Writer) {
	if sessionID == "" {
		return
	}
	path := statepath.File(chatLastFileName)
	var f chatLastFile
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	now := time.Now().Format(time.RFC3339)
	e := chatLastEntry{SessionID: sessionID, At: now}
	if f.Global == nil {
		f.Global = map[string]chatLastEntry{}
	}
	f.Global[chatLastKey] = e
	if k := chatWorkspaceKey(); k != "" {
		if f.ByCwd == nil {
			f.ByCwd = map[string]chatLastEntry{}
		}
		f.ByCwd[k] = e
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, append(b, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ `--last` 记录写不进 %s（%v）—— 本命令的语义面已完成，只是下次 `--last` 找不到它\n",
			progName, path, err)
	}
}

// chatSessionFromInv —— 逐条解一个会话 id（`--session` / 位置参数 / `--last` / `--last-in-cwd`）。
//
// 次序（写死 · ✗ 不并列不猜）：`--session` > 位置参数 > `--last-in-cwd` > `--last`。
// 两枚 `--last*` 同给 ⇒ 用法错 2（互斥：一个说「全局」、一个说「本工作区」）。
func chatSessionFromInv(inv *invocation, stderr io.Writer, positional string) (string, int) {
	if inv.hasFlag("--session") {
		v := strings.TrimSpace(inv.flagVal("--session"))
		if v == "" {
			return "", chatReportErr(inv, stderr, "usage", "missing_flag_value",
				"`--session` 给了旗标却没给 id（要完整 id，如 `chat_20261017_010203_ab12cd`）", exitCodeOf("usage"))
		}
		id, ok := chatNormalizeSessionRef(v)
		if !ok {
			return "", chatReportErr(inv, stderr, "usage", "bad_session_id",
				fmt.Sprintf("会话 id %q 形状不合法（`O-12`：**只认完整 id** `chat_<8位日>_<6位时>_<6位hex>`；✗ 不做前缀/标题解析）", v),
				exitCodeOf("usage"))
		}
		return id, exitOK
	}
	if strings.TrimSpace(positional) != "" {
		id, ok := chatNormalizeSessionRef(positional)
		if !ok {
			return "", chatReportErr(inv, stderr, "usage", "bad_session_id",
				fmt.Sprintf("会话 id %q 形状不合法（`O-12`：**只认完整 id**；✗ 不做前缀/标题解析）", positional),
				exitCodeOf("usage"))
		}
		return id, exitOK
	}
	inCwd := inv.hasFlag("--last-in-cwd")
	if inCwd && inv.last {
		return "", chatReportErr(inv, stderr, "usage", "last_flags_conflict",
			"`--last` 与 `--last-in-cwd` 互斥（一个按本机全局、一个按本工作区 · `O-16`）", exitCodeOf("usage"))
	}
	if inCwd || inv.last {
		return chatLastRead(inv, stderr, inCwd)
	}
	return "", chatReportErr(inv, stderr, "usage", "missing_session",
		"要说给哪个会话：`--session <完整 id>` / `--last` / `--last-in-cwd` 三选一（要开新会话用 `--new`）",
		exitCodeOf("usage"))
}

// ---- 图片（`--images <路径>`：读盘 → data URL —— 服务端只收 data URL 基64）-------------------

// chatImageMime —— 扩展名 → MIME（**认不出就不猜**：退用法错 2，✗ 不许把二进制当 png 喂过去）。
func chatImageMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// chatImagesToDataURLs —— 逐张读盘并转 data URL（`--images` 的取值域；✗ 不做网络取图）。
func chatImagesToDataURLs(inv *invocation, mimes []string, stderr io.Writer) ([]string, int) {
	out := []string{}
	for _, p := range mimes {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		mime := chatImageMime(p)
		if mime == "" {
			return nil, chatReportErr(inv, stderr, "usage", "image_kind_unknown",
				fmt.Sprintf("`--images %s` 的扩展名认不出（本版只收 .png/.jpg/.jpeg/.gif/.webp）", p), exitCodeOf("usage"))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, chatReportErr(inv, stderr, "usage", "content_unreadable",
				fmt.Sprintf("`--images %s` 读不到：%v", p, err), exitCodeOf("usage"))
		}
		out = append(out, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(b))
	}
	return out, exitOK
}

// ---- `chat new` --------------------------------------------------------------------------

// chatNewFields —— `--json` 可取字段（§5.4 · 字段名**逐字取服务端载荷键**）。
var chatNewFields = []string{"session_id", "title", "model", "source", "created_at", "machine", "kind"}

func cmdChatNew(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr) // K2 甲档：给了 --json 不给字段 ⇒ 取自退码表（usage 2）
	}
	body := map[string]any{"source": chatSourceCLI}
	if v := strings.TrimSpace(inv.modelWant); v != "" {
		body["model"] = v
	}
	if v := strings.TrimSpace(inv.flagVal("--title")); v != "" {
		body["title"] = v
	}
	if v := strings.TrimSpace(inv.flagVal("--source")); v != "" {
		body["source"] = v // 显式覆盖缺省 `cli`（✗ 不静默：`--source` 是 §5.2 的取值旗标）
	}
	// ★ 2026-10-31 Mr2109 定：对话要能指定设备模型 —— `--machine <机>` 钉本会话跑哪台。
	//   之后每一轮转发都带 `X-Zerg-Machine`，网关按它选机（不钉 ⇒ 不发头，走默认择优）。
	if v := strings.TrimSpace(inv.flagVal("--machine")); v != "" {
		body["machine"] = v
	}
	// ★ 中枢 T1：`--kind main|sub`（主对话唯一；空=sub）。没有这个入口，主对话根本建不出来。
	if v := strings.TrimSpace(inv.flagVal("--kind")); v != "" {
		if v != "main" && v != "sub" {
			fmt.Fprintf(stderr, "%s: --kind 只接受 main|sub（实得 %q）⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		body["kind"] = v
	}
	b, _ := json.Marshal(body)
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodPost, "/api/chat/sessions", string(b), &resp, stderr); rc != exitOK {
		return rc
	}
	se := asObj(resp["session"])
	if se == nil {
		se = resp
	}
	row := map[string]string{
		"session_id": cell(se["id"]),
		"title":      cell(se["title"]),
		"model":      cell(se["model"]),
		"source":     cell(se["source"]),
		"created_at": chatTimeCell(se["created_at"]),
		"machine":    cell(se["machine"]),
	}
	if row["session_id"] == "" {
		return chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控建会话的响应里没有会话 id ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	chatLastWrite(row["session_id"], stderr)
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", row["session_id"])
	fmt.Fprintf(stderr, "%s: 建会话成功（source=%s · model=%s）—— 续接：`%s chat send --session %s \"…\"`\n",
		progName, row["source"], row["model"], progName, row["session_id"])
	return exitOK
}

// ---- `chat ls` ---------------------------------------------------------------------------

// chatLsFields —— `--json` 可取字段（§5.4）。
var chatLsFields = []string{"session_id", "title", "model", "machine", "source", "created_at",
	"last_activity_at", "message_count", "input_tokens", "output_tokens", "reasoning_tokens", "kind",
	"pinned", "archived"}

func cmdChatLs(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	limit := chatListLimitDefault
	if inv.hasFlag("--limit") {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if err != nil || n <= 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--limit %s` 不是正整数", inv.flagVal("--limit")), exitCodeOf("usage"))
		}
		limit = n
	}
	offset := 0
	if inv.hasFlag("--offset") {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--offset")))
		if err != nil || n < 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--offset %s` 不是非负整数", inv.flagVal("--offset")), exitCodeOf("usage"))
		}
		offset = n
	}
	src := strings.TrimSpace(inv.flagVal("--source"))
	c := newClient()
	var resp jsonObj
	path := fmt.Sprintf("/api/chat/sessions?limit=%d&offset=%d", limit, offset)
	if rc := chatCall(inv, c, http.MethodGet, path, "", &resp, stderr); rc != exitOK {
		return rc
	}
	rows := []map[string]string{}
	for _, it := range asList(resp["sessions"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		row := map[string]string{
			"session_id":       cell(o["id"]),
			"title":            cell(o["title"]),
			"model":            cell(o["model"]),
			"machine":          cell(o["machine"]), // 会话钉机（`--json` 面与 `chat show` 同源同值；空 = 不钉）
			"source":           cell(o["source"]),
			"created_at":       chatTimeCell(o["created_at"]),
			"last_activity_at": chatTimeCell(o["last_activity_at"]),
			"message_count":    cell(o["message_count"]),
			"input_tokens":     cell(o["input_tokens"]),
			"output_tokens":    cell(o["output_tokens"]),
			"reasoning_tokens": cell(o["reasoning_tokens"]),
			"kind":             cell(o["kind"]), // 中枢 T1：主/子（缺省 sub）——UI 分栏与徽标靠它
			"pinned":           cell(o["pinned"]),
			"archived":         cell(o["archived"]),
		}
		// ★ 两处**收窄**在本壳里做（服务端现读 `ListSessions(100)` **不收任何查询参数** ——
		//   `chat_handlers.go:222-230` 现读实据）⇒ 不做就只是「解析了没用」= 静默吞（硬约束⑤）。
		//   ① `--archived`：**不给** ⇒ 隐藏归档（`archived=1` 列表隐藏，与 `SetArchive` 的注释同口径）；
		//   ② `--source <名>`：只留该来源。
		if !inv.hasFlag("--archived") && chatTruthy(row["archived"]) {
			continue
		}
		if src != "" && row["source"] != src {
			continue
		}
		rows = append(rows, row)
	}
	// ★ 列表类机器面的 `meta.total`（`--json` 拍定）= **截尾前**条数（`--limit` 之前 · 过滤之后）
	//   ⇒ `meta.count`（框架自动）与它一比就知道「本地收窄吃掉了多少条」。
	inv.metaAddJSON("total", strconv.Itoa(len(rows)))
	if len(rows) > limit {
		rows = rows[:limit]
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["session_id"] > rows[j]["session_id"] })
	srcWord := "全部"
	if src != "" {
		srcWord = src
	}
	fmt.Fprintf(stderr, "%s: 会话 %d 条（服务端分页 limit=%d offset=%d · 归档%s · 来源=%s）\n",
		progName, len(rows), limit, offset, chatOnOff(inv.hasFlag("--archived")), srcWord)
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	display := []string{"session_id", "title", "model", "source", "message_count"}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["session_id"], r["title"], r["model"], r["source"], r["message_count"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, display, table)
	return exitOK
}

// ---- `chat send`（本族主写面 · SSE · `--json`/非 TTY/`--no-stream` ⇒ 非流式）-------------------

// chatSendFields —— `--json` 可取字段（§5.4 扁平化；token 三格逐字取 `done` 载荷键）。
var chatSendFields = []string{"session_id", "message_id", "role", "content", "reasoning",
	"tool_calls", "title", "interrupted", "steer_undrained",
	"input_tokens", "output_tokens", "reasoning_tokens"}

// chatTurn —— 一轮的收束面（服务端事件流的**归并结果**；✗ 壳里不产生任何语义）。
type chatTurn struct {
	MessageID string
	Title     string
	Output    strings.Builder
	Reasoning strings.Builder
	Tools     []string
	// Rounds —— 服务端 `round` 事件数（★ 只给续跑检查点记账用：撞墙钟那一刻「已经跑了几轮」）。
	// ✗ 不参与任何既有输出/JSON 字段（`--progress` 的行仍由 `prog` 自己打）。
	Rounds int
	// StartedAt —— 本趟开始时刻（只给【耗时】行用；✗ 进任何输出字段）
	StartedAt      time.Time
	SteerUndrained []string
	InputTokens    string
	OutputTokens   string
	ReasonTokens   string
	Interrupted    bool
	Err            string
	// ExitKind —— 服务端给的结局档（GAP-20261123-04 片2）。只用来判「压缩耗尽 ⇒ 续跑一次」，
	// ✗ 不进既有 JSON 字段、✗ 不改任何退码。
	ExitKind string
	Ended    bool
	// FinalContent —— `done.content`（★ GAP-20261017-17：服务端落库的**同一份**正文，reasoning 已剥离）；
	// 空 = 旧主控 / `interrupted` 档没给该字段 ⇒ 回落逐帧 `delta` 拼串（向后兼容）。
	FinalContent string
	// FinalReasoning —— `done.reasoning`（同上：落库那一份思考列）；空 ⇒ 回落逐帧拼串。
	FinalReasoning string
	// ServedHost —— `done.served_host`：「这一轮到底是哪台机应答的」（GAP-20261019-01 五格之一）。
	// ★ 它是 `--on-missing fallback` 的**唯一**回显凭据 —— 换没换机只认这个，✗ 不拿"我发过请求"当证据。
	ServedHost string
	// DeliveryVerdict —— `done.delivery_verdict`（delivered / partial / undelivered）。
	// ★ 2026-11-18：内核早就判了，但壳里只印一行判词、退码仍是 0 ⇒ 假回执靠「不看那行」混过去。
	//   非 delivered 时退码改为 exitUndelivered（9），让脚本与 CI 也拦得住。
	DeliveryVerdict string
	// RotatedTo / RotateReason / RotateReading —— P95 会话自动换血：服务端本轮把会话换到了新 id
	// （`done.rotated_to/rotate_reason/rotate_reading`）。缺席 ⇒ 没换（旧主控同样缺席 ⇒ 行为一字不变）。
	RotatedTo     string
	RotateReason  string
	RotateReading string
	// prog —— `--progress` 的进度面（GAP-20261026-02）；nil = 未开 ⇒ 旧输出逐字节一致。
	prog *chatProgressSink
}

// chatTurnContent —— 本轮正文的真源（`§5.4` 的 `content` 一格）。
//
// ★ GAP-20261017-17：优先 `done.content`（＝服务端落库的 `msgContent`，与 `chat show` **逐字节同源**）；
// 该字段缺席（旧主控 / `interrupted` 档）时回落逐帧 `delta` 拼出来的串 —— 向后兼容，旧主控读数不变。
func (t *chatTurn) reportContent() string {
	if t.FinalContent != "" {
		return t.FinalContent
	}
	return t.Output.String()
}

// chatTurnReasoning —— 思考列的真源（与 `reportContent` 同一口径，两格同源到底）。
func (t *chatTurn) reportReasoning() string {
	if t.FinalReasoning != "" {
		return t.FinalReasoning
	}
	return t.Reasoning.String()
}

// chatBatchReadItems —— 读清单件：一行一条，跳过空行与 `#` 起首行（其余逐字当一条提示）。
func chatBatchReadItems(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		t := strings.TrimRight(line, "\r")
		if strings.TrimSpace(t) == "" || strings.HasPrefix(strings.TrimSpace(t), "#") {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// chatBatchChildArgs —— 复刻本趟 argv，但摘掉三个分批旗标，并换成 `--prompt-file <本条>`。
// 为什么走子进程：发送尾段（会话换血 / 检查点清理 / 流式渲染）都长在同一函数里，
// 再写一条发送实现就是第二套口径；子进程调的是**同一条命令**，口径天然唯一。
func chatBatchChildArgs(promptFile string) []string {
	var out []string
	skip := false
	for _, a := range os.Args[1:] {
		if skip {
			skip = false
			continue
		}
		switch {
		case a == "--batch-from" || a == "--batch-size" || a == "--batch-start" || a == "--prompt-file":
			skip = true
			continue
		case strings.HasPrefix(a, "--batch-from=") || strings.HasPrefix(a, "--batch-size=") ||
			strings.HasPrefix(a, "--batch-start=") || strings.HasPrefix(a, "--prompt-file="):
			continue
		}
		out = append(out, a)
	}
	return append(out, "--prompt-file", promptFile)
}

// chatSendBatch —— 分批发送的入口：ReadItems → 切片 → 逐条子进程发 → 印进度后停。
//
// 三态（✗ 只有这三态，别自造）：
//
//	· 单条失败（子进程 rc≠0）⇒ 立刻停，点名第 k 批第 j 条，✗ 不重试、✗ 不跳过继续
//	· 清单读不到 / 0 条有效 ⇒ rc=2（不是 0，✗ 别把「没东西可发」当成功）
//	· --batch-start 越过末条 ⇒ rc=2 并给出有效区间
func chatSendBatch(inv *invocation, stdout, stderr io.Writer, listPath string) int {
	size := 5
	if v := strings.TrimSpace(inv.flagVal("--batch-size")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 20 {
			return chatReportErr(inv, stderr, "usage", "batch_size_bad",
				fmt.Sprintf("`--batch-size %s` 不合法：只收 1..20（缺省 5）", v), exitCodeOf("usage"))
		}
		size = n
	}
	items, err := chatBatchReadItems(listPath)
	if err != nil {
		return chatReportErr(inv, stderr, "usage", "batch_unreadable",
			fmt.Sprintf("清单件读不到（%s）：%v ⇒ 一条都不发", listPath, err), exitCodeOf("usage"))
	}
	if len(items) == 0 {
		return chatReportErr(inv, stderr, "usage", "batch_empty",
			fmt.Sprintf("清单里没有有效条目（%s）：空行与 `#` 起首行不计", listPath), exitCodeOf("usage"))
	}
	start := 1
	if v := strings.TrimSpace(inv.flagVal("--batch-start")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return chatReportErr(inv, stderr, "usage", "batch_start_bad",
				fmt.Sprintf("`--batch-start %s` 不合法：只收 ≥1 的整数（1-based）", v), exitCodeOf("usage"))
		}
		if n > len(items) {
			return chatReportErr(inv, stderr, "usage", "batch_start_overflow",
				fmt.Sprintf("`--batch-start %d` 越过末条：共 %d 条（有效区间 1..%d）", n, len(items), len(items)),
				exitCodeOf("usage"))
		}
		start = n
	}
	end := start + size - 1
	if end > len(items) {
		end = len(items)
	}
	batches := (len(items) + size - 1) / size
	k := (start-1)/size + 1

	for i := start; i <= end; i++ {
		tmp, terr := os.CreateTemp("", "zerg-batch-*.txt")
		if terr != nil {
			return chatReportErr(inv, stderr, "failed", "batch_temp",
				fmt.Sprintf("临时件建不出来：%v ⇒ 后续不发", terr), exitCodeOf("failed"))
		}
		_, werr := tmp.WriteString(items[i-1])
		_ = tmp.Close()
		if werr != nil {
			_ = os.Remove(tmp.Name())
			return chatReportErr(inv, stderr, "failed", "batch_temp_write",
				fmt.Sprintf("临时件写不进：%v ⇒ 后续不发", werr), exitCodeOf("failed"))
		}
		cmd := exec.Command(os.Args[0], chatBatchChildArgs(tmp.Name())...)
		cmd.Stdout, cmd.Stderr, cmd.Env = stdout, stderr, os.Environ()
		runErr := cmd.Run()
		_ = os.Remove(tmp.Name())
		if runErr != nil {
			fmt.Fprintf(stderr, "%s: 第 %d/%d 批第 %d 条失败（%v）⇒ 后续批次不发\n",
				progName, k, batches, i-start+1, runErr)
			return exitFail
		}
	}
	fmt.Fprintf(stdout, "第 %d/%d 批 · 本批 %d 条 · 共 %d 条", k, batches, end-start+1, len(items))
	if end < len(items) {
		fmt.Fprintf(stdout, " · 下一批从第 %d 条起（--batch-start %d）\n", end+1, end+1)
	} else {
		fmt.Fprintln(stdout, " · 已是最后一批")
	}
	return exitOK
}

func cmdChatSend(inv *invocation, stdout, stderr io.Writer) (rc int) {
	// ★ 2026-11-25（GAP-20261125-09）：续跑**自己**退出时把结局写回登记件同一条。
	//   父进程只负责登记 pid；结局必须由本进程在退出时写，否则「跑完/被杀」永远无人知道。
	if inv.resume {
		defer func() { _ = chatResumeMarkOutcome(os.Getpid(), rc) }()
	}
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	// ★ GAP-20261020-01：字段名非法必须在**动手之前**判掉（零副作用）。
	if inv.jsonGiven {
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	// ── 分批（--batch-from）：本趟只发「从 --batch-start 起的一批」 ──────────────
	// 来源：整包派 30 条实测 43 轮 / 251 次调用 / 0 文件（超时）；改成「自己分批、每批 ≤5 条、
	// 落盘后停」才稳定出活。此前这句只能写在提示里 —— 系统不认识「一批」是什么。
	// 本档把它变成可机检的形态：清单件一行一条，系统自己切片、逐条按**同一条命令**发（子进程复用，
	// ✗ 另写一条发送实现），每批发完停手并印出下一批的起条号。
	if bf := strings.TrimSpace(inv.flagVal("--batch-from")); bf != "" {
		if inv.hasFlag("--prompt-file") || len(inv.args) > 0 {
			return chatReportErr(inv, stderr, "usage", "batch_with_prompt",
				"`--batch-from` 与 `--prompt-file`／位置提示互斥（清单本身就是题源）", exitCodeOf("usage"))
		}
		return chatSendBatch(inv, stdout, stderr, bf)
	}

	// ★ `T44`：`--resume` 的**无题档** —— 提示源一个都不给时**不算缺题**（题取自检查点原文），
	//   这样到点回执那一行 `zerg chat send --session <id> --resume --timeout 600` 才真的可照抄。
	//   ✗ 不给 `--resume` ⇒ 这一段不进 ⇒ 旧面（缺题退 2 并点名三选一）逐字节不变。
	resumeWant := inv.resume
	prompt := ""
	if resumeWant && !inv.hasFlag("--prompt-file") && len(inv.args) == 0 {
		// 题面留空 ⇒ 下面读检查点时补上；检查点也没有 ⇒ 用法错 2（「没有可续的检查点」）。
	} else {
		var rc int
		prompt, rc = chatPromptFromInv(inv, stderr)
		if rc != exitOK {
			return rc
		}
	}
	// 检查点里要记的**任务原文**（`--resume` 读回检查点时可能被换成上一轮那份）。
	checkpointTask := prompt
	// ★ GAP-20261026-01：`--host <机名>` —— 把**本轮**钉到指定机器（一次性 · 不写会话记录）。
	//   机名不认识 ⇒ 用法错 2 并点名已知机群；路由表读不到 ⇒ 8（不给结论）；两者都发生在**发请求之前**
	//   （零副作用）。✗ 任何一态都不许静默回落到另一台 —— 那正是本条缺口要治的病。
	hostPin := strings.TrimSpace(inv.flagVal("--host"))
	sendModel := "" // 本轮钉住的模型（模型闸/换机回显共用；空 = 壳不知道，交给网关判）
	if inv.hasFlag("--host") && hostPin == "" {
		return chatReportErr(inv, stderr, "usage", "missing_flag_value",
			"`--host` 给了旗标却没给机名（填路由表里声明的机名，如 `zerg agent ls` 里那些机名）", exitCodeOf("usage"))
	}
	// ★ 2026-11-05（GAP-20261026-01 退回项）：`--on-missing fail|fallback` —— 钉机「该机没有该模型」
	//   时的**本轮**处置。缺省 fail：点名机器 + 装载它的机器，一个请求都不发（旧行为逐字不变）。
	//   fallback：显式允许换机 —— 但仍只换到**实测驻留**的另一台，回执点名「因何换机」。
	//   ✗ 不做隐式回落：不写这枚旗标就永远 fail-closed；坏值/脱离 `--host` 都是用法错（退 2，零请求）。
	onMissing := strings.ToLower(strings.TrimSpace(inv.flagVal("--on-missing")))
	if inv.hasFlag("--on-missing") && onMissing == "" {
		return chatReportErr(inv, stderr, "usage", "missing_flag_value",
			"`--on-missing` 给了旗标却没给值（只认 `fail`（缺省）或 `fallback`）", exitCodeOf("usage"))
	}
	switch onMissing {
	case "", "fail", "fallback":
	default:
		return chatReportErr(inv, stderr, "usage", "bad_on_missing",
			fmt.Sprintf("`--on-missing %s` 不认识：只认 `fail`（缺省 · 点名该机与装载它的机器，不换机）或 `fallback`（显式允许换到确有驻留的那台，并回显原因）", onMissing),
			exitCodeOf("usage"))
	}
	if onMissing != "" && hostPin == "" {
		return chatReportErr(inv, stderr, "usage", "on_missing_without_host",
			"`--on-missing` 只与 `--host` 同用（没有钉机就没有「钉住那台缺模型」这回事；取值只认 fail|fallback）", exitCodeOf("usage"))
	}
	if hostPin != "" {
		known, _, _, _, knownHosts, herr := chatSendHostCheck(hostPin, "")
		if herr != nil {
			return chatReportErr(inv, stderr, "blocked", "fleet_unreadable",
				fmt.Sprintf("`--host %s` 要先读路由表 %s 核机名，读不到（%v）⇒ 不敢发（退码 8 · 一个字都没发）",
					hostPin, chatModelFleetPath(), herr), exitCodeOf("blocked"))
		}
		if !known {
			return chatReportErr(inv, stderr, "usage", "unknown_host",
				fmt.Sprintf("`--host %s` 不是路由表里声明的机名（已知机群：%s）⇒ 不会去猜一台机器",
					hostPin, orDash(strings.Join(knownHosts, ", "))), exitCodeOf("usage"))
		}
		if inv.hasFlag("--new") {
			// `--new` 档的模型就是 `--model`（不给 ⇒ 主控默认，本壳核不了 ⇒ 交给网关 fail-closed）。
			if m := strings.TrimSpace(inv.modelWant); m != "" {
				sendModel = m
				if rc := chatSendHostModelGate(inv, stderr, hostPin, m, onMissing); rc != exitOK {
					return rc
				}
			}
		}
	}
	// 会话来自哪一枚（✗ 三枚都不给 ⇒ 用法错 2：命令面无常驻 REPL ⇒ 必须点名）：
	sid := ""
	if inv.hasFlag("--new") {
		if inv.hasFlag("--session") || inv.last || inv.hasFlag("--last-in-cwd") {
			return chatReportErr(inv, stderr, "usage", "new_and_session_conflict",
				"`--new`（新开一个会话）与 `--session`/`--last`/`--last-in-cwd` 不许同给", exitCodeOf("usage"))
		}
		// ★ `--machine` 在**本 handler** 读（见 chatNewSessionCall 的 2026-12-01 注）⇒ 门73 归属正确。
		pinMachine := strings.TrimSpace(inv.flagVal("--machine"))
		id, rc := chatCreateSession(inv, stderr, pinMachine)
		if rc != exitOK {
			return rc
		}
		sid = id
	} else {
		id, rc := chatSessionFromInv(inv, stderr, "")
		if rc != exitOK {
			return rc
		}
		sid = id
	}
	// ★ T44：`--resume` —— 读检查点，翻成「接着做，别重头」的前导；**没有检查点 ⇒ 用法错 2 并点名**。
	//   `--resume` 不给 ⇒ 本段不进（✗ 不自动注入 —— 会吓到现有脚本 / 改变模型看到的第一句）。
	if resumeWant {
		cp, err := chatResumeLoad(sid)
		if err != nil {
			return chatReportErr(inv, stderr, "usage", "resume_checkpoint_unreadable",
				fmt.Sprintf("会话 %s 的续跑检查点读不了（%s）：%v ⇒ 不给结论（✗ 不猜上一步做到哪）",
					sid, chatResumePath(sid), err), exitCodeOf("usage"))
		}
		if cp == nil {
			return chatReportErr(inv, stderr, "usage", "no_resume_checkpoint",
				fmt.Sprintf("会话 %s **没有可续的检查点**（`%s` 不在）—— 只有撞过单轮墙钟（退码 11）的那一轮才会落检查点；正常结束的会话不留它",
					sid, chatResumePath(sid)), exitCodeOf("usage"))
		}
		// ★ 下一份检查点里记的必须是**原任务原文**（无题档就取检查点里的那份）：若记拼好的整段，
		//   二次超时会把前导套前导，越跑越长。
		if strings.TrimSpace(prompt) == "" {
			checkpointTask = strings.TrimSpace(cp.Prompt)
		} else {
			checkpointTask = prompt
		}
		prompt = chatResumeCompose(cp, prompt)
		fmt.Fprintf(stderr, "%s: `--resume` 接着上次：检查点 %s（%s · 超时 %s）\n",
			progName, chatResumePath(sid), chatResumeDoneSummary(*cp), orDash(cp.TimedOutAt))
	}
	// ★ T44：本轮开跑 ⇒ 记下「题面 + 已到手的事实」，并登记**到点钩子**（撞墙钟就落检查点 ＋ 给续跑命令）。
	//   ★ 不给 `--resume` 也登记：否则「下一轮撞了墙钟」照样没得续（钩子只在真超时才写盘，正常结束清掉）。
	//   ✗ 对正常输出零影响：`chatResumeObserve` 只读 `turn`，到点钩子 nil ⇒ 到点那几行一个字不多。
	resumeSid := sid
	chatResumeBegin(resumeSid, checkpointTask)
	defer chatResumeFinish()
	wallclockSetTimeoutHook(func(d time.Duration) []string {
		lines := chatResumeOnTimeout(d)
		if !inv.resume {
			fmt.Fprint(stderr, resumeBanner(exitTimeout, sid))
			c := exec.Command(os.Args[0], resumeArgsOnce(sid, "1800s")...)
			c.Stdout, c.Stderr = stdout, stderr
			if err := c.Start(); err != nil {
				fmt.Fprintf(stderr, "【自动续跑】起不来：%v\n", err)
			} else {
				fmt.Fprintf(stderr, "【自动续跑】已起 pid=%d 会话 %s 超时 1800s —— 父进程不等它\n", c.Process.Pid, sid)
				// ★ 登记（GAP-20261125-09）：把 pid / 会话 / 超时 / 父 pid 落进 chat-resumes/<pid>.json，
				//   结局由续跑自己在退出时写回同一条。登记失败**不许**影响续跑本身。
				if rerr := chatResumeRegister(c.Process.Pid, sid, 1800*time.Second, os.Getpid()); rerr != nil {
					fmt.Fprintf(stderr, "【自动续跑】登记失败：%v（跑照跑，只是这一趟脱管）\n", rerr)
				}
			}
		}
		return lines
	})
	defer wallclockSetTimeoutHook(nil)
	// ★ GAP-20261026-01：续话档的钉机校验 —— 模型取自**会话记录**（与 `chat model` 读面同一份真值）。
	// ✗ 不在壳里凭猜：读不到会话 ⇒ 由 `chatReadSessionNF` 照既有退码表收（8/2）。
	c := newClient()
	if hostPin != "" && !inv.hasFlag("--new") {
		se, rc := chatReadSessionNF(inv, c, sid, stderr, exitCodeOf("usage"))
		if rc != exitOK {
			return rc
		}
		if m := strings.TrimSpace(cell(se["model"])); m != "" {
			sendModel = m
			if rc := chatSendHostModelGate(inv, stderr, hostPin, m, onMissing); rc != exitOK {
				return rc
			}
		}
	}
	imgs, rc := chatImagesToDataURLs(inv, inv.flagVals("--images"), stderr)
	if rc != exitOK {
		return rc
	}
	// ★ 流式 / 非流式**唯一**的分档（§7.5 + §5.5）：
	//   · `--json` **强制**非流式（`O-3`＋`O-25`：包封单 blob · 门㉖：TTY/非 TTY `--json` 逐字相同）；
	//   · `--no-stream` 显式非流式；
	//   · **非 TTY**（stdout 不是终端）⇒ 非流式（可管道 · §5.5 ①）。
	streaming := !inv.jsonGiven && !inv.hasFlag("--no-stream") && inv.tty
	markdown := inv.hasFlag("--markdown") && !inv.jsonGiven && inv.tty

	body := map[string]any{"content": prompt}
	// ★ GAP-20261109-13：`--read-only` ⇒ 服务端置「只读会话」位并**持久化**，
	//   此后每一轮执行侧都只放读取面工具（闸在 ExecContext，不在提示词）。
	if inv.hasFlag("--read-only") {
		body["read_only"] = true
	}
	if len(imgs) > 0 {
		body["images"] = imgs
	}
	// ★ GAP-20261026-01：`--host` ⇒ 本轮随包带 `machine`（服务端只作用于本轮，不写会话记录）。
	//   `--on-missing` 同一包带过去（服务端再校验一次并随网关请求头透传）—— 不许壳里"替网关决定"。
	if hostPin != "" {
		body["machine"] = hostPin
		if onMissing != "" {
			body["on_missing"] = onMissing
		}
		if onMissing == "fallback" {
			fmt.Fprintf(stderr, "%s: 本轮钉机 %s（`--host`）；该机没装目标模型时按 `--on-missing fallback` 换到**确有驻留**的机器，回执点名原因\n",
				progName, hostPin)
		} else {
			fmt.Fprintf(stderr, "%s: 本轮钉机 %s（`--host`：只走该机；该机没装目标模型时网关 fail-closed 点名，不换机）\n",
				progName, hostPin)
		}
	}
	bb, _ := json.Marshal(body)

	turn, rc := chatPostTurn(inv, c, sid, string(bb), streaming, markdown, stdout, stderr)
	// ★ `O-17`：`turn != nil` 而 `rc != exitOK` ⇒ **服务端报 `done{interrupted:true}` 而本端没按过停**那一档
	//   （见 `chatPostTurn` 里的 `O-17` 分支）：结果面照出（包封 / 正文 ＋ `interrupted:"true"`），退码按它收
	//   —— ✗ 不当成功档（`rc` 一直带到本函数末尾那一处 `return`）。
	if rc != exitOK && turn == nil {
		return rc
	}
	// ★ 2026-11-05：`--on-missing fallback` 的**回显** —— 换没换机只认 `done.served_host`（服务端事实），
	//   ✗ 不拿"我们发过 fallback 意图"冒充"确实换了机"。三种读法各说各的（见 chatSendEchoPinFallback）。
	chatSendEchoPinFallback(stderr, hostPin, sendModel, onMissing, turn)
	// P95 会话自动换血：服务端已把本轮接到新会话 —— 本端跟着换账（last + 输出行都用新 id），
	// stderr 一行点名「旧 ⇒ 新」（人面知道续聊该用哪个 id）。没换 ⇒ 这几行一个字都不落。
	if turn.RotatedTo != "" {
		fmt.Fprintf(stderr, "已自动换血 ⇒ 新会话 %s（触发 %s · 读数 %s）\n", turn.RotatedTo, orDash(turn.RotateReason), orDash(turn.RotateReading))
		sid = turn.RotatedTo
	}
	// ★ T44（验收格③）：**正常结束** ⇒ 清掉检查点（旧会话 + 换血后的新会话都清）。
	//   判据：这一轮真走完（`done`）且不是中断档 —— 失败/中断档**不清**（那正是还能接着跑的那一轮）。
	if turn.Ended && !turn.Interrupted && rc == exitOK {
		chatResumeClear(resumeSid, stderr)
		if sid != resumeSid {
			chatResumeClear(sid, stderr)
		}
	}
	chatLastWrite(sid, stderr)
	// ★ T61（建议闭环 · 设计稿 §3②）：`done` ＝ 服务端已落库的**那一份**正文（`done.content` 与
	//   `chat show` 同源）⇒ 壳侧旁路采集「建议N：…」入候选池。✗ 不改 rc / 正文：失败只落
	//   `<状态目录>/chat-suggest-errors/<会话>.jsonl`（回合照旧跑完）。
	chatSuggestSweep(sid, turn.MessageID, turn.reportContent())
	// ★ 2026-11-18：交付判非 delivered ⇒ 退码 9（不再退 0）。中断档不算（那是「没跑完」，不是「假回执」）。
	undelivered := chatIsUndelivered(turn.Ended, turn.Interrupted, rc, turn.DeliveryVerdict)
	if undelivered {
		fmt.Fprintf(stderr, "%s: 本轮**未交付**（delivery_verdict=%s）⇒ 退码 %d；✗ 别把正文当成完成\n",
			progName, turn.DeliveryVerdict, exitUndelivered)
	}
	row := map[string]string{
		"session_id":       sid,
		"message_id":       turn.MessageID,
		"role":             "assistant",
		"content":          turn.reportContent(),
		"reasoning":        turn.reportReasoning(),
		"tool_calls":       chatJoinNonEmpty(turn.Tools, " | "),
		"title":            turn.Title,
		"interrupted":      strconv.FormatBool(turn.Interrupted),
		"steer_undrained":  chatJoinNonEmpty(turn.SteerUndrained, "\n"),
		"input_tokens":     turn.InputTokens,
		"output_tokens":    turn.OutputTokens,
		"reasoning_tokens": turn.ReasonTokens,
	}
	if inv.jsonGiven {
		if r := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); r != exitOK {
			return r
		}
		return chatExitForDelivery(undelivered, rc)
	}
	if streaming {
		fmt.Fprintf(stderr, "\n#%s · msg %s · in %s / out %s / think %s\n",
			sid, orDash(turn.MessageID), orDash(turn.InputTokens), orDash(turn.OutputTokens), orDash(turn.ReasonTokens))
	} else {
		out := row["content"]
		if markdown {
			out = chatMarkdownRender(out)
		}
		fmt.Fprint(stdout, out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stderr, "#%s · msg %s\n", sid, orDash(turn.MessageID))
	}
	return chatExitForDelivery(undelivered, rc)
}

// chatPostTurn —— 打一轮并**按同一套事件读法**收尾（流式逐字上 stdout / 非流式攒着一次出）。
//
// ★ 一条路径，两种渲染（§7.5 逐字「这**不是**在造第二条路径」）。
func chatPostTurn(inv *invocation, c *client, sid, body string, streaming, markdown bool, stdout, stderr io.Writer) (*chatTurn, int) {
	// `--wait`（§5.2）：撞租约（409）时**排队重试**而不是立刻退 14。默认档**立刻**报 14（✗ 不隐含排队）。
	deadline := time.Now().Add(30 * time.Minute)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest(http.MethodPost, c.base+"/api/chat/sessions/"+sid+"/send", strings.NewReader(body))
		if err != nil {
			return nil, chatReportErr(inv, stderr, "usage", "bad_request", err.Error(), exitCodeOf("usage"))
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("X-Auth-Token", c.token)
		// ★ 流式请求**不设** `http.Client.Timeout`（`Timeout` 是**整个请求**的钟 —— 会把长轮次腰斩）：
		//   上界走 §九 M8 的全局墙钟（`--timeout` ⇒ 派发层 `wallclock.go` ⇒ 到点退 11）＋ SIGINT（130）。
		resp, err := chatStreamClient.Do(req)
		if err != nil {
			return nil, chatReportErr(inv, stderr, "unreachable", "dial_failed",
				fmt.Sprintf("打不到主控 %s/send：%v", c.base, err), exitCodeOf("unreachable"))
		}
		if resp.StatusCode == http.StatusConflict && inv.wait && time.Now().Before(deadline) {
			resp.Body.Close()
			fmt.Fprintf(stderr, "%s: 会话 %s 已有轮次在跑（409）—— 按 `--wait` **排队重试**（第 %d 次）\n",
				progName, sid, attempt+1)
			time.Sleep(2 * time.Second)
			continue
		}
		if resp.StatusCode >= 400 {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			kind, detail, rc := chatErrToCode(resp.StatusCode)
			extra := ""
			if resp.StatusCode == http.StatusConflict {
				extra = "（§5.3：会话租约 409 ⇒ 14；要排队就给 `--wait`）"
			}
			return nil, chatReportErr(inv, stderr, kind, detail,
				fmt.Sprintf("主控 /send 返回 http_%d%s · 原样响应: %s",
					resp.StatusCode, extra, firstLine(strings.TrimSpace(string(raw)))), rc)
		}
		defer resp.Body.Close()
		// ★ GAP-20261026-02：`--progress` ⇒ 每轮 / 每工具调用一行**实时**写 stderr（无缓冲）
		//   ⇒ 墙钟到点 rc=11 进程被杀之后，最后一步仍在终端上；不给旗标 ⇒ sink 为 nil，读法不变。
		turn, err := chatReadSSEProg(resp.Body, streaming, markdown, stdout, stderr,
			newChatProgressSink(inv.hasFlag("--progress"), stderr))
		if err != nil {
			return nil, chatReportErr(inv, stderr, "blocked", "stream_truncated",
				fmt.Sprintf("读 /send 的事件流中断：%v ⇒ 不给结论（退码 8）", err), exitCodeOf("blocked"))
		}
		if turn.Err != "" {
			// `error` 事件 = 服务端把这一轮判成失败（或中断且落库也失败）——
			// ★ `O-17`：**本端没按过停**而服务端报 interrupted ⇒ 归 `1`（130 只留给「本端用户按的停」）。
			rc := exitCodeOf("failed")
			if turn.Interrupted {
				rc = exitCodeOf("failed")
			}
			return nil, chatReportErr(inv, stderr, "failed", "turn_error",
				fmt.Sprintf("服务端把这一轮判成失败：%s", turn.Err), rc)
		}
		// ★ `O-17`（2026-10-17 已拍）：服务端**只发** `done{interrupted:true}`（`turn.Err == ""`）而
		//   **本端没按过停** ⇒ 归 `1` —— ✗ 不许落回成功档 `0`（那正是本条缺口的现读形态）。
		//   「本端按过停」那条路**不在这里**：它是 `main.go` 的全局信号处理器（`os.Exit(exitInterrupted)` ⇒ 130）
		//   ⇒ 能走到本行即证明本端没按过 ⇒ 这一档一律归 `1`；`130` 只留给「本端用户按的停」。
		//   ★ 这一档**仍把 `turn` 交回调用方**（结果面要照出 `interrupted:"true"` ＋ 已收到的正文），
		//   由调用方出完结果面、再按本退码收尾（✗ 不在这里把结果面吞掉）。
		if turn.Interrupted {
			rc := exitCodeOf("failed")
			// 人面说明 ＋ 机器面 `error.kind`（族内唯一口 = `chatReportErr`）；★ 它的返回值就是本分支的码，
			// 本分支自己收尾（✗ 不采用它的返回值去退 —— 那会把结果面提前退掉）。
			_ = chatReportErr(inv, stderr, "failed", "turn_interrupted",
				"这一轮被中断（interrupted:true · ✗ 本端没按过停 ⇒ 被其它客户端 / 服务端中断）⇒ 照 `O-17` 归 `1`（130 只留给本端用户按的停）", rc)
			return turn, rc
		}
		return turn, exitOK
	}
}

// chatStreamClient —— 流式面专用客户端（✗ 不设 `Timeout` —— 见 `chatPostTurn` 里的那条口径）。
var chatStreamClient = &http.Client{}

// chatReadSSE —— 读一条 SSE 流（§7.1 分帧 + §7.2 事件全表）。
//
// ★ 分帧口径写死（照 SSE 规范与 §7.1）：**空行结束一帧**；帧内**全部** `data:` 行按 `\n` 拼接
// （服务端现读每帧只写一行，但客户端**必须**按规范收全 —— ✗ 只取第一行）。
func chatReadSSE(r io.Reader, streaming, markdown bool, stdout, stderr io.Writer) (*chatTurn, error) {
	return chatReadSSEProg(r, streaming, markdown, stdout, stderr, nil)
}

// chatReadSSEProg —— 同一条读法 ＋ 一个可选的进度面（`--progress` · GAP-20261026-02）。
//
// ★ 多出来的只有 `prog`：分帧、事件语义、`turn` 归并**一字不动**（✗ 不改落库语义）；
//
//	`prog == nil` ⇒ 与 `chatReadSSE` 完全同一条路（✗ 不另开第二条读法）。
func chatReadSSEProg(r io.Reader, streaming, markdown bool, stdout, stderr io.Writer, prog *chatProgressSink) (*chatTurn, error) {
	turn := &chatTurn{prog: prog, StartedAt: time.Now()}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	evName := ""
	var dataLines []string
	frameFlush := func() {
		if len(dataLines) > 0 {
			chatHandleEvent(turn, evName, strings.Join(dataLines, "\n"), streaming, markdown, stdout, stderr)
			// ★ 续跑检查点记账：只读 `turn`（轮数/工具/正文），不给 `--progress` / `--json` 加一个字节。
			//   没走 `cmdChatSend`（活状态 nil）⇒ 空操作。
			chatResumeObserve(turn)
		}
		evName, dataLines = "", nil
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			frameFlush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			evName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	frameFlush()
	return turn, sc.Err()
}

// chatHandleEvent —— 逐类事件的处理（§7.2 的 13 类全在册；✗ 未登记的类不静默 —— 见 default 支）。
func chatHandleEvent(turn *chatTurn, evName, data string, streaming, markdown bool, stdout, stderr io.Writer) {
	var o jsonObj
	if strings.TrimSpace(data) != "" {
		_ = json.Unmarshal([]byte(data), &o)
	}
	switch evName {
	case "delta":
		// `{type: "reasoning"|"output", text}`（`type` 闭集见 §7.2 第 1 行）。
		typ, text := cell(o["type"]), cell(o["text"])
		if typ == "output" {
			turn.Output.WriteString(text)
			if streaming {
				if markdown {
					fmt.Fprint(stdout, chatMarkdownRenderChunk(text))
				} else {
					fmt.Fprint(stdout, text)
				}
			}
		} else {
			// ★ `O-9`/§7.3：思考**不丢**（进机器面），默认**不显**（本版 ✗ 不加 `--show-reasoning`）。
			turn.Reasoning.WriteString(text)
		}
	case "done":
		turn.Ended = true
		turn.MessageID = cell(o["message_id"])
		turn.Title = cell(o["title"])
		turn.InputTokens = cell(o["input_tokens"])
		turn.OutputTokens = cell(o["output_tokens"])
		turn.ReasonTokens = cell(o["reasoning_tokens"])
		if sh := strings.TrimSpace(cell(o["served_host"])); sh != "" {
			turn.ServedHost = sh
		}
		// ★ GAP-20261017-17：`done.content` 有就收下（＝落库那一份）；✗ 别拿逐帧 `delta` 拼出来的串
		//   当正文 —— 那串含 reasoning、且 `max_rounds` 时被截断（现读形态：send 4 772 B 半截 ↔ show 1 516 B 成稿）。
		if c := cell(o["content"]); strings.TrimSpace(c) != "" {
			turn.FinalContent = c
		}
		// 思考列同一口径（两格同源到底；缺席 ⇒ 回落逐帧拼串，旧主控读数不变）。
		if r := cell(o["reasoning"]); strings.TrimSpace(r) != "" {
			turn.FinalReasoning = r
		}
		if v, ok := o["interrupted"]; ok && chatTruthy(cell(v)) {
			turn.Interrupted = true
		}
		// ★ 交付判（多视角合判）：内核退出原因 × 写盘行为 × 无据断言
		//   不打印就只能靠人看正文 —— 几次假回执正是这样混过去的。
		if dl := strings.TrimSpace(cell(o["delivery_line"])); dl != "" {
			fmt.Fprint(stdout, verdictBanner(dl))
		}
		turn.DeliveryVerdict = strings.TrimSpace(cell(o["delivery_verdict"]))
		// ★ GAP-20261123-04 片2：服务端把结局档一并给出（旧主控不给 ⇒ 空串，等价于「不续跑」）。
		turn.ExitKind = strings.TrimSpace(cell(o["exit_kind"]))
		// 【耗时】本趟多少秒、跑了几轮 —— 用来判断墙钟是否吃紧（父代 2026-11-14 补，原片 R1 超时未收尾）。
		// ★ 走 stderr：stdout 被多处用例钉死（流式须与 delta 逐字相同、正文不许被动）——
		//   元信息一律不进 stdout。
		// ★ 只在开了进度面时打：进度关档用例要求 stderr 一字不写（TestChatProgressOffIsByteIdentical）。
		if turn.prog != nil {
			if n, ok := o["rounds"].(float64); ok {
				fmt.Fprint(stderr, elapsedBanner(time.Since(turn.StartedAt), int(n)))
			} else {
				fmt.Fprint(stderr, elapsedBanner(time.Since(turn.StartedAt), 0))
			}
		}
		// P95 会话自动换血：服务端本轮已把会话换到新 id（缺席 = 没换）。
		if v := strings.TrimSpace(cell(o["rotated_to"])); v != "" {
			turn.RotatedTo = v
			turn.RotateReason = strings.TrimSpace(cell(o["rotate_reason"]))
			turn.RotateReading = strings.TrimSpace(cell(o["rotate_reading"]))
		}
		for _, s := range asList(o["steer_undrained"]) {
			turn.SteerUndrained = append(turn.SteerUndrained, cell(s))
		}
	case "error":
		turn.Err = cell(o["error"])
		if v, ok := o["interrupted"]; ok && chatTruthy(cell(v)) {
			turn.Interrupted = true
		}
	case "round":
		turn.Rounds++
		// ★ GAP-20261026-02：轮次边界（`round`）与服务端心跳（`hb`）—— 只在 `--progress` 档成行；
		//   ✗ 不进 `turn.Tools`（它们不是工具调用 —— 旧代码当「未登记事件」塞进 `--json tool_calls`，是噪音）。
		turn.prog.line(evName, o)
	case "hb":
		turn.prog.line(evName, o)
	case "tool_start":
		turn.Tools = append(turn.Tools, `{"name":`+jstr(cell(o["name"]))+`,"status":"start"}`)
		// ★ GAP-20261026-02：`--progress` 档每个工具调用**开始**一行（nil sink ⇒ 空操作）。
		turn.prog.line(evName, o)
	case "tool":
		turn.Tools = append(turn.Tools, chatToolCallJSON(o))
		turn.prog.line(evName, o)
	case "tool_ping", "compacting", "compact_done", "retry", "retry_done", "loop_hint", "resume", "checkpoint_failed", "round_start":
		// ★ 这九类**首版只在人面报一行进度**（§7.3/§8.2 的进度面）：正文只由 `delta{output}` 组装。
		//   ★ 与「未消费事件必须显式登记」（§7.10 第 4 条）同一方向：**列名在此**，✗ 不落 `_ => {}` 静默。
		if msg := chatProgressLine(evName, o); msg != "" {
			// ★ stdout **只放正文/协议帧**（§5.5 ②：stdout 纯净）—— 进度一律走 stderr。
			fmt.Fprintf(stderr, "%s\n", msg)
		}
	default:
		// 契约定源件（`G-B4` · §7.10）尚未落件 ⇒ 本版把「本壳不认的事件名」**点名**（✗ 不静默吞）：
		// 落 `turn.Tools` 里一格（机器面可见），人面不打印。
		turn.Tools = append(turn.Tools, `{"event":`+jstr(evName)+`,"unregistered":true}`)
	}
}

// chatProgressLine —— 九类进度事件的人面一句话（`§7.3`；空串 = 本版不显）。
func chatProgressLine(evName string, o jsonObj) string {
	switch evName {
	case "tool_ping":
		return fmt.Sprintf("… %s 跑了 %ss", cell(o["name"]), cell(o["elapsed"]))
	case "compacting":
		return "… 正在压缩历史"
	case "compact_done":
		return "… 压缩完成"
	case "retry":
		return fmt.Sprintf("… 第 %s 次重试（%s）", cell(o["attempt"]), cell(o["reason"]))
	case "retry_done":
		return "… 重试成功"
	case "loop_hint":
		switch cell(o["kind"]) {
		case "time_budget_warn":
			return fmt.Sprintf("⚠ 时间将尽 剩 %ss < 预估 %ss×2（已跑 %s 轮）",
				cell(o["remaining_s"]), cell(o["est_s"]), cell(o["rounds_done"]))
		case "time_budget_exhausted":
			return fmt.Sprintf("⚠ 时间耗尽 剩 %ss < 预估 %ss + 底 %ss（已跑 %s 轮 / 样本 %s）",
				cell(o["remaining_s"]), cell(o["est_s"]), cell(o["floor_s"]),
				cell(o["rounds_done"]), cell(o["samples"]))
		case "time_budget_skipped":
			return fmt.Sprintf("… 预算闸未启用（%s）", cell(o["why"]))
		}
		return fmt.Sprintf("⚠ 环提示 %s", cell(o["kind"]))
	case "resume":
		return fmt.Sprintf("… 从第 %s 步续跑", cell(o["from_step"]))
	case "checkpoint_failed":
		return fmt.Sprintf("⚠ 检查点失败 %s", cell(o["step"]))
	case "round_start":
		// 进度可见（2026-11-27）：让人看到「第几轮 / 已用多久 / 墙钟还剩多少」。
		// rounds_cap=0 表示无轮数上限（此时不要显示「N/N」，否则会误导成「快到头了」）。
		round := cell(o["round"])
		capStr := cell(o["rounds_cap"])
		tail := ""
		if rem := cell(o["remaining_s"]); rem != "" && rem != "-1" {
			tail = fmt.Sprintf(" · 墙钟剩 %ss", rem)
		}
		if capStr == "" || capStr == "0" {
			return fmt.Sprintf("… 第 %s 轮%s", round, tail)
		}
		return fmt.Sprintf("… 第 %s/%s 轮%s", round, capStr, tail)
	}
	return ""
}

// chatToolCallJSON —— `tool` 事件的一格（`{name,args,result}` · 逐字取载荷键 · ✗ 不重排内容）。
func chatToolCallJSON(o jsonObj) string {
	args := cell(o["args"])
	if args != "" && !json.Valid([]byte(args)) {
		args = jstr(args)
	}
	if args == "" {
		args = `null`
	}
	return `{"name":` + jstr(cell(o["name"])) + `,"args":` + args + `,"result":` + jstr(cell(o["result"])) + `}`
}

// ---- `chat show` -------------------------------------------------------------------------

// chatShowFields —— `--json` 可取字段（§5.4 扁平化：逐条消息一行 + 会话面重复列）。
//
// ★★ **字段名以本表为准**（`GAP-20261029-03`）：本表 ＋ 下面两处 `row := map[string]string{…}`
// 的**键名**是全命令唯一真源，两处必须逐字一致 —— `marshalObjectRegistered` 对「在册但本行
// **缺键**」是**整键略去**（不报错、不补空串）⇒ 表里有、row 里没填，`--json` 就**静默消失**
// （这正是本缺口的形态：「说有却没有」，人面/行式面照旧出正文，机器面那一整格不见）。
//
//	· 正文一律叫 `content`（✗ 不叫 `body` / `reply` / `answer` / `message`）—— 与主控
//	  `chat.Message` 的 `json:"content"`（`core/internal/chat/chat_message.go:18`）**同源同名**；
//	· 思考叫 `reasoning`（同上那条 struct 的 `json:"reasoning"`）；
//	· 窗口面（`--window`）的历史名 `text` **保留**，但它恒等于 `content`（同一局部量，见下）；
//	· 会话面重复列（`session_id`/`title`/`source`/`message_count`）只在**有该格**的那一档出现。
//
// ⇒ 今后加/改字段的定式：① 先改本表 ② 再改 row 构造处的键 ③ 补一格
// `TestChatShowJSONContentMatchesPlainView` 的断言（人面 ⟷ 机器面**逐字节**比）。
var chatShowFields = []string{"session_id", "title", "model", "machine", "source", "message_count",
	"message_id", "role", "content", "reasoning", "active", "timestamp", "tool_calls",
	"text", "around_id", "limit"}

// chatShowBodyClipRunes — 人面每条正文的显示上限（字符）。`--json`（机器面）与 `--full` 不受限。
// 取值 1200：中文约 3 字节/字 ≈ 3600 字节，落在下游 gateway 4000 字节窗口之内 ⇒ 人面残片与
// 模型看到的残片同量级（✗ 出现「人面比模型还窄」的反向迷惑）。
const chatShowBodyClipRunes = 1200

// chatEvidenceHiddenNote —— 默认档「已隐去」那一句（两处出口共用一份文案 · ✗ 不各写一遍）。
// 两格数：①整行取证头 ②正文行内嵌的片段（D02）—— 都只改读面，库内原文一字不动。
const chatEvidenceHiddenNote = "%s: 已隐去 %d 行取证头、%d 处内嵌（`[EXEC …]` / `[SIG …]`）—— " +
	"要看原文加 `--with-evidence`（库内原文未改）\n"

// chatShowWriteOut —— `chat show --out <件>`：把**未裁**正文落盘并回报路径 + 字节数（D01 的第二条出口）。
//
// 为什么要有它：工具面单次回包有 8000 字符窗（`internal/chat` 的 `zergClip`），`chat show --full`
// 已按「显式点名要全文 ⇒ 真不裁」放行（`zergCmdVerbatimRead`）；但会话本身可以远大于任何一次能塞进
// 上下文的回包 ⇒ 再给一条**落盘**出口，让「取全」不再受上下文预算约束。
//
// 口径：写的是**读面正文**（默认档已按同一口径滤掉取证头、`--with-evidence` 则逐字），
// ✗ 不套人面 1200 字符截断；每条前一行 `=== #<id> <role> <时间> ===` 便于按条定位。
//
// ★ 三族统一（task-1793899372646745000）：回执与 `gap ls` / `task ls` **逐字同一行**
// （`已写入 <件> · <N> 字节 · sha256 <前16>` · 唯一文案在 `render.go:outEmitReceipt`），落点判据
// 走 `fs` 读写面那一套（`outEmitResolve`）⇒ 仓外/系统目录的落点 rc=2 点名，不再「写哪儿都行」。
// 与那两族唯一的差别：本命令**保留 D01 的「未裁」语义** —— 落盘的是**读面正文**（人面 1200 字符
// 截断之前那一份），故它**不**等于缺省档 stdout（那一档本来就截断）；`--full` 档才与它同源。
func chatShowWriteOut(stdout, stderr io.Writer, inv *invocation, path string, parts []string, items int) int {
	data := []byte(strings.TrimRight(strings.Join(parts, "\n\n"), "\n") + "\n")
	abs, rc := outEmitResolve(inv, stderr, path)
	if rc != exitOK {
		return rc
	}
	if rc := outEmitWrite(inv, stdout, stderr, abs, data); rc != exitOK {
		return rc
	}
	fmt.Fprintf(stderr, "%s: 未裁正文（%d 字符 / %d 条）—— 按件读即可\n", progName, len([]rune(string(data))), items)
	return exitOK
}

func cmdChatShow(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	pos := ""
	if len(inv.args) > 0 {
		pos = inv.args[0]
	}
	sid, rc := chatSessionFromInv(inv, stderr, pos)
	if rc != exitOK {
		return rc
	}
	limit := chatWindowLimitDefault
	// ★ `--limit` **显式给了数** ⇒ 数说了算（`--full` 只补「没给数」那一档 · 见下方 `total` 之后那一段）。
	limitGiven := inv.hasFlag("--limit")
	if limitGiven {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if err != nil || n <= 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--limit %s` 不是正整数", inv.flagVal("--limit")), exitCodeOf("usage"))
		}
		limit = n
	}
	// ★ `--window <mid>`：走服务端 `GET /{id}/window?around_id=…&limit=…`（召回指针回到原文 ·
	//   §5.1 第 4 行）——**✗ 不在壳里重算窗口**（逻辑不重写 · §9.1 第 3 条）。
	if inv.hasFlag("--window") {
		mid := strings.TrimSpace(inv.flagVal("--window"))
		if _, err := strconv.ParseInt(mid, 10, 64); err != nil {
			return chatReportErr(inv, stderr, "usage", "bad_window",
				fmt.Sprintf("`--window %s` 应为消息序号（`around_id`）", mid), exitCodeOf("usage"))
		}
		path := fmt.Sprintf("/api/chat/sessions/%s/window?around_id=%s&limit=%d", sid, mid, limit)
		var resp jsonObj
		if rc := chatCall(inv, newClient(), http.MethodGet, path, "", &resp, stderr); rc != exitOK {
			return rc
		}
		// ★★ `GAP-20261029-03`：窗口端点回的是**一整块已渲染的窗口正文**（`text` 一格），
		//   ✗ 不是逐条消息数组 ⇒ 本档只有**一条** row。正文必须同时落进 `content`：
		//   ① `content` 是 `--json` 面取正文的**唯一权威名**（与逐条消息档同名同义）；
		//   ② 两个键取**同一个局部量** `blk`（✗ 各取一次 `resp[...]`）⇒ `--json content`
		//     与人面/行式面（打的就是 `blk`）**逐字节同源**；
		//   ③ 缺了 `content` 会**静默消失**（`marshalObjectRegistered` 对缺键是整键略去）——
		//      修前 `--json role,content` 在本档只出 `items:[{}]`，正是这一格没填。
		// ★ task-1793888592970426000：默认档滤掉 `[EXEC …]` / `[SIG …]` 取证头（`--with-evidence` 才逐字显示 ·
		//   只过滤**读面**，库里那份一字不动）。
		blk, blkHidden, blkInline := chatStripEvidenceHeaders(cell(resp["text"]), inv.withEvidence)
		if (blkHidden > 0 || blkInline > 0) && !inv.jsonGiven {
			fmt.Fprintf(stderr, chatEvidenceHiddenNote, progName, blkHidden, blkInline)
		}
		if outPath := inv.flagVal("--out"); outPath != "" {
			// D01 的第二条出口：整块窗口正文**不套 1200 字符截断**落盘，stdout 只回路径。
			if rc := chatShowWriteOut(stdout, stderr, inv, outPath, []string{
				fmt.Sprintf("=== #window around_id=%s limit=%s ===", cell(resp["around_id"]), cell(resp["limit"])),
				blk}, 1); rc != exitOK {
				return rc
			}
			if !inv.jsonGiven {
				return exitOK
			}
		}
		row := map[string]string{
			"session_id": sid,
			"machine":    cell(resp["machine"]), // 会话钉机（服务端窗口端点回话；旧主控缺 ⇒ 空串，✗ 不缺键）
			"text":       blk,                   // 窗口面历史名 —— 恒等于 content（同一局部量）
			"content":    blk,                   // 权威名（GAP-20261029-03）
			"around_id":  cell(resp["around_id"]),
			"limit":      cell(resp["limit"]),
		}
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		fmt.Fprintln(stdout, blk)
		return exitOK
	}
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodGet, "/api/chat/sessions/"+sid, "", &resp, stderr); rc != exitOK {
		return rc
	}
	se := asObj(resp["session"])
	if se == nil {
		se = resp
	}
	msgs := asList(resp["messages"])
	rows := []map[string]string{}
	hidden, inlineHidden := 0, 0 // 默认档滤掉的取证头整行数 / 行内片段数（`--with-evidence` ⇒ 恒 0；只做一句 stderr 提示，不改正文/退码）
	for _, it := range msgs {
		o := asObj(it)
		if o == nil {
			continue
		}
		// ★ 正文**只取一次**（`body`），`content` 与历史名 `text` 读**同一个局部量** ⇒ 两个名
		//   不可能漂（`GAP-20261029-03` 的口径：`text` 是 `--window` 档的历史名，本档必须同义同值）。
		//
		// ★★ 「没有正文」的形态（`GAP-20261104` 读面第一刀）：只有工具调用的那一类消息
		//   `content` 为空串 ⇒ `text` **整键不写**，机器面渲染成 `"text":null`
		//   （`marshalObjectRegistered` 对缺键写 `null` ⇒ **键在、值是 null**）。
		//   口径：`null` = 本条没有正文可取；`""` = 有正文、只是空 —— 两者不许混
		//   （✗ 不写空串冒充「没正文」）。`content` 保持旧口径（空即空串）：
		//   它是权威名、下游已按字符串读，改类型属破坏面。
		// ★ task-1793888592970426000：默认档滤掉两种取证头（`[EXEC …]` / `[SIG …]`）整行；
		//   `--with-evidence` ⇒ 逐字原样（缺省档的正文其余字节一字不动）。
		body, bodyHidden, bodyInline := chatStripEvidenceHeaders(cell(o["content"]), inv.withEvidence)
		hidden += bodyHidden
		inlineHidden += bodyInline
		row := map[string]string{
			"session_id": cell(se["id"]),
			"title":      cell(se["title"]),
			"model":      cell(o["model"]),
			"machine":    cell(se["machine"]),
			"source":     cell(se["source"]),
			"message_id": cell(o["id"]),
			"role":       cell(o["role"]),
			"content":    body,
			"reasoning":  cell(o["reasoning"]),
			"active":     cell(o["active"]),
			"timestamp":  chatTimeCell(o["timestamp"]),
			"tool_calls": cell(o["tool_calls"]),
		}
		if body != "" {
			row["text"] = body // 历史名 —— 恒等于 content（同一局部量）
		}
		rows = append(rows, row)
	}
	// ★ `message_count` = **该会话的消息总条数**（截尾前）—— ✗ 不是「本页行数」（修前口径写的是截尾后，
	//   那会让 `message_count` 随 `--limit` 变，与 §5.4 的「会话面重复列」语义相左）。
	total := len(rows)
	inv.metaAddJSON("total", strconv.Itoa(total))
	// ★★ `--full` = **取消条数上限**（2026-11-06 修 · 与帮助逐字一致）：
	//   修前 `--full` 只管「正文 1200 字符截断」，条数仍被缺省 20 压着 ⇒ 22 条的会话
	//   `--full` 只回 20 条而 `truncated=true`：名为「全」实为一页（用户实测口径）。
	//   口径（✗ 两旗标打架）：**`--limit N` 显式给了数 ⇒ 数说了算**（`--full` 只负责正文不裁）；
	//   **没给 `--limit` 而给了 `--full` ⇒ 条数上限取消**（返回全部，`meta.total` 照报）。
	//   只作用本档（逐条消息）；`--window` 走服务端口径、不受影响。
	if inv.full && !limitGiven && limit < total {
		limit = total
	}
	// ★★ 截断必须**自报**（`GAP-20261104` 读面第一刀）：本地 `--limit` 是**保留尾部**、
	// 砍掉**头部**（`rows[total-limit:]`）⇒ `cut_from` 恒 `head`（三值闭集 `truncatedDetailCutFromSet`）。
	// 修前：`items=3/total=16` 而 `truncated=false`、无 detail / 无 how_to_restore
	// ⇒ 下游把「一页」当「全集」（**无声丢数据**，比报错更坏）。
	//
	// 三格分工**逐字照 `K-1` / `§3.3` 钉死的落点**（✗ 不自造第四个键、✗ 不把续读入口塞进明细）：
	//
	//	· `truncated`               = 真裁了吗（布尔）
	//	· `meta.truncated_detail`   = **砍了多少**：四键 `{cut_from, kept_items, dropped_items, total_items}`
	//	                              · 单位一律「条目」· 三数自校 `kept+dropped==total` · **不含续读入口**
	//	                              · 唯一判定口 = `truncatedDetailJudge`（形状不合即红）
	//	· `meta.how_to_restore`     = **怎么取回**：一条**照着敲能跑**的命令
	//	· `warnings[]`              = **人读**一句「已裁 N 条」（N 与 `dropped_items` 同源同值 · `K-6`）
	//
	// ★ `truncated=false` 时三处**必须全缺席**（缺席 ≠ 假值 · 判据见 `truncatedDetailJudge` ①）。
	// ★ `meta.dropped` / `meta.total`（2026-11-06 · 任务 1793895819134495000 第 3 条）：让
	//   「这页是不是全集」在 **stdout JSON 里直读**，不必解 `truncated_detail` 那一层：
	//   `total` = 会话总条数（截尾前）· `dropped` = 被裁掉的条数（`0` = 一条没裁）。
	//   为什么 `0` 也写（不照 `truncated_detail` 的「没裁就缺席」）：两格是**计数**，`0` 是
	//   真值不是假值（同 `meta.count` 的形态）；缺席会被下游读成「不知道裁了多少」。
	dropped := 0
	if total > limit {
		dropped = total - limit
	}
	inv.metaAddJSON("dropped", strconv.Itoa(dropped))
	if dropped > 0 {
		kept := limit
		rows = rows[dropped:]
		inv.markTruncated()
		inv.warnf("已裁 %d 条", dropped) // N 与 dropped_items 同一局部量（K-6：一处算、两处写）
		inv.metaAddJSON("how_to_restore", jstr(chatShowResumeCmd(sid, total)))
		inv.metaAddJSON("truncated_detail", fmt.Sprintf(
			`{"cut_from":"head","kept_items":%d,"dropped_items":%d,"total_items":%d}`,
			kept, dropped, total))
		fmt.Fprintf(stderr, "%s: ⚠ 本页只列**最后** %d 条（会话共 %d 条 · 已裁头部 %d 条）—— **这不是全集**；续读：%s\n",
			progName, len(rows), total, dropped, chatShowResumeCmd(sid, total))
	}
	// ★ task-1793888592884714000：人面**每条正文**默认截断，且**截断处自带「看全」命令**
	// （修前只有一句 `[省略 N 字符]` 的截断、没有任何取回入口 ⇒ 读面只能猜去哪补看）。
	// 口径沿用本族既有分面：**人面可裁，但必须自报 + 给出口；机器面（`--json`）一字不裁**；
	// `--full` ⇒ 人面也逐字全给。上限 1200 字符（中文约 3 字节/字 ≈ 3600 字节 < 下游 gateway
	// 的 4000 字节窗口）⇒ 人面看到的残片不会比模型看到的更大，两面对同一段正文同量级。
	// ★ D01（2026-11-06）：`--out <件>` 落**未裁**全量正文 —— 必须做在下面那段人面截断**之前**
	// （截断是就地改 `r["content"]`，之后再落盘就只能拿到残片）。`--json` 档照写文件、机器面照旧出 JSON。
	if outPath := inv.flagVal("--out"); outPath != "" {
		parts := make([]string, 0, len(rows)*2)
		for _, r := range rows {
			parts = append(parts,
				fmt.Sprintf("=== #%s %s %s ===", orDash(r["message_id"]), r["role"], r["timestamp"]),
				r["content"])
		}
		if rc := chatShowWriteOut(stdout, stderr, inv, outPath, parts, len(rows)); rc != exitOK {
			return rc
		}
		if !inv.jsonGiven {
			return exitOK
		}
	}
	if !inv.jsonGiven && !inv.full {
		for _, r := range rows {
			if rs := []rune(r["content"]); len(rs) > chatShowBodyClipRunes {
				r["content"] = string(rs[:chatShowBodyClipRunes]) + fmt.Sprintf(
					"…[已省略 %d 字符｜看全：%s chat show %s --full（正文逐字 · 条数也全给） · 或 --out <件> 落盘（回报路径+字节数）]",
					len(rs)-chatShowBodyClipRunes, progName, sid)
			}
		}
	}
	for _, r := range rows {
		r["message_count"] = strconv.Itoa(total)
	}
	if (hidden > 0 || inlineHidden > 0) && !inv.jsonGiven {
		fmt.Fprintf(stderr, chatEvidenceHiddenNote, progName, hidden, inlineHidden)
	}
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	display := []string{"message_id", "role", "timestamp", "content"}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["message_id"], r["role"], r["timestamp"], r["content"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, display, table)
	fmt.Fprintf(stderr, "%s: 会话 %s · 消息 %d 条\n", progName, sid, total)
	return exitOK
}

// ---- `chat show` 的**取证头读面过滤**（task-1793888592970426000）---------------------
//
// 病灶（edge-node 实测）：每条工具结果开头都挂着 `[EXEC x-…]`（引用 rc / sha256 / 字节数 / hunk 的凭据行）
// 与紧跟的 `[SIG] …`（内核签名），读聊天记录时被逼着先处理取证信息，正文被挤到后面。
//
// 口径：
//   · **只过滤读面**：库里那份逐字不动（历史不可改 · 验签面还要读它）⇒ 这里只改 `chat show` 的出口；
//   · `--with-evidence` 才逐字显示（原样、不缺不少）；
//   · **正文一字不动**：只整行剔除取证头，其余字节（`rc=0` / `--- stdout ---` 段 / 正文）原样保留；
//     没有取证头时返回原串（`dropped==0` ⇒ 旧输出逐字节一致，零行为差）。

// chatIsEvidenceHeaderLine —— 这一「行」是不是取证头（`[EXEC …]` / `[SIG …]`）？
//
// ★ 判法刻意**窄**：`[EXEC` / `[SIG` 之后必须紧跟空白、`]`、`:`、`=` 或整行结束 —— 正文里
// `[EXECUTABLE] …` / `[SIGMA] …` 这一类**不是**取证头，一个字节都不许动。
func chatIsEvidenceHeaderLine(seg string) bool {
	t := strings.TrimSpace(seg)
	for _, p := range []string{"[EXEC", "[SIG"} {
		if !strings.HasPrefix(t, p) {
			continue
		}
		rest := t[len(p):]
		if rest == "" {
			return true
		}
		switch rest[0] {
		case ' ', ']', ':', '=':
			return true
		}
	}
	return false
}

// chatStripEvidenceHeaders —— 把 `[EXEC …]` / `[SIG …]` 两种取证头**整行**去掉（`keep=true` 原样返回）。
//
// ★ 「行」有**两种**分隔形态，必须都认（实测两种同时存在于同一会话）：
//   - 真换行 —— 助手正文里转抄的回执段；
//   - **字面两字符 `\n`** —— 工具回包落库的形态是
//     `[成功·N字] <tool_response>\n{"name": "zerg", "content": "rc=0\n[EXEC …]\n[SIG] …\n--- stdout ---\n…"}`，
//     内层换行是 **JSON 转义**（反斜杠 + n），整条消息里真换行只有 `<tool_response>` 前后两处
//     ⇒ 只按真换行切，这些行根本切不出来 —— 那正是「默认档滤不掉」的成因。
//
// 返回（过滤后的串, 去掉的**整行**数, 剔掉的**行内**片段数）。分隔符随**被保留**的那些行原样带走：
// 中间行被剔掉不会留下空行。
//
// ★ D02（2026-11-06）：只滤整行不够 —— 工具回执被转抄进正文时，`[EXEC x-…]` / `[SIG] …` 常与
// 本行文字同处一行（`已写 1 件 [EXEC x-a7f47b29]（凭据）`）⇒ 那一段仍露在默认档里。行内片段
// 由 `chatStripEvidenceInline` 按**钉死的形状**剔除，见那里的注释（负控：`[EXECUTABLE]` 不动）。
func chatStripEvidenceHeaders(s string, keep bool) (string, int, int) {
	if keep || s == "" {
		return s, 0, 0
	}
	type segT struct{ text, sep string }
	segs := make([]segT, 0, 16)
	for i := 0; ; {
		j := i
		sep := ""
		for j < len(s) {
			if s[j] == '\n' {
				sep = "\n"
				break
			}
			if s[j] == '\\' && j+1 < len(s) && s[j+1] == 'n' {
				sep = `\n`
				break
			}
			j++
		}
		segs = append(segs, segT{text: s[i:j], sep: sep})
		if sep == "" {
			break
		}
		i = j + len(sep)
	}
	keepSeg := make([]bool, len(segs))
	dropped, inline := 0, 0
	for k, sg := range segs {
		if chatIsEvidenceHeaderLine(sg.text) {
			keepSeg[k] = false
			dropped++
			continue
		}
		keepSeg[k] = true
		if cut, n := chatStripEvidenceInline(sg.text); n > 0 { // D02：行内片段
			segs[k].text = cut
			inline += n
		}
	}
	if dropped == 0 && inline == 0 {
		return s, 0, 0 // ★ 无取证头 ⇒ 原串返回（旧输出逐字节一致，✗ 不重排、✗ 不换行）
	}
	var b strings.Builder
	b.Grow(len(s))
	for k, sg := range segs {
		if !keepSeg[k] {
			continue
		}
		b.WriteString(sg.text)
		hasLater := false
		for m := k + 1; m < len(segs); m++ {
			if keepSeg[m] {
				hasLater = true
				break
			}
		}
		if hasLater {
			b.WriteString(sg.sep)
		}
	}
	return b.String(), dropped, inline
}

// ── D02：**行内**取证片段（2026-11-06 · 与行式剥离同一口径「只改读面、库里一字不动」）──────
//
// 病灶：默认档只剔**整行**，而工具回执被转抄进正文时，凭据那一段常与本行文字同处一行
// （`已写 1 件 [EXEC x-a7f47b29]（凭据）`、`结论见上 [SIG] sig_alg=hmac-sha256 …`）⇒ 仍露出。
//
// ★ 两条正则**刻意窄**（✗ 不按 `[EXEC` / `[SIG` 前缀一刀切 —— 那会把正文里
// `[EXECUTABLE]` / `[SIGMA]` 这类普通方括号文本也吃掉）：
//
//	· `[EXEC x-<8hex>]` —— `EXEC` 后必须正好是「一格空格 + `x-` + 8 位**小写** hex + `]`」
//	  （与 `zergNewExecID` 的发出形状逐字同源）；
//	· `[SIG]` ＋ 紧随的键值串 —— 括号闭合的 `]` 立即出现，键名限死 `ExecReceiptSigLine` 写出的
//	  那一组（`sig_alg|tool|rc|exec_id|signed_at|stdout_sha256|argv_sha256|sig`），每格 `键=非空白串`。
//
// ⇒ `[EXECUTABLE]`（`EXEC` 后是 `U`）与 `[SIGMA]`（`SIG` 后是 `M`）**形状就对不上**，一个字节不动。
var (
	chatInlineExecRe = regexp.MustCompile(`\[EXEC x-[0-9a-f]{8}\]`)
	chatInlineSigRe  = regexp.MustCompile(
		`\[SIG\](?:[ 	]+(?:sig_alg|tool|rc|exec_id|signed_at|stdout_sha256|argv_sha256|sig)=\S+)*`)
)

// chatStripEvidenceInline —— 剔掉一行里**内嵌**的取证片段，返回（新行, 剔掉几处）。
//
// 收尾两刀只在**真剔过**的那一行做（其余行一字不动）：① 连续空格压成一格（免得留下
// `已写 1 件  （凭据）` 这种双空格）；② 行尾空白收掉。行首缩进若被压过说明该行本就带片段 ——
// 这份输出的读面契约是「正文语义不变」，✗ 不承诺带片段的行仍逐字节对齐。
func chatStripEvidenceInline(line string) (string, int) {
	n := 0
	for _, re := range []*regexp.Regexp{chatInlineExecRe, chatInlineSigRe} {
		if m := re.FindAllStringIndex(line, -1); len(m) > 0 {
			n += len(m)
			line = re.ReplaceAllString(line, "")
		}
	}
	if n == 0 {
		return line, 0
	}
	for strings.Contains(line, "  ") {
		line = strings.ReplaceAll(line, "  ", " ")
	}
	return strings.TrimRight(line, " 	"), n
}

// chatShowResumeCmd —— 截断后**可复制的下一条命令**（`truncated_detail.resume` 的唯一真源）。
//
// 为什么是「更大的 `--limit`」而不是 `--offset N`：`chat show` **没有** `--offset`
// （`--offset` 只在 `chat ls` 的分页上）⇒ 写成 `--offset` 就是一条**跑不起来**的续读命令，
// 等于把「取不全」换成「照着敲也取不全」。本档已知全部条数 `total` ⇒ 直接把 `--limit`
// 提到 `total`（精确、一次取全），✗ 不写 2 倍之类的猜测值。
func chatShowResumeCmd(sid string, total int) string {
	if total < 1 {
		total = 1
	}
	return fmt.Sprintf("%s chat show %s --limit %d", progName, sid, total)
}

// ---- `chat abort` ------------------------------------------------------------------------

// chatAbortFields —— `--json` 可取字段（§5.4）。
var chatAbortFields = []string{"session_id", "aborted", "reason"}

func cmdChatAbort(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) == 0 {
		return chatReportErr(inv, stderr, "usage", "missing_id",
			"`zerg chat abort <id>` 缺会话 id", exitCodeOf("usage"))
	}
	sid, ok := chatNormalizeSessionRef(inv.args[0])
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_session_id",
			fmt.Sprintf("会话 id %q 形状不合法（只认完整 id）", inv.args[0]), exitCodeOf("usage"))
	}
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodPost, "/api/chat/sessions/"+sid+"/abort", "{}", &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{
		"session_id": sid,
		"aborted":    cell(resp["aborted"]),
		"reason":     cell(resp["reason"]),
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	fmt.Fprintf(stderr, "%s: abort 已发出（aborted=%s%s）—— 已流出的部分内容由服务端落库（附「（已中断）」）\n",
		progName, orDash(row["aborted"]), chatDashOr(row["reason"]))
	return exitOK
}

// ---- `chat steer` ------------------------------------------------------------------------

// chatSteerFields —— `--json` 可取字段（§5.4 · `O-4` 订正后的字段名 = `steer_queued`）。
var chatSteerFields = []string{"session_id", "steer_queued", "turn_running"}

func cmdChatSteer(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) < 2 {
		return chatReportErr(inv, stderr, "usage", "missing_steer_args",
			"`zerg chat steer <id> <文字>` 缺会话 id 或插话文字", exitCodeOf("usage"))
	}
	sid, ok := chatNormalizeSessionRef(inv.args[0])
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_session_id",
			fmt.Sprintf("会话 id %q 形状不合法（只认完整 id）", inv.args[0]), exitCodeOf("usage"))
	}
	text := strings.TrimSpace(strings.Join(inv.args[1:], " "))
	if text == "" {
		return chatReportErr(inv, stderr, "usage", "missing_steer_text",
			"插话文字是空的（服务端会拒 `content` 为空 · 见 `chat_handlers.go:130`）", exitCodeOf("usage"))
	}
	bb, _ := json.Marshal(map[string]any{"content": text})
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodPost, "/api/chat/sessions/"+sid+"/steer", string(bb), &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{
		"session_id":   sid,
		"steer_queued": cell(resp["steer_queued"]),
		"turn_running": cell(resp["turn_running"]),
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	// ★ 插话**必须有回执**（§7.9 末条）：`turn_running=false` ⇒ 服务端**不入库**（避免误挂到未来轮次）
	//   ⇒ 人面**如实说**「没挂上」，✗ 不许假装插进去了。
	if chatTruthy(row["turn_running"]) {
		fmt.Fprintf(stderr, "%s: 插话已挂（steer_queued=%s）—— 挂**下一次工具结果**\n", progName, orDash(row["steer_queued"]))
	} else {
		fmt.Fprintf(stderr, "%s: ⚠ 该会话此刻**没有运行中的轮次** ⇒ 服务端**没入库**（steer_queued=0）—— 想说的话请走 `chat send`（生成中按回车默认排队见 §7.9 · `O-14`）\n", progName)
	}
	return exitOK
}

// ---- `chat rm`（写面 ⇒ fail-closed：`--dry-run` 出计划件 / 缺 `--yes` ⇒ 2）-------------------

// chatRmFields —— `--json` 可取字段（§5.4）。`dry_run` 登表：干跑档恒有（`"true"`）、真写档见 `cmdChatRm` 该档 row。
var chatRmFields = []string{"session_id", "deleted", "dry_run"}

func cmdChatRm(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	// ★ 两道确认档自相矛盾 ⇒ 共享判定（与 `guard.go` 同一处 · ✗ 不另写一句判词）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		return chatReportErr(inv, stderr, "usage", "missing_id",
			"`zerg chat rm <id>` 缺会话 id", exitCodeOf("usage"))
	}
	sid, ok := chatNormalizeSessionRef(inv.args[0])
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_session_id",
			fmt.Sprintf("会话 id %q 形状不合法（只认完整 id）", inv.args[0]), exitCodeOf("usage"))
	}
	// ① `--dry-run`：只出**计划件**（零副作用 —— ✗ 不碰主控、✗ 不删任何东西）。
	if inv.dryRun {
		// ★ `J-5`（2026-10-17 已拍）：给了 `--json` ⇒ 计划件走 **stderr**、stdout 只留六键包封
		//   （stdout 是结果面 —— 混进人面计划件会让消费侧解析不到包封 · 门㉖ 两态也因此可比）。
		//   同族先例 = `script inventory sync` 的 `planOut := stdout; if inv.jsonGiven { planOut = stderr }`。
		planOut := stdout
		if inv.jsonGiven {
			planOut = stderr
		}
		fmt.Fprintln(planOut, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(planOut, "  动作     : %s chat rm\n", progName)
		fmt.Fprintf(planOut, "  危险档   : D2（硬删一个会话 —— **不可逆**：消息随之消失）\n")
		fmt.Fprintf(planOut, "  目标     : %s\n", sid)
		fmt.Fprintf(planOut, "  请求     : DELETE %s/api/chat/sessions/%s\n", newClient().base, sid)
		fmt.Fprintf(planOut, "  它会动   : 服务端**硬删**该会话与其消息（`DeleteSession` → `deleted:true`）\n")
		fmt.Fprintf(planOut, "  执行要   : --yes\n")
		fmt.Fprintf(planOut, "  来源     : 设计稿 §5.1 第 7 行 · §5.2（写面 fail-closed）· §5.3（退码取既有表）\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		// ★ `meta.changed` = **本次调用**是否真改变了状态（`idemSpec.Changed` · §九 M4）⇒ 干跑零副作用
		//   必须逐字 `false`；✗ 不许靠命令表派生（派生支 = `cmd.idem.Changed && cmd.danger != nil` ⇒
		//   危险命令恒 `true` · `main.go:5943-5944`）。
		//   同族先例：`agent registry --add --dry-run`（`family_agent_ops.go:735-736`）· `agent reload --dry-run`（`:314-315`）。
		changed := false
		inv.changed = &changed
		if inv.jsonGiven {
			// ★ 机器面：干跑也走 `selectJSON`（与真写档**同一处出口** ⇒ 形状一致）。
			//   `deleted:"false"` = 干跑**什么都没删**；`dry_run:"true"` = 这一档的标识。
			//   ★ 字段表仍以 `chatRmFields` 为准 —— 没登进表里的键**不会**出现在 `items` 里（✗ 不靠行里多塞键绕字段表）。
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields,
				map[string]string{"session_id": sid, "deleted": "false", "dry_run": "true"})
		}
		return exitOK
	}
	// ② 确认档 fail-closed（缺 `--yes` ⇒ 2 · **零副作用** · 从不提问 · 无 TTY 也一样）。
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
		guardMarkDecision(inv, guardDecisionApproval)
		fmt.Fprintf(stderr, "%s: `chat rm` 是 D2 档 —— **缺 --yes ⇒ 不执行**（§九 M3 C2 fail-closed）\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s chat rm %s --dry-run\n", progName, sid)
		fmt.Fprintf(stderr, "error.kind=usage · detail=yes_required · retryable=false · remedy=fix_usage\n")
		return exitCodeOf("usage")
	}
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodDelete, "/api/chat/sessions/"+sid, "", &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{"session_id": sid, "deleted": cell(resp["deleted"]), "dry_run": "false"}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	fmt.Fprintf(stderr, "%s: 会话 %s 已删（deleted=%s）—— 硬删，不可逆\n", progName, sid, orDash(row["deleted"]))
	return exitOK
}

// ---- `chat model` · `chat regenerate` · `chat rename` · `chat pin` · `chat archive` ----
// ---- `chat search` · `chat compact-reset` · `chat edit`（2026-10-28 · GAP-20261028-01…08）----
//
// ★ 这一批的由来（照缺口账写，✗ 不自由发挥）：UI（`ui/src/api.rs`）的 16 个 `chat_*_async`
// 早就打得着 `/api/chat/*` 的这一面，而 CLI `chat` 族只有 11 条子命令 ⇒ **UI 有、CLI 没有 = 8 项**
// （`GAP-20261028-01` model · `-02` regenerate · `-03` rename · `-04` pin · `-05` archive ·
// `-06` search · `-07` compact-reset · `-08` edit）。本节把它们补成**同形**的 CLI 正门。
//
// ★ 三条硬边界（与上面 11 条**逐字同一条**，✗ 不因「新面」放宽）：
//
//	① **只走既有端点**（`chat_handlers.go:190-205` 的 `RegisterChatRoutes` 现读清单）——
//	   ✗ 不新造端点、✗ 不直连 SQLite（`chat.db` 只有服务端能写）、✗ 不另开一个后端；
//	② **只经 `chatCall`**（本族唯一 HTTP 出口）⇒ 退码分档 / 解析失败算 8 / 原样回显**一处一制**；
//	③ **写面回读确认**：`UpdateTitle` / `UpdateModel` / `SetPinned` 现读只回 `{"ok":true}`
//	   ⇒ 「回执 200」不等于「真落地」。凡写面一律落一次 `GET /sessions/{id}` 取真值比对，
//	   不符 ⇒ **8（blocked · 不给结论）** —— ✗ 不把「打到了」当「改成了」（假绿的典型形状）。
//
// ★ 退码分档（逐档都在 `chatErrToCode`，本批**一个码都不新增**）：
// 404 ⇒ 2（`session_not_found` / 消息不存在同理走 404 那一档）· 409 ⇒ 14（会话租约）·
// 401 ⇒ 4（未认证）· 400 ⇒ 2（请求体）· 连不上 ⇒ 12 · 响应解析不了 ⇒ 8。

// chatArgAt —— 取第 i 枚位置参数（越界给空串 —— ✗ 不 panic：`chat model` 可省 id）。
func chatArgAt(inv *invocation, i int) string {
	if inv == nil || i < 0 || i >= len(inv.args) {
		return ""
	}
	return strings.TrimSpace(inv.args[i])
}

// chatReadSession —— 读回会话对象（**写面确认**与 `chat model` 显示当前值的**唯一**取数口）。
//
// 为什么要它：`POST /{id}/model|title|pinned|archive` 的响应体里**没有**改后的值
// （现读实据：`writeChatJSON(w, 200, map[string]any{"ok": true})`），只认回执就会把
// 「服务端没真写」读成「成功」。⇒ 一律再读一次 `GET /api/chat/sessions/{id}` 拿 `session`。
func chatReadSession(inv *invocation, c *client, sid string, stderr io.Writer) (jsonObj, int) {
	return chatReadSessionNF(inv, c, sid, stderr, exitCodeOf("usage"))
}

// chatReadSessionNF —— 读会话，404 按调用方指定档位报（`chat model` 用 8）。
func chatReadSessionNF(inv *invocation, c *client, sid string, stderr io.Writer, notFoundRC int) (jsonObj, int) {
	var resp jsonObj
	if rc := chatCallNF(inv, c, http.MethodGet, "/api/chat/sessions/"+sid, "", &resp, stderr, notFoundRC); rc != exitOK {
		return nil, rc
	}
	se := asObj(resp["session"])
	if se == nil {
		return nil, chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控读会话的响应里没有 session 对象 ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	return se, exitOK
}

// chatWriteNotEffective —— 写面「回执成功但读回不符」的**唯一**出口（✗ 各命令不许各写一句判词）。
//
// 退码 8 = 「打到了主控、但拿不到可信真值」这一档（§5.3）；✗ **不是** 0（假绿）、
// ✗ 不是 1（那会被读成「命令自己错了」）—— 真相是「服务端承诺的写没生效」。
func chatWriteNotEffective(inv *invocation, stderr io.Writer, what, sid, want, got string) int {
	return chatReportErr(inv, stderr, "blocked", "write_not_effective",
		fmt.Sprintf("%s 回执成功，但读回不符（会话 %s · 要的是 %q · 读回 %q）⇒ 不给结论（退码 8）", what, sid, want, got),
		exitCodeOf("blocked"))
}

// ---- `chat model` -------------------------------------------------------------------

// chatModelFields —— `--json` 可取字段。
//
// ★ 2026-11-04（`GAP-20261028-01` 补笔）：读面不能再只报一个模型名 —— 用户问的是
// 「这个会话现在跑在哪台机、这个模型能不能路由过去」，四格缺一格都答不了：
//
//	· `model` / `machine`      —— 会话记录里钉的模型与机器（`machine` 空 = 未钉 · 默认择优）
//	· `updated_at`             —— **会话记录的活动时间**（库内没有独立的「模型改写时刻」，
//	                              故 `updated_at_source` 恒 `last_activity_at` —— ✗ 不冒称改写时刻）
//	· `routable` + `_reason`   —— 该模型在**该机路由表**里，且（有驻留证据 / 声明了冷启动）
//	· `route_hosts` / `resident` —— 证据本身（哪几台声明了它 · 该机驻留表里有没有它）
var chatModelFields = []string{
	"session_id", "model", "machine", "updated_at", "updated_at_source",
	"routable", "routable_reason", "route_hosts", "resident",
	"previous_model", "changed",
}

// chatModelRoute —— 「可路由」判定的中间结果（每一格来路都能在 `routable_reason` 里说清）。
type chatModelRoute struct {
	Canonical string   // 别名解析后的标准名（无别名时 = 原名）
	Hosts     []string // 路由表 `models:` 里声明了该模型的机器（去重、排序）
	InRoute   bool     // 会话机器（未钉则任一候选机）在 `Hosts` 里
	Resident  bool     // 驻留表命中（真证据）
	Known     bool     // 驻留表**读到了**（false = 不拿缺数据当结论）
	Routable  bool
	Reason    string
}

// chatModelFleetPath —— 路由表位置，口径与主控 `UpdateModel` 的写前校验同源：
// 显式 `ZERG_FLEET_YAML` ＞ cwd/gateway/fleet.yaml ＞ 仓根/gateway/fleet.yaml。
//
// ★ 为什么本壳要读同一份 `gateway/fleet.yaml`：可路由 = 「该模型在该机路由表里」——
// 路由表真源只有一份；另问一个端点/另抄一张表都会与写入校验漂移（`UpdateModel` 的注释原话）。
func chatModelFleetPath() string {
	if p := strings.TrimSpace(os.Getenv("ZERG_FLEET_YAML")); p != "" {
		return p
	}
	if wd, err := os.Getwd(); err == nil {
		p := filepath.Join(wd, "gateway", "fleet.yaml")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(repoRoot(), "gateway", "fleet.yaml")
}

// chatModelRouteOf —— 只读算「可路由」三格（✗ 一个写请求都不发）。
//
// 判据（逐字照缺口定义「可路由 = 该模型在该机路由表里且有驻留证据 / 或声明的冷启动可行」）：
//
//	① 模型（别名先归一）必须在路由表 `models:` 里，且**会话机器**是它的候选 host 之一；
//	   `machine` 为空（未钉）⇒ 任一台候选机可路由即算 —— 理由里写清候选机。
//	② 驻留证据：`GET /api/fleet/status` 的该机 `resident[].alias`（或 `models[]`）含它
//	   ⇒ `resident=true`；没有驻留但路由表**声明了 file/backend**（冷启动可行）⇒ 仍算可路由。
//	③ 驻留表**读不到** ⇒ `Known=false`，理由里明说「驻留未核」（✗ 不把「读不到」写成「没驻留」）。
//
// ★ 这一段探测失败**不把整个读面判红**：模型/机器是会话记录的真值，路由面是附加证据；
// 读不到就 `routable=false` + `Reason` 写明来路 —— 下游看 reason，不会被假绿骗。
func chatModelRouteOf(c *client, machine, model string) chatModelRoute {
	r := chatModelRoute{Canonical: model}
	if strings.TrimSpace(model) == "" {
		r.Reason = "会话记录里没有 model 字段（空模型名不可路由）"
		return r
	}
	data, err := os.ReadFile(chatModelFleetPath())
	if err != nil {
		r.Reason = fmt.Sprintf("路由表读不到（%v）⇒ 无法判定可路由", err)
		return r
	}
	cfg, err := config.ParseFleetConfig(data)
	if err != nil {
		r.Reason = fmt.Sprintf("路由表解析失败（%v）⇒ 无法判定可路由", err)
		return r
	}
	if canon := strings.TrimSpace(cfg.Aliases[model]); canon != "" {
		r.Canonical = canon
	}
	// 别名指向的标准名优先；别名表坏/指向不存在的名字时再回看原名（✗ 直接判「不在表里」）。
	for _, m := range []string{r.Canonical, model} {
		cands := cfg.Models[m]
		if len(cands) == 0 {
			continue
		}
		r.Canonical = m
		seen := map[string]bool{}
		for _, cand := range cands {
			h := strings.TrimSpace(cand.Host)
			if h != "" && !seen[h] {
				seen[h] = true
				r.Hosts = append(r.Hosts, h)
			}
		}
		break
	}
	if len(r.Hosts) == 0 {
		r.Reason = fmt.Sprintf("模型 %q 不在路由表 models: 里", model)
		return r
	}
	sort.Strings(r.Hosts)
	if machine == "" {
		r.InRoute = true // 未钉机器 ⇒ 默认择优：任一候选机可路由即算
	} else {
		for _, h := range r.Hosts {
			if h == machine {
				r.InRoute = true
				break
			}
		}
	}
	if !r.InRoute {
		r.Reason = fmt.Sprintf("路由表里 %q 只在 %s，不含会话机器 %q", r.Canonical, strings.Join(r.Hosts, ","), machine)
		return r
	}
	resident, state, known := chatModelResidentOf(c, machine, r.Canonical, r.Hosts)
	r.Resident, r.Known = resident, known
	r.Routable = true
	// 理由句：机器钉了就点名那台；未钉就点名候选机（✗ 不写「任一候选机（Mr2109,edge-node） 的 resident 表」
	// 那种两句拼一半的句子 —— 实跑时读起来像机器名叫「任一候选机」）。
	switch {
	case resident && machine != "":
		r.Reason = fmt.Sprintf("驻留证据：%s 的 resident 表含 %q", machine, r.Canonical)
	case resident:
		r.Reason = fmt.Sprintf("驻留证据：候选机 %s 之一在 resident 表里有 %q", strings.Join(r.Hosts, ","), r.Canonical)
	case known:
		r.Reason = fmt.Sprintf("声明可冷启动：路由表 %s 有 %q 的 file/backend 条目，当前无驻留", strings.Join(r.Hosts, ","), r.Canonical)
	default:
		r.Reason = fmt.Sprintf("声明可冷启动：路由表 %s 有 %q 的 file/backend 条目（驻留表读不到，驻留未核）", strings.Join(r.Hosts, ","), r.Canonical)
	}
	if resident && strings.TrimSpace(state) != "" {
		r.Reason += fmt.Sprintf("（state=%s）", state)
	}
	return r
}

// chatModelResidentOf —— 驻留证据（`GET /api/fleet/status` 的 `machines.<机>.resident[]`）。
//
// 返回 (命中, 状态字, 驻留表是否读到)。第三格是**独立**的：读到表但没有这台机
// （该机未上报）也算「读到」——冷启动声明仍成立；读不到（打不通/解析不了）才是 unknown。
func chatModelResidentOf(c *client, machine, model string, hosts []string) (bool, string, bool) {
	status, body, err := sendJSON(c, http.MethodGet, "/api/fleet/status", "")
	if err != nil || status != http.StatusOK {
		return false, "", false
	}
	var resp struct {
		Machines map[string]struct {
			Models   []string `json:"models"`
			Resident []struct {
				Alias string `json:"alias"`
				State string `json:"state"`
			} `json:"resident"`
		} `json:"machines"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil || len(resp.Machines) == 0 {
		return false, "", false
	}
	targets := hosts
	if machine != "" {
		targets = []string{machine}
	}
	for _, m := range targets {
		mm, ok := resp.Machines[m]
		if !ok {
			continue
		}
		for _, r := range mm.Resident {
			if strings.TrimSpace(r.Alias) == model {
				return true, r.State, true
			}
		}
		for _, nm := range mm.Models {
			if strings.TrimSpace(nm) == model {
				return true, "", true
			}
		}
	}
	return false, "", true
}

// chatSendHostCheck —— `chat send --host <机名>` 的**写前**校验（只读路由表 · 零请求 · 零副作用）。
//
// 缺口 GAP-20261026-01 的病：`--model` 跨机同名模型时被路由到**没装它的那台**，
// 上游吐 502、还不点名是哪台。⇒ 钉机这件事必须在**发请求之前**用路由表判掉，三格：
//
//	① 机名不在路由表声明的机群里（`fleet:` 键 ∪ `models:` 候选 host）⇒ known=false（调用方退 2，点名机群）
//	② 机名在、模型不在该机的候选里 ⇒ ok=false + canon（调用方退 1，点名该机 + 列出**确有它的机器**）
//	③ 机名在、模型也在 ⇒ ok=true
//
// ★ 返回 err 只表示「路由表读不到 / 解析不了」—— 调用方一律退 8（不给结论），
// ✗ 不把「读不到」写成「没装」（那会把一次读盘失败变成一次拒发）。
// ★ 模型名不在表里（或为空）⇒ 本函数不敢下「没装」的结论 ⇒ ok=true（交给网关 fail-closed 点名）。
// ★ **本函数绝不换机**：给了 `--host` 就是钉住那台。网关侧同口径（`route_pin_model_unavailable`
// fail-closed，见 core/internal/gateway/route_pin.go）—— 只有人显式改 `--host` 才换机。
func chatSendHostCheck(host, model string) (known, ok bool, canon string, hostsWith, knownHosts []string, err error) {
	data, rerr := os.ReadFile(chatModelFleetPath())
	if rerr != nil {
		return false, false, "", nil, nil, rerr
	}
	cfg, perr := config.ParseFleetConfig(data)
	if perr != nil {
		return false, false, "", nil, nil, perr
	}
	seen := map[string]bool{}
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h != "" && !seen[h] {
			seen[h] = true
			knownHosts = append(knownHosts, h)
		}
	}
	for h := range cfg.Fleet {
		add(h)
	}
	// ★ 机群 = `fleet:` 键 ∪ **全部** `models:` 候选 host —— 只按 `fleet:` 算会把
	// 只在 models: 里出现的机名误判成「不存在」（实测：models-only 路由表 ⇒ 已知机群空）。
	for _, cands := range cfg.Models {
		for _, cand := range cands {
			add(cand.Host)
		}
	}
	canon = strings.TrimSpace(model)
	if canon != "" {
		if c := strings.TrimSpace(cfg.Aliases[canon]); c != "" {
			canon = c
		}
	}
	onHost := false
	for _, m := range []string{canon, strings.TrimSpace(model)} {
		cands := cfg.Models[m]
		if len(cands) == 0 {
			continue
		}
		canon = m
		with := map[string]bool{}
		for _, cand := range cands {
			h := strings.TrimSpace(cand.Host)
			add(h)
			if h == "" || with[h] {
				continue
			}
			with[h] = true
			hostsWith = append(hostsWith, h)
			if h == host {
				onHost = true
			}
		}
		break
	}
	sort.Strings(knownHosts)
	sort.Strings(hostsWith)
	if !seen[host] {
		return false, false, canon, hostsWith, knownHosts, nil
	}
	if canon == "" || len(hostsWith) == 0 {
		return true, true, canon, hostsWith, knownHosts, nil // 核不了 ⇒ 不判「没装」
	}
	if onHost {
		return true, true, canon, hostsWith, knownHosts, nil
	}
	return true, false, canon, hostsWith, knownHosts, nil
}

// chatSendHostModelGate —— `--host` ＋ 模型名的**唯一**判词出口（`--new` 与续话两条路共用）。
//
// 退码：表读不到 ⇒ 8（不给结论）· 该机没装且**没有显式 fallback** ⇒ 1（点名机器与模型，列出确有它的机器）。
// ★ 缺省文案里逐字写「不静默换机」—— 让脚本也能一眼认出这不是路由噪音；`--on-missing fallback`
// 档不是"放行不管"：仍在**发请求之前**把「该机没装、别处有谁」写到 stderr（换机原因的第二手证据），
// 真正的换机决定交给网关（只有它能看见实测驻留）。
func chatSendHostModelGate(inv *invocation, stderr io.Writer, host, model, onMissing string) int {
	_, ok, canon, hostsWith, _, herr := chatSendHostCheck(host, model)
	if herr != nil {
		return chatReportErr(inv, stderr, "blocked", "fleet_unreadable",
			fmt.Sprintf("`--host %s` 要先读路由表 %s 核「该机装没装 %q」，读不到（%v）⇒ 不敢发（退码 8 · 一个请求都没发）",
				host, chatModelFleetPath(), model, herr), exitCodeOf("blocked"))
	}
	if ok {
		return exitOK
	}
	with := "路由表里没有任何机器声明它（看 `zerg model ls`）"
	if len(hostsWith) > 0 {
		with = fmt.Sprintf("装载它的机器：%s", strings.Join(hostsWith, ", "))
	}
	if onMissing == "fallback" {
		fmt.Fprintf(stderr, "%s: `--host %s` 上没有模型 %q（%s）⇒ 按 `--on-missing fallback` 交网关按**实测驻留**换机；别处也无驻留则仍 fail-closed 点名\n",
			progName, host, canon, with)
		return exitOK
	}
	msg := fmt.Sprintf("`--host %s`：模型 %q 在这台上**没有装载**（路由表 models: 里 %s 不是它的候选机）", host, canon, host)
	if len(hostsWith) > 0 {
		msg += fmt.Sprintf("；装载它的机器：%s（要换机请显式改 `--host`，或加 `--on-missing fallback`）", strings.Join(hostsWith, ", "))
	} else {
		msg += "；路由表里没有任何机器声明它（看 `zerg model ls`）"
	}
	msg += " ⇒ ✗ 不静默换机（本轮一个请求都没发）"
	return chatReportErr(inv, stderr, "failed", "host_model_unavailable", msg, exitCodeOf("failed"))
}

// chatSendEchoPinFallback —— `--on-missing fallback` 的**人面回执**：写明「因何换机」。
//
// 唯一凭据是 `done.served_host`（服务端回报的**实际**应答机），✗ 不拿推断凑：
//
//	· served_host 缺席（旧主控 / 中断档没给）⇒ 只说"意图已送达、换没换无法下结论"（不编一个"已换机"）
//	· served_host == 钉的机         ⇒ 该机可用，未换机
//	· served_host != 钉的机         ⇒ 换机，逐字点名「哪台缺、因何、改由谁答」
func chatSendEchoPinFallback(stderr io.Writer, host, model, onMissing string, turn *chatTurn) {
	if onMissing != "fallback" || host == "" || turn == nil {
		return
	}
	what := "目标模型"
	if m := strings.TrimSpace(model); m != "" {
		what = fmt.Sprintf("「模型 %q」", m)
	}
	served := strings.TrimSpace(turn.ServedHost)
	switch {
	case served == "":
		fmt.Fprintf(stderr, "%s: ⚠️ 本轮 `--on-missing fallback` 已随请求送达，但服务端没回 `served_host` ⇒ 换没换机本端不下结论（要查请看 `zerg core log` 的 route_pin 行）\n", progName)
	case served == host:
		fmt.Fprintf(stderr, "%s: ✅ 本轮未换机：%s 在 `--host %s` 上可用（served_host=%s）\n", progName, what, host, served)
	default:
		fmt.Fprintf(stderr, "%s: ↩️ 换机说明：`--host %s` 上%s没有可用驻留（未装载/未驻留）⇒ 按 `--on-missing fallback` 改由 %s 应答（served_host=%s）\n",
			progName, host, what, served, served)
	}
}

// chatModelTimeCell —— 会话时间戳 → RFC3339（服务端给的是 float 秒；✗ 只认 int 的旧格式化会原样吐小数）。
func chatModelTimeCell(v any) string {
	s := cell(v)
	if s == "" {
		return ""
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		return time.Unix(int64(f), 0).Format(time.RFC3339)
	}
	return s
}

// chatModelMachineCell —— 人面机器格：空 = 未钉（服务端按默认择优选机），✗ 不落空串。
func chatModelMachineCell(m string) string {
	if strings.TrimSpace(m) == "" {
		return "（未钉 · 默认择优）"
	}
	return m
}

// chatModelValidate —— 写前名字校验：权威集合 = 路由表 `models:` ∪ `aliases:`（与读面同源同文件）。
//
// ★ 2026-11-04 实测（`GAP-20261028-01` 补笔踩到的真坑）：服务端 `POST /{id}/model` 这一版
// **不拒未知模型名** —— `chat model <sid> --model zzz-not-a-model --yes` 实测 HTTP 200，
// 会话记录当场被写成 `zzz-not-a-model`（已回滚）。故写面**必须**壳侧 fail-closed：
//
//	· 表读不到 ⇒ 返回 err（调用方退 8：「不给结论」不等于「放行」）
//	· 名字不在表里 ⇒ canon=""（调用方退 1 + 最近名 suggestion）
//	· 别名 ⇒ 归一回 `models:` 里的标准名再写（盘上不留别名，路由面与写面同一个名字）
func chatModelValidate(want string) (string, []string, error) {
	data, err := os.ReadFile(chatModelFleetPath())
	if err != nil {
		return "", nil, err
	}
	cfg, err := config.ParseFleetConfig(data)
	if err != nil {
		return "", nil, err
	}
	known := make([]string, 0, len(cfg.Models)+len(cfg.Aliases))
	for m := range cfg.Models {
		known = append(known, m)
	}
	for a := range cfg.Aliases {
		known = append(known, a)
	}
	sort.Strings(known)
	if canon := strings.TrimSpace(cfg.Aliases[want]); canon != "" {
		return canon, known, nil
	}
	if _, ok := cfg.Models[want]; ok {
		return want, known, nil
	}
	return "", known, nil
}

// chatModelEditDist —— Levenshtein（小写归一）—— 只为「打错一个字」给出最近名。
func chatModelEditDist(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if v := cur[j-1] + 1; v < m {
				m = v
			}
			if v := prev[j-1] + cost; v < m {
				m = v
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// chatModelSuggestion —— 最近名建议；差得太远（>len/3 且 >2）就不硬凑一个，免得误导。
func chatModelSuggestion(want string, known []string) string {
	best, bestD := "", 1<<30
	for _, k := range known {
		if d := chatModelEditDist(want, k); d < bestD {
			best, bestD = k, d
		}
	}
	if best == "" {
		return ""
	}
	lim := len([]rune(want)) / 3
	if lim < 2 {
		lim = 2
	}
	if bestD > lim {
		return ""
	}
	return best
}

func cmdChatModel(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if inv.jsonGiven {
		// 字段名非法在**动手之前**判掉（零副作用 —— 与 `chat send` 同口径）。
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	// 新模型名走 `--model`（本命令的**唯一**写入口）。位置参数第 2 格这里也认，但它到不了：
	// dispatch 的 `posarity.go` 把 `chat model` 的上限钉在 **1**（多给一枚 ⇒ 「多余位置参数」rc=2，
	// 零副作用）。★ 2026-11-04 实测：把上限调成 2 的改动会被并发会话整件重写覆盖 —— 故不依赖它；
	// 若日后登记表放开到 2，下面那段就地生效（两处同给且不同 ⇒ 用法错 2）。
	want := strings.TrimSpace(inv.modelWant)
	if pos := strings.TrimSpace(chatArgAt(inv, 1)); pos != "" {
		if want != "" && want != pos {
			return chatReportErr(inv, stderr, "usage", "model_arg_conflict",
				fmt.Sprintf("新模型名给了两个不同的值：位置参数 %q · `--model` %q（二选一）", pos, want),
				exitCodeOf("usage"))
		}
		want = pos
	}
	// 位置参数第 2 格：今天被 posarity 闸拦在前面（上限 1），保留这段是为了「登记表放开即生效」，
	// 且它先把「与 `--model` 打架」判在动手之前（✗ 静默取一个）。
	c := newClient()
	// ★ 会话不存在 = **8**（`blocked`），不是用法错 2（硬约束：三态 0/1/8 —— 2 只留给缺 `--yes`/用法错）。
	se, rc := chatReadSessionNF(inv, c, sid, stderr, exitCodeOf("blocked"))
	if rc != exitOK {
		return rc
	}
	cur := cell(se["model"])
	machine := strings.TrimSpace(cell(se["machine"]))
	route := chatModelRouteOf(c, machine, cur)
	row := map[string]string{
		"session_id":        sid,
		"model":             cur,
		"machine":           machine,
		"updated_at":        chatModelTimeCell(se["last_activity_at"]),
		"updated_at_source": "last_activity_at",
		"routable":          strconv.FormatBool(route.Routable),
		"routable_reason":   route.Reason,
		"route_hosts":       strings.Join(route.Hosts, ","),
		"resident":          strconv.FormatBool(route.Resident),
		"previous_model":    cur,
		"changed":           "false",
	}
	// 不给新名 ⇒ 只读（一个写请求都不发）。同值 ⇒ 也不写（状态幂等）。
	if want != "" && want != cur {
		// ★ 写前名字校验（零请求）：服务端这一版不拒未知模型名，壳侧必须自己把住 —— 见
		//   `chatModelValidate` 的实测记录。表读不到 ⇒ 8；名字不在表里 ⇒ 1 + suggestion。
		canon, known, verr := chatModelValidate(want)
		if verr != nil {
			return chatReportErr(inv, stderr, "blocked", "fleet_unreadable",
				fmt.Sprintf("写前名字校验要读路由表 %s，读不到（%v）⇒ 不敢写（会话记录未改 · 退码 8）",
					chatModelFleetPath(), verr), exitCodeOf("blocked"))
		}
		if canon == "" {
			msg := fmt.Sprintf("模型名 %q 不在路由表（models: ∪ aliases: 共 %d 个名字）", want, len(known))
			if sug := chatModelSuggestion(want, known); sug != "" {
				msg += fmt.Sprintf("；suggestion：改成 %q", sug)
			} else {
				msg += "；suggestion：（没有足够接近的名字 —— 看 `zerg model ls` 的完整清单）"
			}
			msg += " ⇒ 会话记录**未改**"
			return chatReportErr(inv, stderr, "failed", "unknown_model", msg, exitCodeOf("failed"))
		}
		want = canon
		// 写面确认闸：`--yes` 缺 ⇒ 2，且在**发写请求之前**就退（后端一字不动）。
		if !inv.yes {
			return chatReportErr(inv, stderr, "usage", "confirm_required",
				fmt.Sprintf("改会话 %s 的模型会落库（当前 %q → %q）：确认请加 `--yes`（缺 --yes 一律不写 · 退码 2）", sid, cur, want),
				exitCodeOf("usage"))
		}
		body, _ := json.Marshal(map[string]any{"model": want})
		code, respBody, err := sendJSON(c, http.MethodPost, "/api/chat/sessions/"+sid+"/model", string(body))
		if err != nil {
			var he *httpError
			if !asHTTP(err, &he) {
				return chatReportErr(inv, stderr, "unreachable", "dial_failed",
					fmt.Sprintf("打不到主控 %s/api/chat/sessions/%s/model（endpoint 来源: %s）：%v", c.base, sid, baseFromBuiltin, err),
					exitCodeOf("unreachable"))
			}
			code, respBody = he.status, he.body
		}
		switch {
		case code >= 200 && code < 300:
			// 成功：下面**必须**回读确认（服务端 200 不等于落库 —— 与其它写面同口径）。
		case code == http.StatusNotFound:
			return chatReportErr(inv, stderr, "blocked", "session_not_found",
				fmt.Sprintf("会话不存在：%s（服务端 404 · 退码 8）", sid), exitCodeOf("blocked"))
		case code == http.StatusBadRequest:
			// 兜底（服务端将来若加校验）：读 400 体的 suggestion 原样带出。今天这一版
			// 服务端**不校验**，正常路径在上面的 `chatModelValidate` 就退 1 了，到不了这里。
			var e struct {
				Error      string `json:"error"`
				Suggestion string `json:"suggestion"`
				Known      int    `json:"known_models"`
				Source     string `json:"models_source"`
			}
			_ = json.Unmarshal([]byte(respBody), &e)
			msg := fmt.Sprintf("模型名 %q 不合法，服务端拒写（HTTP 400）", want)
			if e.Error != "" {
				msg += "：" + e.Error
			}
			if e.Suggestion != "" {
				msg += fmt.Sprintf("；suggestion：改成 %q", e.Suggestion)
			} else {
				msg += "；suggestion：（服务端没给近似名 —— 看 `zerg model ls` 的完整清单）"
			}
			if e.Known > 0 {
				msg += fmt.Sprintf("（权威集合 %d 个名字 · 来源 %s）", e.Known, e.Source)
			}
			msg += " ⇒ 会话记录**未改**"
			return chatReportErr(inv, stderr, "failed", "unknown_model", msg, exitCodeOf("failed"))
		default:
			kind, detail, rc2 := chatErrToCode(code)
			return chatReportErr(inv, stderr, kind, detail,
				fmt.Sprintf("主控 POST /api/chat/sessions/%s/model 返回 http_%d · 原样响应: %s",
					sid, code, firstLine(strings.TrimSpace(respBody))), rc2)
		}
		// 写后回读：**盘上会话记录**已变才算成功（✗ 拿 200 当成功）。
		se2, rc := chatReadSessionNF(inv, c, sid, stderr, exitCodeOf("blocked"))
		if rc != exitOK {
			return rc
		}
		got := cell(se2["model"])
		if got != want {
			return chatWriteNotEffective(inv, stderr, "`chat model`（POST /model）", sid, want, got)
		}
		row["previous_model"] = cur
		row["model"] = got
		row["changed"] = "true"
		row["machine"] = strings.TrimSpace(cell(se2["machine"]))
		row["updated_at"] = chatModelTimeCell(se2["last_activity_at"])
		r2 := chatModelRouteOf(c, row["machine"], got)
		row["routable"] = strconv.FormatBool(r2.Routable)
		row["routable_reason"] = r2.Reason
		row["route_hosts"] = strings.Join(r2.Hosts, ",")
		row["resident"] = strconv.FormatBool(r2.Resident)
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	// 人面：缺口要的就是这四行（model · machine · updated_at · 是否可路由）。
	fmt.Fprintf(stdout, "model: %s\n", orDash(row["model"]))
	fmt.Fprintf(stdout, "machine: %s\n", chatModelMachineCell(row["machine"]))
	fmt.Fprintf(stdout, "updated_at: %s\n", orDash(row["updated_at"]))
	fmt.Fprintf(stdout, "routable: %s — %s\n", row["routable"], row["routable_reason"])
	switch {
	case row["changed"] == "true":
		fmt.Fprintf(stderr, "%s: 会话 %s 的模型已切：%s → %s（读回确认）\n",
			progName, sid, orDash(row["previous_model"]), orDash(row["model"]))
	case want != "":
		fmt.Fprintf(stderr, "%s: 会话 %s 的模型本来就是 %s（同值不写 · changed=false）\n",
			progName, sid, orDash(row["model"]))
	default:
		// ★ 写入口只有 `--model`：位置参数上限 1（`posarity.go` 的 decl），第二枚位置参数
		//   会被闸当「多余位置参数」退 2 —— 所以这句提示不许教用户写 `<新模型名>`（修前教错了）。
		fmt.Fprintf(stderr, "%s: 会话 %s 当前模型 = %s（要切：`chat model %s --model <新模型名> --yes`）\n",
			progName, sid, orDash(row["model"]), sid)
	}
	return exitOK
}

// ---- `chat regenerate` --------------------------------------------------------------

// chatRegenerateFields —— `--json` 可取字段（逐字取服务端 `Regenerate` 回执的四键）。
// ★ `content` = **末条用户消息**的正文（服务端交回来供客户端重跑的那一份），✗ 不是助手回答。
var chatRegenerateFields = []string{"session_id", "user_message_id", "content", "truncated"}

func cmdChatRegenerate(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if inv.jsonGiven {
		// 字段名非法在**动手之前**判掉（零副作用 —— 与 `chat send` 同口径 · GAP-20261020-01）。
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	c := newClient()
	var resp jsonObj
	if rc := chatCall(inv, c, http.MethodPost, "/api/chat/sessions/"+sid+"/regenerate", "{}", &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{
		"session_id":      sid,
		"user_message_id": cell(resp["user_message_id"]),
		"content":         cell(resp["content"]),
		"truncated":       cell(resp["truncated"]),
	}
	if row["user_message_id"] == "" {
		return chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控 regenerate 的响应里没有 user_message_id ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	// ★ 端点语义逐字照服务端：**它只回卷（软删其后消息）并把末条用户消息交回来，自己不重跑**
	//   （`chat_handlers.go` 的 `Regenerate` 注释原话「返回 (user_message_id, content) 供客户端重跑」）。
	//   ⇒ 本壳**不替用户打第二轮**（一次命令里藏两个写请求，脚本侧无法预见），只把**下一条命令**
	//   逐字印出来（人面那一行）—— 重跑 = 再一条 `chat send`，两件事各自可判成败。
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	fmt.Fprintf(stderr, "%s: 会话 %s 已回卷到用户消息 %s（软删其后 %s 条）—— 端点**不重跑**；要重跑就接着 `chat send --session %s`\n",
		progName, sid, row["user_message_id"], orDash(row["truncated"]), sid)
	return exitOK
}

// ---- `chat rename` ------------------------------------------------------------------

// chatRenameFields —— `--json` 可取字段（`title` = 读回的**真值**，不是本壳的入参）。
var chatRenameFields = []string{"session_id", "title", "previous_title", "changed"}

func cmdChatRename(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	title := strings.TrimSpace(inv.flagVal("--title"))
	if title == "" {
		return chatReportErr(inv, stderr, "usage", "missing_title",
			"`zerg chat rename` 要 `--title <新标题>`（空标题服务端照样收 ⇒ 本壳在**动手之前**拦住 · 零副作用）",
			exitCodeOf("usage"))
	}
	c := newClient()
	// ★ 先读一次拿 **原** 标题（`POST /title` 只回 `{"ok":true}` ⇒ 原值写后取不回来）。
	before, rc := chatReadSession(inv, c, sid, stderr)
	if rc != exitOK {
		return rc
	}
	prev := strings.TrimSpace(cell(before["title"]))
	body, _ := json.Marshal(map[string]any{"title": title})
	var resp jsonObj
	if rc := chatCall(inv, c, http.MethodPost, "/api/chat/sessions/"+sid+"/title", string(body), &resp, stderr); rc != exitOK {
		return rc
	}
	se, rc := chatReadSession(inv, c, sid, stderr)
	if rc != exitOK {
		return rc
	}
	got := strings.TrimSpace(cell(se["title"]))
	row := map[string]string{"session_id": sid, "title": got, "previous_title": prev, "changed": "false"}
	if got != title {
		return chatWriteNotEffective(inv, stderr, "`chat rename`（POST /title）", sid, title, got)
	}
	row["changed"] = "true"
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", got)
	fmt.Fprintf(stderr, "%s: 会话 %s 的标题已改为 %q（读回确认）\n", progName, sid, got)
	return exitOK
}

// ---- `chat pin` / `chat archive`（两枚同形 ⇒ 一处实现 · ✗ 不抄第二份）------------------

// chatPinFields / chatArchiveFields —— `--json` 可取字段（值 = 读回的**真值**）。
var chatPinFields = []string{"session_id", "pinned"}
var chatArchiveFields = []string{"session_id", "archived"}

// chatSetToggle —— `pin` / `archive` 共用的一处实现（差异只在「端点尾 / 载荷键 / 字段名 / 人面词」）。
//
// `--off` ⇒ 置 false（`--on` 是名字表里的**另一枚**布尔、本族不用：默认即「置真」，✗ 不发明三态）。
func chatSetToggle(inv *invocation, stdout, stderr io.Writer, label, onWord, offWord, tail, bodyKey, field string, fields []string) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	on := !inv.hasFlag("--off")
	c := newClient()
	body, _ := json.Marshal(map[string]any{bodyKey: on})
	var resp jsonObj
	if rc := chatCall(inv, c, http.MethodPost, "/api/chat/sessions/"+sid+tail, string(body), &resp, stderr); rc != exitOK {
		return rc
	}
	se, rc := chatReadSession(inv, c, sid, stderr)
	if rc != exitOK {
		return rc
	}
	got := chatTruthy(cell(se[field]))
	if got != on {
		return chatWriteNotEffective(inv, stderr, fmt.Sprintf("`chat %s`（POST /%s）", label, tail[1:]),
			sid, strconv.FormatBool(on), strconv.FormatBool(got))
	}
	row := map[string]string{"session_id": sid, field: strconv.FormatBool(got)}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	word := onWord
	if !got {
		word = offWord
	}
	fmt.Fprintf(stderr, "%s: 会话 %s %s（读回确认 %s=%t）\n", progName, sid, word, field, got)
	return exitOK
}

func cmdChatPin(inv *invocation, stdout, stderr io.Writer) int {
	return chatSetToggle(inv, stdout, stderr, "pin", "已固定", "已取消固定", "/pinned", "pinned", "pinned", chatPinFields)
}

func cmdChatArchive(inv *invocation, stdout, stderr io.Writer) int {
	return chatSetToggle(inv, stdout, stderr, "archive", "已归档 —— `chat ls` 默认不再列出", "已取消归档", "/archive", "archived", "archived", chatArchiveFields)
}

// ---- `chat search` ------------------------------------------------------------------

// chatSearchFields —— `--json` 可取字段（逐字取服务端 `SearchResult` 的 JSON 键）。
var chatSearchFields = []string{"session_id", "message_id", "role", "content", "session_title", "timestamp"}

func cmdChatSearch(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	q := strings.TrimSpace(strings.Join(inv.args, " "))
	if q == "" {
		return chatReportErr(inv, stderr, "usage", "missing_query",
			"`zerg chat search <关键字>` 缺关键字（服务端空 `q` 恒回零条 —— 本壳在**动手之前**拦住，✗ 不静默给「零命中」）",
			exitCodeOf("usage"))
	}
	// ★ 上限的两层（照实说，✗ 不假装 `--limit` 是服务端参数）：服务端 `Search` 现读写死
	//   `SearchMessages(q, 50)`（`chat_handlers.go`）⇒ 50 是**硬顶**；`--limit` 只能**本地**截尾。
	limit := chatListLimitDefault
	if inv.hasFlag("--limit") {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if err != nil || n <= 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--limit %s` 不是正整数", inv.flagVal("--limit")), exitCodeOf("usage"))
		}
		limit = n
	}
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodGet, "/api/chat/search?q="+url.QueryEscape(q), "", &resp, stderr); rc != exitOK {
		return rc
	}
	rows := []map[string]string{}
	for _, it := range asList(resp["results"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		rows = append(rows, map[string]string{
			"session_id":    cell(o["session_id"]),
			"message_id":    cell(o["message_id"]),
			"role":          cell(o["role"]),
			"content":       cell(o["content"]),
			"session_title": cell(o["session_title"]),
			"timestamp":     chatTimeCell(o["timestamp"]),
		})
	}
	// 列表类机器面：`meta.total` = **截尾前**条数（与 `chat ls` 同口径）。
	inv.metaAddJSON("total", strconv.Itoa(len(rows)))
	if len(rows) > limit {
		rows = rows[:limit]
	}
	fmt.Fprintf(stderr, "%s: 命中 %d 条（服务端硬顶 50 · 本地 `--limit %d` · 归档会话默认不搜 —— 服务端 `SearchMessages` 口径）\n",
		progName, len(rows), limit)
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["session_id"], r["message_id"], r["role"], chatClip(r["content"], 60), r["session_title"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"session_id", "message_id", "role", "content", "session_title"}, table)
	return exitOK
}

// chatClip —— 人面表格里的一格截断（按**字符**不按字节 —— 中文不许被切半个）。
// ✗ 不用于机器面：`--json` 出的永远是全文（截断只发生在给人看的表格里）。
func chatClip(s string, n int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---- `chat compact`（【压缩·15】手动压缩：先算后写 · 只动发送面）-------------------------

// chatCompactFields —— `--json` 可取字段（前台读数与后台计划件同一批键）。
var chatCompactFields = []string{
	"session_id", "dry_run", "compacted", "messages_before", "messages_after",
	"tokens_before", "tokens_after", "tokens_freed", "reason",
	"tail_tokens", "src_count", "kept_count", "layout_tail",
	"readback_id", "readback_sha256", "readback_unchanged",
}

// cmdChatCompact —— 手动压一个会话。
//
// 三档（与契约同形）：
//   - `--dry-run`：只出计划件（原 N 条 / 预计压到 M 条 / 释放 ≈ T tokens），**零写**；
//   - `--yes`：真压 —— 服务端只经**既有单一入口** `MaybeCompact`，写的是发送面视图
//     （`pruned_content`）+ 软归档标记 + 摘要行，库内 `content` 一字不动；
//   - 两枚都不给：标准写闸 `writeGuardYes` ⇒ **2**（fail-closed，✗ 不拿「啥都没说」当默许真写）。
//
// 退码：压成功 0 · 无需压缩 0 · 会话不存在 8 · 缺 `--yes` 2 · 抽检发现原文被改 8。
func cmdChatCompact(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	apply := inv.yes && !inv.dryRun

	c := newClientWithTimeout(30 * time.Minute)
	// 会话不存在 = 8（blocked）：写面命令 ✗ 不许把「压根没这个会话」读成「无需压缩」的假绿。
	se, rc := chatReadSessionNF(inv, c, sid, stderr, exitCodeOf("blocked"))
	if rc != exitOK {
		return rc
	}
	var resp jsonObj
	if apply {
		if rc := chatCallNF(inv, c, http.MethodPost, "/api/chat/sessions/"+sid+"/compact", `{"dry_run":false}`, &resp, stderr, exitCodeOf("blocked")); rc != exitOK {
			return rc
		}
	}
	plan := asObj(resp["plan"])
	if !apply {
		// ★ 干跑走**只读两枚既有端点**（GET 会话 ＋ GET 消息）＋ 与真写面同一个 `chat.PlanCompact`：
		//   老主控（还没 `/compact` 端点）也能出计划件，且本方一个字节都不写 —— 这正是「先算后写」。
		var mresp jsonObj
		if rc := chatCallNF(inv, c, http.MethodGet, "/api/chat/sessions/"+sid+"/messages", "", &mresp, stderr, exitCodeOf("blocked")); rc != exitOK {
			return rc
		}
		plan = chatPlanObj(chat.PlanCompact(chatActiveMsgs(mresp["messages"]), cell(se["model"]), "", ""))
	}
	if plan == nil {
		return chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控压缩响应里没有 plan 对象 ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}

	row := map[string]string{
		"session_id":      sid,
		"dry_run":         "false",
		"compacted":       cell(resp["compacted"]),
		"messages_before": cell(plan["messages_before"]),
		"messages_after":  cell(plan["messages_after"]),
		"tokens_before":   cell(plan["tokens_before"]),
		"tokens_after":    cell(plan["tokens_after"]),
		"tokens_freed":    cell(plan["tokens_freed"]),
		"reason":          cell(plan["reason"]),
		"tail_tokens":     cell(plan["tail_tokens"]),
		"src_count":       cell(plan["src_count"]),
		"kept_count":      cell(plan["kept_count"]),
		"layout_tail":     cell(plan["layout_tail"]),
	}
	if !apply {
		row["dry_run"] = "true"
	}
	if rb := asObj(resp["readback"]); rb != nil {
		row["readback_id"] = cell(rb["message_id"])
		row["readback_sha256"] = cell(rb["sha256"])
		row["readback_unchanged"] = cell(rb["unchanged"])
	}

	// ★ 失败照实带走（服务端 MaybeCompact 的 error 原样回显），✗ 不把半截压缩报成 0。
	if e := cell(resp["error"]); e != "" {
		if inv.jsonGiven {
			_ = selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		return chatReportErr(inv, stderr, "blocked", "compact_failed",
			"主控报压缩失败（发送面可能只改了一半）："+e, exitCodeOf("blocked"))
	}
	// ★ 抽检不符 = 存储面被动过 ⇒ 当场报 8（这是本命令唯一不能静默的错）。
	if row["readback_unchanged"] == "false" {
		if inv.jsonGiven {
			_ = selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		return chatReportErr(inv, stderr, "blocked", "storage_mutated",
			"压缩后回读 #"+row["readback_id"]+" 的原文 sha256 与压前不符 ⇒ 存储面被改（退码 8）",
			exitCodeOf("blocked"))
	}

	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	if !apply {
		if row["messages_before"] == row["messages_after"] {
			fmt.Fprintf(stdout, "原 %s 条 / 无需压缩（%s）\n", orDash(row["messages_before"]), orDash(row["reason"]))
			return exitOK
		}
		fmt.Fprintf(stdout, "原 %s 条 / 预计压到 %s 条 / 释放 ≈ %s tokens\n",
			orDash(row["messages_before"]), orDash(row["messages_after"]), orDash(row["tokens_freed"]))
		fmt.Fprintf(stderr, "%s: 干跑（零副作用）—— 要真压：%s chat compact --session %s --yes\n",
			progName, progName, sid)
		return exitOK
	}
	if row["compacted"] != "true" {
		fmt.Fprintf(stdout, "原 %s 条 / 无需压缩（%s）\n", orDash(row["messages_before"]), orDash(row["reason"]))
		return exitOK
	}
	fmt.Fprintf(stdout, "原 %s 条 / 现 %s 条 / 释放 ≈ %s tokens\n",
		orDash(row["messages_before"]), orDash(row["messages_after"]), orDash(row["tokens_freed"]))
	fmt.Fprintf(stderr, "%s: 发送面已缩短 · 库内原文逐字节未动（抽检 #%s sha256=%s 未变）\n",
		progName, orDash(row["readback_id"]), orDash(row["readback_sha256"]))
	return exitOK
}

// chatActiveMsgs — `GET /messages` 的列表 → 压缩计划面的入参（只留 active，与库内 `active=1` 同口径）。
func chatActiveMsgs(v any) []*chat.Message {
	list := asList(v)
	out := make([]*chat.Message, 0, len(list))
	for _, it := range list {
		m := asObj(it)
		if m == nil {
			continue
		}
		active := true
		switch t := m["active"].(type) {
		case bool:
			active = t
		case float64:
			active = t != 0
		}
		if !active {
			continue
		}
		var id int64
		if f, ok := numOf(m["id"]); ok {
			id = int64(f)
		}
		var tok int
		if f, ok := numOf(m["token_count"]); ok {
			tok = int(f)
		}
		out = append(out, &chat.Message{
			ID: id, Role: cell(m["role"]), Content: cell(m["content"]),
			Pruned: cell(m["pruned_content"]), Reasoning: cell(m["reasoning"]),
			TokenCount: tok, Active: true,
		})
	}
	return out
}

// chatPlanObj — `chat.CompactPlan` → `jsonObj`（人面/机器面读同一批键）。
func chatPlanObj(p chat.CompactPlan) jsonObj {
	b, _ := json.Marshal(p)
	var v jsonObj
	_ = json.Unmarshal(b, &v)
	return v
}

// ---- `chat compact-reset` -----------------------------------------------------------

// chatCompactResetFields —— `--json` 可取字段（逐字取服务端回执键）。
var chatCompactResetFields = []string{"session_id", "in_cooldown", "disabled", "until", "streak"}

func cmdChatCompactReset(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	// ★ 先证明会话存在（GET 404 ⇒ 2）。理由：服务端 `ChatCompactResetHandler` 只清**进程内**
	//   的压缩状态表（`chat.ResetCompactState(id)`）⇒ 它对**不存在的 id 也回 ok**（现读实测：
	//   随便一个形状合法的假 id 都 rc=0）。不先读一次，本命令就会把「压根没有这个会话」读成
	//   「已重置」= 假绿；同族另外七条都靠端点的 404 收口，这一条只能自己补一次存在性证明。
	c := newClient()
	if _, rc := chatReadSession(inv, c, sid, stderr); rc != exitOK {
		return rc
	}
	var resp jsonObj
	if rc := chatCall(inv, c, http.MethodPost, "/api/chat/sessions/"+sid+"/compact-reset", "{}", &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{
		"session_id":  sid,
		"in_cooldown": cell(resp["in_cooldown"]),
		"disabled":    cell(resp["disabled"]),
		"until":       cell(resp["until"]),
		"streak":      cell(resp["streak"]),
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", sid)
	fmt.Fprintf(stderr, "%s: 会话 %s 的压缩冷却/硬熔断已重置（in_cooldown=%s · disabled=%s · streak=%s）—— 下一次超阈值即重试\n",
		progName, sid, orDash(row["in_cooldown"]), orDash(row["disabled"]), orDash(row["streak"]))
	return exitOK
}

// ---- `chat compact-log` -------------------------------------------------------------

// chatCompactLogFields —— `--json` 可取字段（逐字取快照行键；`compact_id` = 快照行自身 id，
// 与消息 id 分开命名，避免和第二列混淆）。
var chatCompactLogFields = []string{
	"session_id", "compact_id", "at", "trigger_reason", "pre_fingerprint", "pre_message_count",
	"dropped_ids", "dropped_count", "kept_tail_from_id", "summary_row_id", "tokens_used", "tokens_avail",
}

// chatCompactLogJoinIDs —— 快照的 `dropped_ids`（服务端给数组）→ 一格逗号串。
// ✗ 用 `cell()`：它对数组用 `;` 连接（那是别的命令的口径），这里要的是可粘贴回 SQL 的 `IN (…)` 形态。
func chatCompactLogJoinIDs(v any) string {
	ids := asList(v)
	parts := make([]string, 0, len(ids))
	for _, x := range ids {
		parts = append(parts, cell(x))
	}
	return strings.Join(parts, ",")
}

// cmdChatCompactLog —— `zerg chat compact-log [<id>]`：**只读**查看压缩边界快照（三态）：
//
//	① 会话不存在            ⇒ rc=8（`chatCallNF` 把 404 落到 blocked 档 · 与 `chat model` 同口径）
//	② 会话在、快照 0 行      ⇒ rc=0 ＋ 空表 ＋ stderr 一句提示（**不是错误**）
//	③ 会话在、快照 N 行      ⇒ rc=0 ＋ 按时间序（服务端 `ORDER BY at, id`）逐行
//
// ★ 只读：本命令只打 GET，不写库、不改压缩状态、不触发送面。
//
// 第二模 `inventory`（压缩·07）见下：摘要脱敏的**只读**存量盘点。

// cmdChatCompactInventory —— `zerg chat compact-log inventory`：摘要脱敏的**只读**存量盘点（压缩·07）。
//
// 为什么挂在 compact-log 下而不是新开一条命令：这是压缩的**审计面**，读数同族；新命令要动
// 命令表 / 冻结计数 / cli-matrix / 文档四处，收益不抵风险（一处口径换来四处一致性风险是坏交易）。
//
// 命令面契约（与 HTTP 面同一份，逐条钉在 `chat_compact_log_handler.go`）：
//
//	· 只出计数（scanned / sessions / hit_rows / clean_rows / total + 逐类），**不出原文**；
//	· 只读（服务端只有一个 SELECT），存量摘要**不回写** —— 这是硬约束，不是懒。
func cmdChatCompactInventory(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	var resp jsonObj
	// 占位 id `-`：盘点不针对某个会话；服务端在查会话**之前**就分流（见 handler 首段），
	// 故这个 id 只用于拼出合法路径，不会被当会话查。
	if rc := chatCallNF(inv, newClient(), http.MethodGet,
		"/api/chat/sessions/-/compact-log?redact-inventory=1", "", &resp, stderr, exitCodeOf("blocked")); rc != exitOK {
		return rc
	}
	hits := asObj(resp["hits"])
	rows := make([]map[string]string, 0, len(redact.SummaryKindOrder))
	for _, k := range redact.SummaryKindOrder {
		n := "0"
		if hits != nil {
			if v := cell(hits[k]); v != "" {
				n = v
			}
		}
		rows = append(rows, map[string]string{"kind": k, "count": n})
	}
	inv.metaAddJSON("scanned", cell(resp["scanned"]))
	inv.metaAddJSON("sessions", cell(resp["sessions"]))
	inv.metaAddJSON("hit_rows", cell(resp["hit_rows"]))
	inv.metaAddJSON("clean_rows", cell(resp["clean_rows"]))
	inv.metaAddJSON("total", cell(resp["total"]))
	if inv.jsonGiven {
		// 机器面：`items`（逐类）+ `meta`（读数），与列表命令同形。
		// ✗ 不走 `selectJSONList`：它按**命令级字段表**校验，而本模的字段是 kind/count
		// （与快照的 12 列不是一套）。在这里自渲染 = 不把两套字段硬塞进同一张表。
		items := make([]map[string]string, 0, len(rows))
		for _, r := range rows {
			o := make(map[string]string, len(inv.fields))
			for _, f := range inv.fields {
				o[f] = r[f] // 未登记的字段 ⇒ 空串（与 `cell()` 的缺值口径一致）
			}
			items = append(items, o)
		}
		payload := map[string]any{
			"items": items,
			"meta": map[string]string{
				"count":      strconv.Itoa(len(items)),
				"scanned":    chatCellOr(resp["scanned"]),
				"sessions":   chatCellOr(resp["sessions"]),
				"hit_rows":   chatCellOr(resp["hit_rows"]),
				"clean_rows": chatCellOr(resp["clean_rows"]),
				"total":      chatCellOr(resp["total"]),
			},
		}
		b, err := json.Marshal(payload)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 盘点结果序列化失败: %v\n", progName, err)
			return exitCodeOf("internal")
		}
		fmt.Fprintln(stdout, string(b))
		return exitOK
	}
	fmt.Fprintf(stdout, "摘要脱敏盘点（只读 · 存量不回写）\n")
	fmt.Fprintf(stdout, "  扫描摘要行 %s · 覆盖会话 %s · 命中行 %s · 干净行 %s\n",
		chatCellOr(resp["scanned"]), chatCellOr(resp["sessions"]),
		chatCellOr(resp["hit_rows"]), chatCellOr(resp["clean_rows"]))
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["kind"], r["count"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"kind", "count"}, table)
	fmt.Fprintf(stdout, "  合计 %s 处\n", chatCellOr(resp["total"]))
	return exitOK
}

// chatCellOr —— 缺字段渲染成 `0` 而不是空串（盘点表里「0 处」是有意义的读数，空白不是）。
func chatCellOr(v any) string {
	if s := cell(v); s != "" {
		return s
	}
	return "0"
}

// cmdChatCompactLog —— 压缩边界快照的读取面（三态见上）；`inventory` 走第二模。
func cmdChatCompactLog(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	// 第二模：`inventory` 是**保留位置参数**（✗ 不是会话 id）—— 在解析会话之前分流。
	if chatArgAt(inv, 0) == "inventory" {
		return cmdChatCompactInventory(inv, stdout, stderr)
	}
	sid, rc := chatSessionFromInv(inv, stderr, chatArgAt(inv, 0))
	if rc != exitOK {
		return rc
	}
	var resp jsonObj
	if rc := chatCallNF(inv, newClient(), http.MethodGet,
		"/api/chat/sessions/"+sid+"/compact-log", "", &resp, stderr, exitCodeOf("blocked")); rc != exitOK {
		return rc
	}
	items := asList(resp["items"])
	rows := make([]map[string]string, 0, len(items))
	for _, it := range items {
		o := asObj(it)
		if o == nil {
			continue // 形状不对的条目**跳过**而不是编一行（服务端契约由 api 侧用例钉）
		}
		rows = append(rows, map[string]string{
			"session_id":        cell(o["session_id"]),
			"compact_id":        cell(o["id"]),
			"at":                cell(o["at"]),
			"trigger_reason":    cell(o["trigger_reason"]),
			"pre_fingerprint":   cell(o["pre_fingerprint"]),
			"pre_message_count": cell(o["pre_message_count"]),
			"dropped_ids":       chatCompactLogJoinIDs(o["dropped_ids"]),
			"dropped_count":     cell(o["dropped_count"]),
			"kept_tail_from_id": cell(o["kept_tail_from_id"]),
			"summary_row_id":    cell(o["summary_row_id"]),
			"tokens_used":       cell(o["tokens_used"]),
			"tokens_avail":      cell(o["tokens_avail"]),
		})
	}
	inv.metaAddJSON("total", strconv.Itoa(len(rows)))
	if inv.jsonGiven {
		// ★ 0 行也走同一个出口（`items:[]` + `meta.count:0`）——「没压过」与「读不到」在机器面上必须可分：
		//   读不到会先被 chatCallNF 拦成 rc=8，走不到这里。
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 会话 %s 还没有压缩边界快照（0 行 —— 没压过，或压缩未成功落盘）\n", progName, sid)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{
			chatTimeCell(r["at"]),
			r["compact_id"],
			r["trigger_reason"],
			r["dropped_count"],
			r["kept_tail_from_id"],
			r["summary_row_id"],
			r["tokens_used"],
			r["tokens_avail"],
			chatClip(r["pre_fingerprint"], 16),
		})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"at", "snapshot", "trigger", "dropped", "tail_from", "summary_row", "used", "avail", "fingerprint"}, table)
	return exitOK
}

// ---- `chat edit` --------------------------------------------------------------------

// chatEditFields —— `--json` 可取字段（`message_id` 是服务端回执里的 `id`，逐字对齐 `chat show` 的列名）。
var chatEditFields = []string{"message_id", "session_id", "content", "truncated", "edited"}

func cmdChatEdit(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	midRaw := chatArgAt(inv, 0)
	if midRaw == "" {
		return chatReportErr(inv, stderr, "usage", "missing_id",
			"`zerg chat edit <mid> --text <新内容>` 缺消息 id（**数字** id · 见 `chat show`）", exitCodeOf("usage"))
	}
	mid, err := strconv.ParseInt(midRaw, 10, 64)
	if err != nil || mid <= 0 {
		return chatReportErr(inv, stderr, "usage", "bad_message_id",
			fmt.Sprintf("消息 id %q 不是正整数（服务端 `EditMessage` 按 `strconv.ParseInt` 收 ⇒ 非数字一律 400）", midRaw),
			exitCodeOf("usage"))
	}
	text := strings.TrimSpace(inv.flagVal("--text"))
	if text == "" {
		return chatReportErr(inv, stderr, "usage", "missing_text",
			"`zerg chat edit` 要 `--text <新内容>`（服务端拒空正文 ⇒ 本壳在**动手之前**拦住 · 零副作用）",
			exitCodeOf("usage"))
	}
	// ★ `truncate` 本版**恒 false**：服务端支持「编辑即截断其后消息」，但那一档是**第二件写事**
	//   （软删后续），且 `--truncate` 这枚布尔旗标**不在解析面名字表**里（要改 `main.go`）。
	//   ⇒ 本版只做「原地改正文」，把截断留给 `chat regenerate`（它天生就是这一步）。
	body, _ := json.Marshal(map[string]any{"content": text, "truncate": false})
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodPatch, "/api/chat/messages/"+strconv.FormatInt(mid, 10), string(body), &resp, stderr); rc != exitOK {
		return rc
	}
	row := map[string]string{
		"message_id": cell(resp["id"]),
		"session_id": cell(resp["session_id"]),
		"content":    cell(resp["content"]),
		"truncated":  cell(resp["truncated"]),
		"edited":     cell(resp["edited"]),
	}
	if row["message_id"] == "" || row["session_id"] == "" {
		return chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控 edit 的响应里没有 id/session_id ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	// 服务端把 trim 过的正文**原样回显**（现读实据：`"content": strings.TrimSpace(req.Content)`）
	// ⇒ 回显即真值，无需第二次 GET；但仍**逐字比对**（✗ 不因为「回来了」就当「对上了」）。
	if strings.TrimSpace(row["content"]) != text {
		return chatWriteNotEffective(inv, stderr, "`chat edit`（PATCH /messages/{mid}）", row["session_id"], text, row["content"])
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", row["message_id"])
	fmt.Fprintf(stderr, "%s: 消息 %s（会话 %s）的正文已改 · %d 字 · 服务端 FTS 已同步（其后消息**未**截断）\n",
		progName, row["message_id"], row["session_id"], len([]rune(text)))
	return exitOK
}

// ---- 会话别名（`chat alias set|ls|rm` · 2026-10-17 本枚）-----------------------------------
//
// ★ 它解决的**两个真痛点**（不是在命令树上多加一层 `--session`）：
//
//	① **长期对话**：人记不住 `chat_20261017_010203_ab12cd` 那串 id ⇒ 名字即入口（`--as 清缺口`）；
//	② **多任务对话**：一个任务一条线、互不串 ⇒ 同一张表天然分线，`chat ask --as <名>` 各自续各自的。
//
// 存储：`<状态目录>/chat-aliases.json`（缺省 `~/.zerg/state/chat-aliases.json`），形状 = 一张平表
// `{"清缺口":"chat_2026…","审查门64":"chat_2026…"}` —— ★ 名字 → **完整**会话 id，只此一处真源。
//
// ★★ 并发安全（本件唯一的硬约束，✗ 不许省）：别名文件是**共件** —— 两条任务线同时新建会话时会
// 一起写它。未加锁的「读 → 改 → 写」在并发下必坏：后写者拿着**旧快照**整份覆盖 ⇒ 另一条线的别名
// 凭空消失（last wins），并发高峰还可能写出半截 JSON（后读者解析失败 ⇒ 两条线全断）。故：
//
//	· **写永远独占锁**：`os.OpenFile(O_CREATE|O_RDWR)` ＋ `syscall.Flock(LOCK_EX)`（同 `judge_lock.go`
//	  的取锁原语），且「读 → 改 → 写」**整段**在同一把锁里完成（✗ 不是只锁最后那次 write）；
//	· **读用共享锁**（`LOCK_SH`）—— 读也不许裸读，否则可能读到写者 `rename` 之前/之后的两态；
//	· 落盘走 `tmp ＋ rename`（同一目录 ⇒ 原子替换，读者永远看到完整的一份）。
//
// 退码：0 成功 · 2 用法错（别名形状不合法 / 缺 `--session` / `rm` 的名字不在表里）·
// 8 不给结论（别名件读不到 / 解析不了 / 写不进 —— 「读不到真源」一律 8，✗ 不假绿）。

// chatAliasPath —— 别名表落点（状态目录真源 = `statepath.File` · ✗ 不写死 `~/.zerg`）。
func chatAliasPath() string { return statepath.File(chatAliasFileName) }

// chatAliasClean —— 别名形状闸（**一处判据**：set / rm / ask 三处同源）。
// 只收「非空 · ≤64 个字符 · 不含空白与控制字符」—— 空名会让 `alias ls` 出一行无名条目，
// 带空白的名字在 `--as <名>` 上必然被 shell 拆开（静默拆成两个参数 ⇒ 用户看到的是「名字不存在」）。
func chatAliasClean(raw string) (string, bool) {
	n := strings.TrimSpace(raw)
	if n == "" || n == "-" || len([]rune(n)) > chatAliasNameMaxRunes {
		return "", false
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '\u3000' {
			return "", false
		}
	}
	return n, true
}

// chatAliasLock —— 拿别名表那把锁（`exclusive` ⇒ `LOCK_EX`；否则 `LOCK_SH`）。
// 返回的句柄必须交给 `chatAliasUnlock`（✗ 不靠 GC：fd 不关 = 锁不放，同进程后续取锁会自锁）。
func chatAliasLock(path string, exclusive bool) (*os.File, error) {
	lockPath := path + ".lock"
	if !exclusive {
		// ★ GAP-20261018-17：只读档不建目录、不建锁文件 —— 锁件不存在即无了持锁，
		// 直接返回 nil 走无锁读（chatAliasUnlock 有 if f == nil 兜底）。
		if _, serr := os.Stat(lockPath); serr != nil {
			if os.IsNotExist(serr) {
				return nil, nil
			}
			return nil, serr
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), mode); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// chatAliasUnlock —— 放锁并关 fd（顺序：先 `LOCK_UN` 再 `Close`）。
func chatAliasUnlock(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// chatAliasReadFile —— 读表（**调用方必须已持锁** · ✗ 不在这函数里取锁，否则读改写那段会放锁一次）。
// 文件不存在 ⇒ 空表（首跑）；空件 ⇒ 空表；解析不了 ⇒ 交回错误（上层判 8，✗ 不当零条）。
func chatAliasReadFile(path string) (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return m, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(b)) == "" {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

// chatAliasSnapshot —— 共享锁下取一份只读快照（`alias ls` / `ask` 的解析用）。
func chatAliasSnapshot() (map[string]string, error) {
	path := chatAliasPath()
	f, err := chatAliasLock(path, false)
	if err != nil {
		return nil, err
	}
	defer chatAliasUnlock(f)
	return chatAliasReadFile(path)
}

// chatAliasMutate —— **排他锁**下「读 → 改 → 写」整段（★ 锁括住整段，不是只锁写）。
func chatAliasMutate(mut func(m map[string]string) error) error {
	path := chatAliasPath()
	f, err := chatAliasLock(path, true)
	if err != nil {
		return err
	}
	defer chatAliasUnlock(f)
	m, err := chatAliasReadFile(path)
	if err != nil {
		return err
	}
	if err := mut(m); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// chatAliasResolve —— 名字 ⇒ 会话 id（`ask` 的入口）。三态：命中 / 未命中 / 读不到（rc≠0）。
func chatAliasResolve(inv *invocation, stderr io.Writer, name string) (string, bool, int) {
	m, err := chatAliasSnapshot()
	if err != nil {
		return "", false, chatReportErr(inv, stderr, "blocked", "alias_file_unreadable",
			fmt.Sprintf("读不到别名表 %s：%v ⇒ 不给结论（退码 8）", chatAliasPath(), err), exitCodeOf("blocked"))
	}
	sid, ok := m[name]
	if !ok || strings.TrimSpace(sid) == "" {
		return "", false, exitOK
	}
	id, shapeOK := chatNormalizeSessionRef(sid)
	if !shapeOK {
		// ★ 表被手改坏 ⇒ 如实报，✗ 不悄悄新建一条（那会让「同一别名两条线」——正是别名要防的事）。
		return "", false, chatReportErr(inv, stderr, "usage", "alias_points_bad_session",
			fmt.Sprintf("别名 %q 指向的会话 id %q 形状不合法（表件 %s 被手改过 ⇒ 先 `%s chat alias rm %s` 再重建）",
				name, sid, chatAliasPath(), progName, name), exitCodeOf("usage"))
	}
	return id, true, exitOK
}

// chatAliasSetFields / chatAliasLsFields / chatAliasRmFields —— `--json` 可取字段（§5.4 扁平化）。
var chatAliasSetFields = []string{"alias", "session_id"}
var chatAliasLsFields = []string{"alias", "session_id"}
var chatAliasRmFields = []string{"alias", "removed"}

// cmdChatAliasSet —— `zerg chat alias set <名> --session <完整 id>`（登记 / 改名）。
func cmdChatAliasSet(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) == 0 {
		return chatReportErr(inv, stderr, "usage", "missing_alias",
			"`zerg chat alias set <名> --session <会话id>` 缺别名", exitCodeOf("usage"))
	}
	if len(inv.args) > 1 {
		return chatReportErr(inv, stderr, "usage", "extra_positional",
			fmt.Sprintf("`chat alias set` 只收**一个**名字（多给了 %d 枚）", len(inv.args)-1), exitCodeOf("usage"))
	}
	name, ok := chatAliasClean(inv.args[0])
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_alias",
			fmt.Sprintf("别名 %q 形状不合法（非空 · ≤%d 字符 · ✗ 不含空白/控制字符）", inv.args[0], chatAliasNameMaxRunes),
			exitCodeOf("usage"))
	}
	raw := strings.TrimSpace(inv.flagVal("--session"))
	if raw == "" {
		return chatReportErr(inv, stderr, "usage", "missing_session",
			"`chat alias set` 要 `--session <完整 id>`（✗ 不按标题/前缀猜：`O-12` 只认完整 id）", exitCodeOf("usage"))
	}
	sid, ok := chatNormalizeSessionRef(raw)
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_session_id",
			fmt.Sprintf("会话 id %q 形状不合法（`O-12`：`chat_<8位日>_<6位时>_<6位hex>`）", raw), exitCodeOf("usage"))
	}
	if err := chatAliasMutate(func(m map[string]string) error {
		m[name] = sid
		return nil
	}); err != nil {
		return chatReportErr(inv, stderr, "blocked", "alias_write_failed",
			fmt.Sprintf("别名表 %s 写不进：%v ⇒ 不给结论（退码 8）", chatAliasPath(), err), exitCodeOf("blocked"))
	}
	row := map[string]string{"alias": name, "session_id": sid}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\t%s\n", name, sid)
	fmt.Fprintf(stderr, "%s: 别名 %q → %s（续接：`%s chat ask --as %s \"…\"`）\n", progName, name, sid, progName, name)
	return exitOK
}

// cmdChatAliasLs —— 列别名（默认表格式 · `--json` 可挑字段 · 按名字排序 ⇒ 两次读数逐字可比）。
func cmdChatAliasLs(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) > 0 {
		return chatReportErr(inv, stderr, "usage", "extra_positional",
			fmt.Sprintf("`chat alias ls` 不收位置参数（多给了 %q）", inv.args[0]), exitCodeOf("usage"))
	}
	m, err := chatAliasSnapshot()
	if err != nil {
		return chatReportErr(inv, stderr, "blocked", "alias_file_unreadable",
			fmt.Sprintf("读不到别名表 %s：%v ⇒ 不给结论（退码 8）", chatAliasPath(), err), exitCodeOf("blocked"))
	}
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	rows := make([]map[string]string, 0, len(names))
	for _, n := range names {
		rows = append(rows, map[string]string{"alias": n, "session_id": m[n]})
	}
	inv.metaAddJSON("total", strconv.Itoa(len(rows)))
	// ★ ✗ 不把表件绝对路径塞进 `meta`：那会让 `--json` 的 stdout 字节数**随机器变**（本机状态目录
	//   与矩阵/基线的冻结字节断言冲突）。路径已上 stderr（人面），机器面只要条目。
	fmt.Fprintf(stderr, "%s: 别名 %d 条（表件 %s）\n", progName, len(rows), chatAliasPath())
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["alias"], r["session_id"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"alias", "session_id"}, table)
	return exitOK
}

// cmdChatAliasRm —— 删一条别名（**名字不在表里 ⇒ 用法错 2**：✗ 不许「删成功了」骗人）。
func cmdChatAliasRm(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) == 0 {
		return chatReportErr(inv, stderr, "usage", "missing_alias",
			"`zerg chat alias rm <名>` 缺别名", exitCodeOf("usage"))
	}
	if len(inv.args) > 1 {
		return chatReportErr(inv, stderr, "usage", "extra_positional",
			fmt.Sprintf("`chat alias rm` 只收**一个**名字（多给了 %d 枚）", len(inv.args)-1), exitCodeOf("usage"))
	}
	name, ok := chatAliasClean(inv.args[0])
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_alias",
			fmt.Sprintf("别名 %q 形状不合法（非空 · ≤%d 字符 · ✗ 不含空白/控制字符）", inv.args[0], chatAliasNameMaxRunes),
			exitCodeOf("usage"))
	}
	missing := false
	if err := chatAliasMutate(func(m map[string]string) error {
		if _, ok := m[name]; !ok {
			missing = true
			return nil
		}
		delete(m, name)
		return nil
	}); err != nil {
		return chatReportErr(inv, stderr, "blocked", "alias_write_failed",
			fmt.Sprintf("别名表 %s 写不进：%v ⇒ 不给结论（退码 8）", chatAliasPath(), err), exitCodeOf("blocked"))
	}
	if missing {
		return chatReportErr(inv, stderr, "usage", "alias_not_found",
			fmt.Sprintf("别名 %q 不在表里（用 `%s chat alias ls` 看现有名字）", name, progName), exitCodeOf("usage"))
	}
	row := map[string]string{"alias": name, "removed": "true"}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "%s\n", name)
	fmt.Fprintf(stderr, "%s: 别名 %q 已删（会话本身不动）\n", progName, name)
	return exitOK
}

// ---- `chat ask`（机器正门 · 2026-10-17 本枚）------------------------------------------------
//
// ★ 形态：`zerg chat ask --as <名> [--prompt-file <f> | <题> | -] [--stream] [--json <字段>]`
//
// ★ 语义（一句话）：**一次进、一次出、正文即结果** ——
//
//	· 有别名 ⇒ 续上那个会话（多任务各走各的线）；
//	· 没有 ⇒ 新建**并当场登记**别名（下次同 `--as` 就续上，✗ 不用记 `chat_xxx`）；
//	· 发一轮 ⇒ 回包给**成稿**（取 `done.content`，与 `chat show` 逐字节同源 —— 见 GAP-20261017-17）；
//	· **默认只打成稿正文到 stdout**（✗ 不打印流式帧 · ✗ 要二次 `chat show`）；流式必须显式 `--stream`。
//
// ★ 退出码（机器可判）：0 成功 · **1 模型/这一轮失败**（含服务端 `interrupted:true`）· **2 用法错**
// （缺 `--as` / 来源互斥 / 别名形状 / 会话 id 形状）；其余分档照 `chatPostTurn`（8 不给结论 · 12 打不到 · 14 租约）。

// chatAskFields —— `--json` 可取字段（§5.4 扁平化 · 默认口径 = `content` 一格）。
var chatAskFields = []string{"alias", "session_id", "created_session", "message_id", "role",
	"content", "reasoning", "title", "interrupted",
	"input_tokens", "output_tokens", "reasoning_tokens"}

func cmdChatAsk(inv *invocation, stdout, stderr io.Writer) (rc int) {
	// ★ GAP-20261126-09 片1：本函数有 11 处 return（会话没建起来之前的用法错也算），
	//   逐处补必漏 ⇒ 用**一个** defer 收尾。记录失败只提示，绝不影响退码。
	started := time.Now()
	lrec := laneExitRecord{
		StartedAt: started.Format(time.RFC3339),
		StartedBy: laneExitStartedBy(),
	}
	if h, err := os.Hostname(); err == nil {
		lrec.Host = h
	}
	defer func() {
		lrec.EndedAt = laneExitNow()
		lrec.ElapsedMS = time.Since(started).Milliseconds()
		lrec.ExitCode = rc
		lrec.Kind = laneExitKindOf(rc, false)
		recordLaneExit(lrec, stderr)
		notifyLaneStarter(lrec, stderr) // 片2：回投启动者（旁路，失败不改退码）
	}()
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr) // K2 甲档（全族一致：给 --json 就得说字段）
	}
	// ★ GAP-20261020-01：同上 —— 别名登记/建会话之前先校验字段名。
	if inv.jsonGiven {
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	// ① 别名（「一条任务一条线」的锚）：✗ 不给 --as ⇒ 用法错 2。
	//    ✗ 也不回落 `--last`：那会把两条线悄悄接到同一个会话上（正是别名要防的事）。
	if !inv.hasFlag("--as") {
		return chatReportErr(inv, stderr, "usage", "missing_alias",
			"`zerg chat ask` 必须给 `--as <名>`（有别名就续上，没有就新建并登记；一个任务一条线）",
			exitCodeOf("usage"))
	}
	name, ok := chatAliasClean(inv.flagVal("--as"))
	if !ok {
		return chatReportErr(inv, stderr, "usage", "bad_alias",
			fmt.Sprintf("`--as %q` 形状不合法（非空 · ≤%d 字符 · ✗ 不含空白/控制字符）",
				inv.flagVal("--as"), chatAliasNameMaxRunes), exitCodeOf("usage"))
	}
	// ② 与「直接点名会话」的四枚互斥（✗ 不许两套会话指定法同时生效 ⇒ 静默取一个）。
	if inv.hasFlag("--session") || inv.hasFlag("--new") || inv.last || inv.hasFlag("--last-in-cwd") {
		return chatReportErr(inv, stderr, "usage", "alias_and_session_conflict",
			"`--as <名>` 与 `--session`/`--new`/`--last`/`--last-in-cwd` 互斥（别名自己就是会话指针）",
			exitCodeOf("usage"))
	}
	prompt, rc := chatPromptFromInv(inv, stderr)
	if rc != exitOK {
		return rc
	}
	sid, found, rc := chatAliasResolve(inv, stderr, name)
	if rc != exitOK {
		return rc
	}
	created := false
	if !found {
		// ★ `--machine` 在**本 handler** 读（见 chatNewSessionCall 的 2026-12-01 注）⇒ 门73 归属正确。
		pinMachine := strings.TrimSpace(inv.flagVal("--machine"))
		id, rc := chatNewSessionCall(inv, stderr,
			fmt.Sprintf("别名 %q 还没有会话 ⇒ 新建", name), pinMachine)
		if rc != exitOK {
			return rc
		}
		sid, created = id, true
		// ★ 登记在**发话之前**：哪怕这一轮模型失败，别名也已指向这条线 —— 下次同 `--as` 接着聊，
		//   ✗ 不留「新建了会话却没人认得它」的孤儿。
		if err := chatAliasMutate(func(m map[string]string) error {
			m[name] = sid
			return nil
		}); err != nil {
			return chatReportErr(inv, stderr, "blocked", "alias_write_failed",
				fmt.Sprintf("会话 %s 已建，但别名 %q 写不进 %s：%v ⇒ 不给结论（退码 8）",
					sid, name, chatAliasPath(), err), exitCodeOf("blocked"))
		}
	}
	// 会话已经定下来（新建或续上）⇒ 从这一刻起「这一路」有身份了（结局记录要用）。
	lrec.SessionID, lrec.Alias = sid, name
	body := map[string]any{"content": prompt}
	// ★ GAP-20261109-13：`--read-only` ⇒ 服务端置「只读会话」位并**持久化**，
	//   此后每一轮执行侧都只放读取面工具（闸在 ExecContext，不在提示词）。
	if inv.hasFlag("--read-only") {
		body["read_only"] = true
	}
	// B0：`--no-tools` ⇒ 服务端按**无工具面**构建该会话的系统提示（只允许新会话）。
	if inv.hasFlag("--no-tools") {
		body["no_tools"] = true
	}
	// ★ GAP-20261203-01 第四路「声明触发」：调用方显式声明本轮必须在仓内落件 ⇒ 服务端置内核位。
	// 只作用**本轮**（一次性意图，同 `--machine`）⇒ ✗ 不写会话记录；本轮零落件就是未交付（码 9）。
	if inv.hasFlag("--require-repo-delivery") {
		body["require_repo_delivery"] = true
	}
	bb, _ := json.Marshal(body)
	// 流式**必须显式要**（默认只出成稿；`--json`/非 TTY ⇒ 恒非流式，同 §7.5 口径）。
	streaming := inv.hasFlag("--stream") && !inv.jsonGiven && inv.tty
	turn, rc := chatPostTurn(inv, newClient(), sid, string(bb), streaming, false, stdout, stderr)
	if turn == nil {
		return rc // 打不到 / 租约冲突 / 服务端判失败 —— 码由 `chatPostTurn` 给（模型失败 = 1）
	}
	// ★ GAP-20261123-04 片2：压缩耗尽 ⇒ **自动续跑一次**（Mr2109 2026-11-26 令「按你的顺序继续」）。
	//   只在服务端明说 compression_exhausted 时做；只做一次（不递归）——续跑再耗尽就如实报未交付，
	//   ✗ 不许拿「我已经尽力」当结论。续跑题面只要求用已有证据收口，不再去读新大件。
	if turn.ExitKind == "compression_exhausted" {
		fmt.Fprintf(stderr, "%s: 本轮撞压缩终态（compression_exhausted）⇒ 自动续跑一次（服务端已落检查点）\n", progName)
		cont, _ := json.Marshal(map[string]any{
			"content": "上一轮因上下文压缩耗尽中断。请用**【已经取到】**的证据直接给结论；不要再读新的大文件、不要重新取证。若证据不足，就如实说缺什么。",
		})
		if t2, rc2 := chatPostTurn(inv, newClient(), sid, string(cont), streaming, false, stdout, stderr); t2 != nil {
			turn, rc = t2, rc2
			if turn.ExitKind == "compression_exhausted" {
				fmt.Fprintf(stderr, "%s: 续跑后仍撞压缩终态 ⇒ 如实报未交付（检查点已留在 chat-checkpoints），不再续跑\n", progName)
			}
		}
	}
	chatLastWrite(sid, stderr)
	// ★ T61：与 `chat send` 同一处旁路采集（`chat ask` 也是「发一轮」的主写面）。
	chatSuggestSweep(sid, turn.MessageID, turn.reportContent())
	// ★ 2026-11-18：交付判非 delivered ⇒ 退码 9（不再退 0）。中断档不算（那是「没跑完」，不是「假回执」）。
	undelivered := chatIsUndelivered(turn.Ended, turn.Interrupted, rc, turn.DeliveryVerdict)
	if undelivered {
		fmt.Fprintf(stderr, "%s: 本轮**未交付**（delivery_verdict=%s）⇒ 退码 %d；✗ 别把正文当成完成\n",
			progName, turn.DeliveryVerdict, exitUndelivered)
	}
	// ★ 2026-12-15 Mr2109 定：chat ask 结束默认回执（ask-receipts.jsonl + outbox + stderr 一行）
	writeAskReceipt(name, sid, chatExitForDelivery(undelivered, rc), turn.DeliveryVerdict, undelivered, len(turn.reportContent()), stderr)
	row := map[string]string{
		"alias":            name,
		"session_id":       sid,
		"created_session":  strconv.FormatBool(created),
		"message_id":       turn.MessageID,
		"role":             "assistant",
		"content":          turn.reportContent(),
		"reasoning":        turn.reportReasoning(),
		"title":            turn.Title,
		"interrupted":      strconv.FormatBool(turn.Interrupted),
		"input_tokens":     turn.InputTokens,
		"output_tokens":    turn.OutputTokens,
		"reasoning_tokens": turn.ReasonTokens,
	}
	if inv.jsonGiven {
		if r := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); r != exitOK {
			return r
		}
		return chatExitForDelivery(undelivered, rc)
	}
	if !streaming {
		// ★ 正文即结果：stdout **只有**成稿（进度/落点一律 stderr · §5.5 ②）。
		out := row["content"]
		// ★ GAP-20261018-25 第二半：报了数字却没带执行凭据 ⇒ 尾注未取证（只标不拦）。
		//   ★ 2026-12-12：本轮真跑过工具（turn.Tools 非空）⇒ 系统侧已有回执，不再疑其编造。
		out = annotateUnbackedClaims(out, len(turn.Tools) > 0)
		fmt.Fprint(stdout, out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Fprintln(stdout)
		}
	}
	fmt.Fprintf(stderr, "#%s · 别名 %s · msg %s%s\n", sid, name, orDash(turn.MessageID),
		map[bool]string{true: " · 本轮新建会话", false: ""}[created])

	return chatExitForDelivery(undelivered, rc)
}

// ---- 小工具（本件内共享；✗ 不引第三方库）----------------------------------------------------

// chatCreateSession —— 建会话（`chat send --new` 用；`chat new` 走 `cmdChatNew` —— **同一处**请求体）。
func chatCreateSession(inv *invocation, stderr io.Writer, pinMachine string) (string, int) {
	return chatNewSessionCall(inv, stderr, "`--new` 已建会话", pinMachine)
}

// chatNewSessionCall —— 建会话的**唯一**实现（`label` 只影响人面那一行 · 请求体与校验一处不分叉）。
func chatNewSessionCall(inv *invocation, stderr io.Writer, label, pinMachine string) (string, int) {
	body := map[string]any{"source": chatSourceCLI}
	// ★ GAP-20261209-09（2026-12-09 实测）：派单别名写进标题 ——
	//   原来请求体只有 source/model/machine，后端标题空 ⇒ 侧栏全显示「新会话<机器>」，
	//   四路并开分不清哪条对应哪片。
	if raw := strings.TrimSpace(inv.flagVal("--as")); raw != "" {
		if name, ok := chatAliasClean(raw); ok {
			body["title"] = name
		}
	}
	if v := strings.TrimSpace(inv.modelWant); v != "" {
		body["model"] = v
	}
	// ★ GAP-20261026-01：`chat send --new --host <机>` —— 建会话那一刻就把机器写上
	//   （与 `chat new --machine` 同一个请求体字段；之后每轮转发都带 `X-Zerg-Machine`）。
	//
	// ★ 2026-11-29（实测发现）：**`chat ask --machine <机>` 原本被完全忽略** ——
	//   这里只查 `--host`，而 `chat ask` 的旗标名是 `--machine`（同族两套名）。
	//   实测：`chat ask --as x --machine Mr2109` ⇒ 会话 machine 存空 ⇒ 请求仍打到
	//   路由器挑的那台（pc01 一分钟 28 条，Mr2109 零条）。
	//
	// ★ 2026-12-01（门73 归属治本）：`--machine` 的读取**上移到命令 handler**
	//   （`cmdChatAsk` / `cmdChatSend`）⇒ 由 `pinMachine` 承接。
	//   理由：本函数不是命令 handler，门73 按调用链上溯追不到具体命令 ⇒ 把读取
	//   归到**族根** `zerg chat` ⇒ 面⑤ 报「--machine · zerg chat」；而族根用法串
	//   本就不该列子命令旗标 ⇒ 只能靠扩冻结表转绿，那被棘轮上限（92 条）挡住。
	//   上移后读取点天然落在 handler 内，归属正确（`chat ask` / `chat send` 的
	//   用法串都已有 `[--machine <机>]`）。`--host` 仍留在此处（`chat send --new`
	//   专用，归属另有一条冻结表条目）。
	pin := strings.TrimSpace(pinMachine)
	if pin == "" {
		pin = strings.TrimSpace(inv.flagVal("--host"))
	}
	if pin != "" {
		body["machine"] = pin
	}
	b, _ := json.Marshal(body)
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodPost, "/api/chat/sessions", string(b), &resp, stderr); rc != exitOK {
		return "", rc
	}
	se := asObj(resp["session"])
	if se == nil {
		se = resp
	}
	id := cell(se["id"])
	if id == "" {
		return "", chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			"主控建会话的响应里没有会话 id ⇒ 不给结论（退码 8）", exitCodeOf("blocked"))
	}
	fmt.Fprintf(stderr, "%s: %s %s（source=%s）\n", progName, label, id, chatSourceCLI)
	return id, exitOK
}

// chatPromptFromInv —— 取提示（§5.5 ③：`-` = 从 stdin 读，**零 shell 解释**）。
//
// ★ 2026-10-17（本枚）：三种来源**三选一互斥** —— ① 位置参数（`<题>` / `-` = stdin）
// ② `--prompt-file <路径>`（整件读入 · 中文与换行原样保留 · ✗ 不按行拼）。同给 ⇒ **用法错 2**
// （★ 不许「后一个静默盖掉前一个」：静默吞会让机器调用把**另一份**提示发出去而毫无信号）。
func chatPromptFromInv(inv *invocation, stderr io.Writer) (string, int) {
	fileGiven := inv.hasFlag("--prompt-file")
	if fileGiven && len(inv.args) > 0 {
		return "", chatReportErr(inv, stderr, "usage", "prompt_source_conflict",
			"`--prompt-file` 与位置参数互斥（三选一：`<题>` / `-`（stdin）/ `--prompt-file <路径>`）",
			exitCodeOf("usage"))
	}
	if fileGiven {
		p := strings.TrimSpace(inv.flagVal("--prompt-file"))
		if p == "" {
			return "", chatReportErr(inv, stderr, "usage", "missing_flag_value",
				"`--prompt-file` 给了旗标却没给路径", exitCodeOf("usage"))
		}
		if p == "-" {
			return chatPromptFromStdin(inv, stderr)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			// ★ 路径不存在 ⇒ **用法错 2**（`error.kind=usage`）—— 与「提示来源给错」同档，
			//   ✗ 不落 8：那是「打到了主控但读不到真源」的档，与本地件无关。
			return "", chatReportErr(inv, stderr, "usage", "prompt_file_unreadable",
				fmt.Sprintf("`--prompt-file %s` 读不到：%v", p, err), exitCodeOf("usage"))
		}
		s := strings.TrimRight(string(b), "\n")
		if strings.TrimSpace(s) == "" {
			return "", chatReportErr(inv, stderr, "usage", "missing_prompt",
				fmt.Sprintf("`--prompt-file %s` 里是空的（提示至少要有一个非空白字）", p), exitCodeOf("usage"))
		}
		return s, exitOK
	}
	if len(inv.args) == 0 {
		return "", chatReportErr(inv, stderr, "usage", "missing_prompt",
			"缺提示（三选一：`<题>` / `-`（stdin）/ `--prompt-file <路径>`；管道档：`echo \"…\" | zerg chat send -`）",
			exitCodeOf("usage"))
	}
	if inv.args[0] == "-" {
		return chatPromptFromStdin(inv, stderr)
	}
	joined := strings.TrimSpace(strings.Join(inv.args, " "))
	if joined == "" {
		return "", chatReportErr(inv, stderr, "usage", "missing_prompt",
			"提示是空的（§5.5 ③：管道档用 `-`）", exitCodeOf("usage"))
	}
	return joined, exitOK
}

// chatPromptFromStdin —— `-` 档：整条 stdin 读入（**零 shell 解释** · 尾部换行剥掉）。
func chatPromptFromStdin(inv *invocation, stderr io.Writer) (string, int) {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", chatReportErr(inv, stderr, "usage", "content_unreadable",
			fmt.Sprintf("`-` 档从 stdin 读提示失败：%v", err), exitCodeOf("usage"))
	}
	s := strings.TrimRight(string(b), "\n")
	if strings.TrimSpace(s) == "" {
		return "", chatReportErr(inv, stderr, "usage", "missing_prompt",
			"`-` 档从 stdin 读到的提示是空的", exitCodeOf("usage"))
	}
	// ★ **零 shell 解释**（§5.5 ③ 逐字）：引号 / `$(...)` / 反引号**原样保留** —— 本函数不做任何转义处理。
	return s, exitOK
}

// chatMarkdownRender —— `--markdown` 的**最小渲染档**（`O-9`：默认纯文本 ＋ 本旗标 opt-in）。
//
// 本版只渲四类（✗ 不做表格/链接/嵌套/图片）：标题 → 粗体；行内 `**粗**` / 反引号 → ANSI；
// 有序/无序列表 → 原样保留缩进；围栏代码块 → 四空格缩进 + 不解释行内标记。
// ★ 只在 **TTY ＋ 非 `--json`** 那一档生效（`--json` 面恒为包封，门㉖ 两态逐字相同）。
func chatMarkdownRender(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	inFence := false
	for _, ln := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			b.WriteString("    " + ln + "\n")
			continue
		}
		if strings.HasPrefix(ln, "#") {
			h := strings.TrimLeft(ln, "#")
			if strings.HasPrefix(h, " ") {
				b.WriteString("\x1b[1m" + chatInlineFmt(strings.TrimSpace(h)) + "\x1b[0m\n")
				continue
			}
		}
		b.WriteString(chatInlineFmt(ln) + "\n")
	}
	out := b.String()
	return strings.TrimSuffix(out, "\n")
}

// chatMarkdownRenderChunk —— 流式档的**逐块**渲染：只做行内标记（✗ 不跨块判围栏 —— 块边界不可知）。
func chatMarkdownRenderChunk(s string) string { return chatInlineFmt(s) }

// chatInlineFmt —— 行内两枚标记（`**粗**` → ANSI 粗体 · 反引号 → 反显）。✗ 不解释别的语法。
func chatInlineFmt(s string) string {
	for {
		i := strings.Index(s, "**")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+2:], "**")
		if j < 0 {
			break
		}
		s = s[:i] + "\x1b[1m" + s[i+2:i+2+j] + "\x1b[0m" + s[i+2+j+2:]
	}
	for {
		i := strings.Index(s, "`")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+1:], "`")
		if j < 0 {
			break
		}
		s = s[:i] + "\x1b[7m" + s[i+1:i+1+j] + "\x1b[0m" + s[i+1+j+1:]
	}
	return s
}

// chatTruthy —— 载荷里真值的三态（`true` / `1` / `"true"` 都算真；**取不到 ⇒ 假**，✗ 不当真）。
func chatTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes":
		return true
	}
	return false
}

// chatTimeCell —— 时间格（服务端有 `RFC3339` 串与整秒两种形态；✗ 不猜时区、认不出就原样给）。
func chatTimeCell(v any) string {
	s := cell(v)
	if s == "" {
		return ""
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		return time.Unix(n, 0).Format("2006-01-02 15:04:05")
	}
	return s
}

// chatDashOr —— 空 ⇒ `（无）`（人面读法；✗ 不落空串）。
func chatDashOr(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return " · " + s
}

// chatOnOff —— 布尔档的人面词。
func chatOnOff(b bool) string {
	if b {
		return "含"
	}
	return "隐藏"
}

// chatJoinNonEmpty —— 只拼非空项（空 ⇒ 空串 —— 与「在册缺值 ⇒ 整键略去」同一条铁律）。
func chatJoinNonEmpty(xs []string, sep string) string {
	out := []string{}
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return strings.Join(out, sep)
}
