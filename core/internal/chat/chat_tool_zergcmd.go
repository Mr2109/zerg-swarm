// chat_tool_zergcmd.go — GAP-20261017-09 对话工具面收窄 ＋ GAP-20261017-11 命令树导航
//
// 用户口径（Mr2109，已入账）：「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」
// ⇒ 对话可调工具**必须是 zerg 子命令**；bash/read/write/edit/glob/grep/ls 一律不得作为对话工具。
//
// 实测铁证：会话 chat_20261017_144221_647a5a —— 模型原话「The fs run whitelist doesn't allow ls.
// … But I have bash tool directly.」⇒ 它**知道**白名单拒 ls，却转手用 bash 工具；rounds=3
// exit_kind=natural、任务未完成 ⇒ 光靠提示词要求不行，必须**从工具面撤掉**＋**执行面硬闸**。
//
// 本件三件事：
//
//	① 对话面禁用集（chatForbiddenTools：硬禁；chatPromptExcluded：仅主提示不出）
//	② zerg 工具定义（唯一参数 command）
//	③ zerg 命令硬闸＋执行器（argv 直传，✗ 不经 shell）
//
// GAP-20261017-11（命令树导航）另加两处：
//
//	④ 工具描述里的命令树导航：族清单摘要（zergCmdFamilies —— **静态导览表**）＋ 先 `help --find` 找命令（✗ 整页读）＋ 三条起手式
//	⑤ 输出被截断时，在尾部点名「换精确读面」而不是放弃（zergCmdClipNote）
//
// 实测铁证（会话 chat_20261017_151842_e25e6e）：模型已能正确发 {name:zerg, command:"zerg gap ls"}
// （工具面收窄已生效），但**只猜了这一种子命令** —— 推理原文「The output was truncated and didn't show
// the specific gap I'm looking for. I need to filter the results.」⇒ 它不知道 `zerg gap show <GAP id>`
// 这个**一字不截**的精确读面存在，也从未跑 `zerg help gap`。⇒ 描述里不给族清单与「先 help」纪律，
// 模型就只能靠猜；输出截断时不给「换哪条」，它就只能放弃。
package chat

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"github.com/Mr2109/zerg-swarm/core/internal/toolobs"
)

// ZergCmdToolName — 对话唯一 CLI 工具名
const ZergCmdToolName = "zerg"

// ZergCmdWord — 命令首词口径（逐字比对——✗ 不收 zerg.exe / ZERG / ./zerg）
const ZergCmdWord = "zerg"

// ★ GAP-20261018-25（2026-10-18 · P0）：**执行凭据**。
//
// 病灶（实测 · 已亲核）：本地卵在 chat 会话里编造了完整的假回执 —— 提案号、rc=0、
// after_sha256、hunk 数四处全假，格式与真回执一模一样；而 chat 路径没有任何回执核验
// （loopcore 侧有，见 GAP-20261018-01 的 output_claims_verify）。
// 解法：每次工具执行发一枚短凭据 `x-<8hex>`，随输出头一起回给模型；回答里引用
// rc / sha / 字节数 / hunk 时**必须带上它**，否则按未取证处理（见 chat_exec_receipt.go）。
var (
	zergExecMu   sync.Mutex
	zergExecSeen = map[string]bool{}
)

// zergNewExecID —— 发一枚执行凭据（8 位 hex）并记进本轮集合。
func zergNewExecID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "x-00000000"
	}
	id := "x-" + hex.EncodeToString(b)
	zergExecMu.Lock()
	zergExecSeen[id] = true
	zergExecMu.Unlock()
	return id
}

// ZergExecSeenIDs —— 本轮已发凭据的快照（校验器只认这里出现过的 id）。
func ZergExecSeenIDs() map[string]bool {
	zergExecMu.Lock()
	defer zergExecMu.Unlock()
	out := make(map[string]bool, len(zergExecSeen))
	for k := range zergExecSeen {
		out[k] = true
	}
	return out
}

// zergCmdRefusalHead — 拒执文案（用户点名要逐字那句「对话只能用虫族命令」）
const zergCmdRefusalHead = "rc=2 拒执：对话只能用虫族命令"

// zergCmdTimeout — 单条命令墙钟上限（对话是交流——不是长任务；超时即拒执报因）
const zergCmdTimeout = 120 * time.Second

// zergCmdOutLimit — 回给模型的输出**缺省**上限（字符——防巨型输出吃掉上下文）
const zergCmdOutLimit = 8000

// zergCmdOutLimitCeiling — 硬天花板（字符）：环境变量调到再大也按它（防一次把上下文烧穿）。
const zergCmdOutLimitCeiling = 262144

// zergCmdOutLimitEnv — 上限的环境旋钮（收窄、放宽都行）。
const zergCmdOutLimitEnv = "ZERG_CHAT_TOOL_MAX_CHARS"

// zergCmdOutLimitNow — 本次生效的输出上限（Mr2109 2026-10-30：「上限可收窄 下限也能扩宽」）。
//
// 病：`zerg help` 一次 82 KB，8 KB 硬上限 ⇒ 模型只看到残片就下结论。
// 取值：未设 / 空 ⇒ 缺省 8000；解析不了或 ≤0 ⇒ 缺省（✗ 静默按 0 处理，那会把输出全砍掉）；
// 大于硬天花板 ⇒ 天花板（到顶为止，✗ 无上界）。
func zergCmdOutLimitNow() int {
	v := strings.TrimSpace(os.Getenv(zergCmdOutLimitEnv))
	if v == "" {
		return zergCmdOutLimit
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return zergCmdOutLimit
	}
	if n > zergCmdOutLimitCeiling {
		return zergCmdOutLimitCeiling
	}
	return n
}

// zergCmdBannedSeqs — 禁用元字符序列（不经 shell ⇒ 管道/重定向/串联/命令替换/多行一律拒执）
var zergCmdBannedSeqs = []string{";", "|", "&", "<", ">", "$(", "`", "\n", "\r"}

// chatForbiddenTools — 对话面**硬禁**工具（GAP-20261017-09）：主提示不出 ＋ 执行面 fail-closed。
//
// ★ 只在本层过滤，✗ 不改 agent.AllTools()、✗ 不动 L0ToolNames 常量本身
// （L0ToolNames 是别的通道共用的真源，见 chat_tool_registry.go）。
//
// ★ 2026-10-17 二次收窄（用户口径「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」）：
// web_search / web_fetch / skill_load / zerg_overview 这四条**也不是虫族命令** ⇒ 一并撤下。
//
//	skill_load    ⇒ 替代已是虫族命令：`zerg skill ls`（清单）→ `zerg skill show <名>`（正文，与 CA 侧同字节）
//	web_search / web_fetch ⇒ **正门是 `zerg web search <查询>`**（2026-10-29 联网正门落地 ·
//	                          `unresponsive_engines` 三态：有结果 0 / 真无结果 0 / 搜不了 8）
//	                          ⇒ 对话**有搜网能力**，但只能走这条虫族命令 —— ✗ 不编搜索结果
//	zerg_overview ⇒ 它不是虫族命令（是 chat 层聚合器）⇒ 撤；要看系统用 `zerg help` / `zerg version`
var chatForbiddenTools = map[string]bool{
	"bash":  true, // 旧 shell 面（实测那条会话就是从这里绕出去的）
	"read":  true,
	"write": true,
	"edit":  true,
	"glob":  true,
	"grep":  true,
	"ls":    true,
	// 2026-10-17 二次收窄：四条非虫族命令（本单点名撤下）
	"web_search":    true,
	"web_fetch":     true,
	"skill_load":    true,
	"zerg_overview": true,
}

// chatPromptExcluded — 主提示面不出现（硬禁集 ＋ 这两个「引导器」）：
// tool_search 是 deferred 工具的总入口、kb_search 是知识库直查——留着它们等于把模型引回非虫族工具。
var chatPromptExcluded = map[string]bool{
	"tool_search": true,
	"kb_search":   true,
}

// ChatToolForbidden — 该工具是否已撤出对话工具面（执行面硬闸口径）
func ChatToolForbidden(name string) bool {
	return chatForbiddenTools[strings.ToLower(strings.TrimSpace(name))]
}

// chatPromptHidden — 该工具是否不得出现在对话主提示（<tools> 段 / tools 参数）
func chatPromptHidden(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return chatForbiddenTools[n] || chatPromptExcluded[n]
}

// ChatExecGuard — 撤下工具在**执行入口**的兜底闸（GAP-20261017-09 二次收窄）。
//
// 为什么非要这一道：agent 的 executeToolInner 只在 bash/read/write/edit/glob/grep/ls 等 case 内
// 自调 gate.Check —— web_search / web_fetch 分支**根本不查门**（2026-10-17 实测：对话路径兑旧名
// 直调真联网、返回网页内容）⇒ 光靠 ChatGate 挡不住这两条，「对话只能用虫族命令」必须在对话
// 自己的执行入口再挡一道。
//
// 返回值：nil = 放行；非 nil = 该调用已拒执（文案与 ChatGate 同一句 —— ✗ 别另写一份）。
func ChatExecGuard(session, name string, args map[string]any) error {
	if !ChatToolForbidden(name) {
		return nil
	}
	agent.ObserveToolDeny(session, name, toolobs.ReasonToolHidden, args)
	return fmt.Errorf("%s", chatZergOnlyRefusal(name))
}

// chatZergOnlyRefusal — 撤下工具的逐字拒执文案（点名工具 ＋ 给出替代路径）
func chatZergOnlyRefusal(name string) string {
	return fmt.Sprintf("%s（工具 %q 已从对话工具面撤下）。要看文件/查系统/跑脚本，一律用 %s 工具发虫族命令"+
		"（如 {\"command\":\"zerg help --find 看缺口\"}、{\"command\":\"zerg code show <件>:<行>\"}、{\"command\":\"zerg gap ls\"}）；"+
		"要看技能先 {\"command\":\"zerg skill ls\"} 再 {\"command\":\"zerg skill show <名>\"}；"+
		"搜网走 {\"command\":\"zerg web search <查询>\"}（web_search/web_fetch 仍撤，正门是虫族命令）"+
		"；它退 8 表示**搜不了**（引擎全挂/服务不可达）——那是「没搜成」，✗ 不许说成「网上没有」",
		zergCmdRefusalHead, name, ZergCmdToolName)
}

// ChatZergToolParam — zerg 工具定义（chat 格式 tools 参数）——
// 描述与参数 schema 取自本件两个真源符号（zergCmdToolDesc / zergCmdToolProps），
// <tools> 段那一行也读同一对（单一真源——✗ 别在两处各写一份描述）。
func ChatZergToolParam() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        ZergCmdToolName,
			"description": zergCmdToolDesc,
			"parameters": map[string]any{
				"type":       "object",
				"properties": zergCmdToolProps(),
				// ★ GAP-20261101-08：command ｜ argv 二选一 ⇒ 不再把 command 写成「必填」
				// （必填与 argv 冲突：按根只给 argv 的调用在 schema 面就自相矛盾）。为空由执行面判死。
				"required": []string{},
			},
		},
	}
}

// zergCmdFamily — 命令树里的一个族（族名 ＋ 该族动作数）
type zergCmdFamily struct {
	name    string
	actions int
}

// zergCmdFamilies — 命令树族清单（**静态导览表**，GAP-20261017-11）。
//
// ★ 真源 = `zerg help --json family,actions`（现读命令树派生），✗ 不是这张表。
// 为什么不在运行时现读：命令树真身在 `cmd/zerg`（package main），chat 包 import 不了它；
// 也不该在每次渲染工具描述时起一个子进程去问 CLI（给一段文案付一次进程启动成本）。
// ⇒ 这张表**只供导览**：让模型先知道有哪些族、哪族动作多，再自己去 `zerg help <族>` 查准的。
//
// 陈旧是可发现的（✗ 不是静默的）：单测 TestZergCmdFamilyTableMatchesLiveTree 拿这张表与
// `zerg help --json family,actions` 现读输出逐条对拍（族数 + 每族动作数），命令树一变就红。
//
// 序：见 zergCmdFamilyLess；改表照它找位（渲染时不再排序）。
// ★ 2026-11-09：按 `zerg help --json family,actions` 现读整表重生成（70 族）。
//
//	本次补齐：新族 flow(1) · task 14→15（task next）· fs 5→6（fs inspect）· task 22→25（task review / tree ls / tree gc）· 2026-11-21 task 25→26（task priority）。
//
// ★ 2026-12-08（SD-06）：**不再手写** —— 由 `zerg gate check gen-chat-families --emit`
//
//	从命令树现算后落 `chat_families_gen.go`；此处只做别名，判据件仍按 zergCmdFamilies 读。
var zergCmdFamilies = zergCmdFamiliesGen

// zergCmdFamilyLess —— 族表**唯一**排序口径（GAP-20261029-09）：
// 动作数降序；同数按族名逐字节升序（Go 字符串 `<`，非本地化 collation）。
// 表里不写第二份序 —— 改表就照这一枚找位。
func zergCmdFamilyLess(a, b zergCmdFamily) bool {
	if a.actions != b.actions {
		return a.actions > b.actions
	}
	return a.name < b.name
}

// ---- ★ 导览面（2026-10-30）：族 → 动作名（**生成**，✗ 不手写）-------------------------------
//
// 病：静态表只有「族 + 条数」⇒ 模型每碰一个新族都得先 `zerg help <族>` 才知道它有哪些动作，
// 每族一轮白烧（实测：20 轮上限里常被这一步吃掉 3–5 轮）。
// 药：服务启动时跑一次 `zerg help --all --json family,command`（命令树唯一真源），
// 把「族 → 动作名」拼进工具描述 ⇒ 一上手就知道有哪些动作；usage 细串（旗标/退码）仍按需现查。
// 三态（✗ 不许假装成功）：生成了 ⇒ 用生成的；跑不起来 ⇒ 退回静态表（族 + 条数）；未尝试 ⇒ 同「跑不起来」。
// zergCmdActsChildEnv —— 重入闸环境变量：子进程里置 1 ⇒ 不再生成动作目录（✗ 递归）。
const zergCmdActsChildEnv = "ZERG_CHAT_CATALOG_CHILD"

var (
	zergCmdActsOnce sync.Once
	zergCmdActs     map[string][]string
	zergCmdActsErr  error
)

// zergCmdActionsCached —— 取（首次调用时加载）族 → 动作名清单。
func zergCmdActionsCached() (map[string][]string, error) {
	zergCmdActsOnce.Do(func() {
		// ★★ 重入闸（2026-10-30 实测事故：无限自复制 · 峰值负载 899、数千进程）：
		//   `zerg help --all --json` 自身也会走到「构造对话工具描述」这条路 ⇒ 又去起
		//   同一条 `help --all --json` ⇒ 指数递归。子进程带本环境变量 ⇒ 它不再生成目录（退回静态档）。
		if os.Getenv(zergCmdActsChildEnv) != "" {
			zergCmdActsErr = errors.New("子进程内不递归生成动作目录（重入闸）")
			return
		}
		bin := zergCmdBinaryPath()
		if bin == "" {
			zergCmdActsErr = errors.New("找不到 zerg 可执行件（同目录 zerg 与 PATH 都没有）")
			return
		}
		// 再给硬超时：即便别的原因让它变慢，也不许把对话启动拖死。
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "help", "--all", "--json", "family,command")
		cmd.Env = append(os.Environ(), zergCmdActsChildEnv+"=1")
		out, err := cmd.Output()
		if err != nil {
			zergCmdActsErr = fmt.Errorf("跑 %s help --all --json 失败：%w", bin, err)
			return
		}
		var doc struct {
			Items []struct {
				Family  string `json:"family"`
				Command string `json:"command"`
			} `json:"items"`
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			zergCmdActsErr = fmt.Errorf("解析动作目录失败：%w", err)
			return
		}
		m := make(map[string][]string, len(doc.Items))
		for _, it := range doc.Items {
			f := strings.TrimSpace(it.Family)
			cmd := strings.TrimSpace(it.Command)
			if f == "" || cmd == "" {
				continue
			}
			act := strings.TrimSpace(strings.TrimPrefix(cmd, "zerg "+f))
			if act == "" {
				continue
			}
			m[f] = append(m[f], act)
		}
		if len(m) == 0 {
			zergCmdActsErr = errors.New("动作目录为空")
			return
		}
		zergCmdActs = m
	})
	return zergCmdActs, zergCmdActsErr
}

// zergCmdBinaryPath —— 找 zerg 可执行件：先看与本进程同目录的 `zerg`，再退回 PATH。
func zergCmdBinaryPath() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "zerg")
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("zerg"); err == nil {
		return p
	}
	return ""
}

// zergCmdFamilySummary — 族清单摘要。
//
//	有动作目录 ⇒ "gap(init import ls show …) agent(list load …)"（族级 + 动作名）
//	没有目录   ⇒ "gap(32) agent(20) …"（族级 + 条数 —— 与改前一字不差）
func zergCmdFamilySummary() string {
	if acts, err := zergCmdActionsCached(); err == nil {
		if s := zergCmdFamilySummaryWith(acts); s != "" {
			return s
		}
	}
	return zergCmdFamilySummaryStatic()
}

// zergCmdFamilySummaryWith —— 生成档摘要（纯函数，便于判据单测）：族 → 动作名。
// 拿不到任何动作 ⇒ 返回空串（交回静态档）；拼出来超过天花板 ⇒ 也返回空串（✗ 让描述无上界膨胀）。
func zergCmdFamilySummaryWith(acts map[string][]string) string {
	var b strings.Builder
	for _, f := range zergCmdFamilies {
		a := acts[f.name]
		if len(a) == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s(%s)", f.name, strings.Join(a, ","))
	}
	if b.Len() == 0 || b.Len() > 12000 {
		return ""
	}
	return b.String()
}

// zergCmdFamilySummaryStatic —— 静态档摘要（与改前一字不差）：族 + 条数。
func zergCmdFamilySummaryStatic() string {
	var b strings.Builder
	for i, f := range zergCmdFamilies {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s(%d)", f.name, f.actions)
	}
	return b.String()
}

// zergCmdDescHead — 引言与硬约束段（工具面唯一的工具、首词、禁用元字符、已被撤下的工具、技能正门）
const zergCmdDescHead = "跑一条虫族命令（虫族 CLI；doc_search 只查文档）。" +
	"【硬约束】command 的首词必须逐字 zerg（如 \"zerg version\"、\"zerg gap ls\"、" +
	"\"zerg code show core/internal/chat/chat_tools.go:69\"）；不许管道/重定向/串联/命令替换" +
	"（; | & < > $( 反引号 与多行 一律 rc=2 拒执）；宿主工具 bash/read/write/edit/glob/grep/ls 与" +
	"web_search/web_fetch/skill_load/zerg_overview 都已撤下（联网走 \"zerg web search <查询>\" / \"zerg web fetch <url>\"——本对话有搜网能力，这是唯一正门；退 8 = 搜不了，不是「网上没有」；网络诊断走 zerg net probe（代理 / 连通性——退 8 时先跑它））——" +
	"**但「读文件、改仓库内的件」照样做得到**：读走 zerg code show，改走 zerg dev edit（见下条）。" +
	"【要看技能】先 \"zerg skill ls\"（清单）再 \"zerg skill show <名>\"（正文）——技能只走这两条。" +
	// ★ GAP-20261101-08：文本与命令分离（结构化参数直传）。不给这一段 ⇒ 模型只会继续拼
	// `cat x |` / `cd d &&`，然后被硬闸拒执（实测两条均 rc=2），以为「工具做不到」。
	"【文本与命令分离·三枚结构化参数】要**把盘上文件喂给 stdin** 用 \"stdin_file\":\"<路径>\"（✗ 别写 \"cat x | zerg …\"——管道必拒）；" +
	"要**换工作目录**用 \"cwd\":\"<目录>\"（✗ 别写 \"cd d && zerg …\"——&& 必拒）；参数里**带空格/引号/分号**" +
	"（搜索词、JSON 补丁、含空格的路径）用 \"argv\":[\"zerg\",\"web\",\"search\",\"a; b\"] 数组直传——" +
	"每格原样进程序、**不做 shell 解释**（argv 与 command 只给一种）。"

// zergCmdDescWrite — ① 写盘正门（C-7 实测缺陷的提示词面）：
//
// 实测（2026-10-29）：派「改一行代码」，模型答「本对话仅有 zerg 查询工具，没有文件编辑与 shell
// 执行工具，无法修改 readonly.go」——**假**。宿主 write/edit 撤下 ≠ 不能写盘：受控写入的正门是
// `zerg dev edit`（D3 危险档，人签批准件即可真写）。描述不点名 ⇒ 模型把能干的事说成干不了，
// 用户拿到「做不到」而不是交付物。这段只写**形态与自检命令**，✗ 不写死具体提案 id（会过期）。
const zergCmdDescWrite = "【能写盘——改文件的正门是 zerg dev edit（✗ 别说「没有写工具」）】" +
	"改仓库内的件走 \"zerg dev edit\"（受控写入：只改提案声明过的件、默认干跑、一行一事件审计）。" +
	"真写三样前置，缺一即退 2：① --proposal <提案 id>（件须在该提案 files[] 里；还没有提案 ⇒ 先看 \"zerg dev proposal new --help\"）；" +
	"② 人签批准件（现值查 \"zerg approve show dev_edit\"：判决=验过 · scope 含不含目标件）；" +
	"③ --confirm=<本机名> --yes（确认档）。只验不写 ⇒ 加 --dry-run（干跑档不需要批准件）。" +
	"★ 本版是危险档 D3：用前先跑 \"zerg dev edit --help\" 看**现读**用法串（旗标不许凭记忆拼）。" +
	// ★ 2026-10-30 补：第二扇写面正门（✗ 缺它会拒执合法规程 —— 实测卡死）。
	"★ **第二扇正门 zerg fs write**（无需提案/target）：\"zerg fs write <仓内件> --replace <补丁件> [--dry-run|--yes]\"；" +
	"补丁件可放**仓外**绝对路径（[{\"old\":…,\"new\":…}]，每格 old 恰 1 命中）；自带 edit_audit.jsonl 审计。" +
	"**真写只要 --yes**（提案/批准件/--confirm 是 dev edit 的前置）。真写只许对话执行，--dry-run 一律放行。"

// zergCmdDescFindFirst — ② 找命令：先 `help --find`（✗ 整页读 help）＋「输出太大别拿 ls 刷屏」
//
// 病（2026-11-05 · 真会话统计 139 : 2 · 判据见 chat_tool_zergcmd_find_test.go）：`help --find`
// 落地前模型要找一条命令只有两条路 —— 裸 `zerg help`（现读 126 KB / 102,309 字符 · 469 行）或
// `zerg help <族>`（gap 族 16 KB）；两者都被 8 KB 上限截断，回给模型的只是残片。
// 真会话里「整页读」139 次（84 个会话）、`--find` 2 次（且都在用户**点名**要跑它的那一会话）。
// ⇒ 描述必须把「按说法检索」写成第一反应，并**明说别整页读**（不说死，模型照旧整页读）。
const zergCmdDescFindFirst = "【找命令 ⇒ \"zerg help --find <词>\"（✗ 别整页读 help）】子命令名/族名不许猜：" +
	"把你嘴上的说法直接丢给 \"zerg help --find <词>\" —— 它按说法检索整棵命令树，" +
	"一条命令一行（命令 ＋ 一句话 ＋ 所属组），命中超过一屏就加 \"--limit 5\" 收窄（--find 也会上万字节）。真例子：" +
	"\"看缺口还剩多少\" ⇒ \"zerg help --find 看缺口 --limit 5\"（1.4 KB）；" +
	"\"怎么改文件\" ⇒ \"zerg help --find 改文件\"（8 KB）；\"跑测试\" ⇒ \"zerg help --find 跑测试\"（1.3 KB）。" +
	"✗ 别跑裸 \"zerg help\"：全树 126 KB / 10 万字符，回给你的只有前 8000 字符的残片 ——" +
	"拿残片判「没这条命令」必错，白烧一轮；\"zerg help --all\" 同理，**只有用户明确要全量命令树时**才用" +
	"（只看索引用 \"zerg help --index\"）。已知族名、真要该族动作全集时才 \"zerg help <族>\"（如 \"zerg help gap\"）。" +
	"【输出太大 ⇒ 换精确读面，别拿 ls 刷屏】\"zerg … ls\" 的输出被截断、看不到你要那一条时，" +
	"【改小段别整件重写】知道改哪几行就用定点补丁：\"zerg fs write <件> --replace '[{\\\"old\\\":\\\"原串\\\",\\\"new\\\":\\\"新串\\\"}]' --yes\" —— 每格 old **必须恰好命中 1 次**（0 次或多处命中都退码，自动挡住误改）；同一串多处出现时加 \"--at <件:行>\" 指定那一行。✗ 别为了改 3 行去整件重写（大件必撞 2000 行硬限、且会把无关改动带进去）。" +
	"改用「能按 id 精确取」的读面：先**符号定位**「按名字取，别整件读」——\"zerg code show <件> --symbol <名>\"（只认纯文件名·不带路径通配；只取该文件顶层声明：函数/方法/类型/变量/常量）；整件读硬上限 2000 行，符号定位优先；**一次拿命中行+上下文**用\"zerg code show <件> --match '<正则>' --ctx 5\"（不必先 find，直接给原文带行号）；再取单条全文：\"zerg gap show <GAP id>\"（单条全文、一字不截）、" +
	"\"zerg code show <件>:<行>\"（该行及上下文）、\"zerg gate find <词>\"（按词定位判据）——" +
	"✗ 别拿 ls 一遍遍刷屏，✗ 也别就此放弃。"

// zergCmdDescExamples — ③ 三条起手式（照着发就能跑）
const zergCmdDescExamples = "【三条起手式】① \"zerg help --find 看缺口 --limit 5\"（按说法找命令——不是整页读 help）；" +
	"② \"zerg gap show GAP-20261017-11\"（按 id 取单条全文——不是 ls）；" +
	"③ \"zerg code find 'zergCmdToolDesc' --path core\"（按正则找件与行）。"

// zergCmdDescFinish — ④ 交答案纪律（GAP-20261017-12 的提示词面）
//
// 实测：加了族清单导航后模型**方向全对**（gap show 取到 want → code find → code show，
// 真读到零命中），却以「让我看源码上下文」这类**下一步打算**收尾 ⇒ 用户拿到过程、没拿到交付物。
// 这一段只做**先手引导**（软约束）；硬闸在 loopcore 的 natural 前置闸（同类收尾会被要求重答一次）。
const zergCmdDescFinish = "【任务完成 ⇒ 直接交答案·✗ 不要再调工具】证据够了就停手，正文直接写结论" +
	"（是什么 / 在哪 / 有没有 / 结论）；✗ 写「让我再看…／我打算…／下一步去查…」**不算完成**——" +
	"那是过程不是交付；结论按任务要求给形状。"

// zergCmdToolDesc — zerg 工具描述（对话工具面唯一工具）：硬约束 ＋ 命令树族清单摘要 ＋
// 「先 --find 找命令」纪律 ＋ 三条起手式 ＋ 交答案纪律。
//
// ★ 用 var 而非 const：族清单摘要由 zergCmdFamilies 派生（单一真源），✗ 别在字面量里再手抄一份
// 摘要（手抄一份必然与表脱钩，而脱钩了没有任何判据看得见）。
var zergCmdToolDesc = zergCmdDescBuild()

// zergCmdDescBuild — 拼描述（族数 ＋ 摘要 ＋ 五段：写盘正门 / 先 --find / 起手式 / 交答案）
func zergCmdDescBuild() string {
	return zergCmdDescHead + zergCmdDescWrite +
		"【命令树·族清单（" + fmt.Sprintf("%d", len(zergCmdFamilies)) + " 族 · 括号内＝该族动作数）】" +
		zergCmdFamilySummary() + "。" +
		"（真源 = \"zerg help --json family,actions\"；此表仅供导览，命令树一变就要同步——有单测对拍）" +
		zergCmdDescFindFirst + zergCmdDescExamples +
		zergCmdDescFinish
}

// zergCmdToolProps — zerg 工具参数 schema（command 文本 ｜ argv 数组 —— 二选一，外加 stdin_file / cwd）
//
// ★ GAP-20261101-08：**文本与命令分离**。`command` 仍是「一条文本串」，走切词＋元字符硬闸；
// 新增三枚**结构化**参数直传给 exec（不经切词、不经 shell）：
//
//	argv       字面 argv 数组（首格逐字 zerg）——参数里有空格/引号/分号时用它
//	stdin_file 盘上文件接到子进程 stdin（替代 `cat x |`）
//	cwd        子进程工作目录（替代 `cd d &&`）
func zergCmdToolProps() map[string]any {
	return map[string]any{
		"command": map[string]any{
			"type": "string",
			"description": "一条虫族命令**文本**，首词逐字 zerg（例：zerg version / zerg gap ls --state 仍缺 / " +
				"改仓库内的件 = zerg dev edit（真写三样前置：--proposal ＋ dev_edit 人签批准件 ＋ --confirm=<本机名> --yes））。" +
				"串里**不许**写管道/重定向/串联/命令替换；要喂 stdin / 换目录用 stdin_file / cwd，" +
				"参数里带空格引号分号用 argv（与 command 二选一）",
		},
		"argv": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
			"description": "结构化 argv 数组（首选）：[\"zerg\",\"gap\",\"show\",\"GAP-…\"]。每格**原样**进程序、不经 shell " +
				"⇒ 格内的空格/引号/分号/&& 只是普通字符（搜索词、JSON 补丁、含空格的路径都用它）。与 command 二选一",
		},
		"stdin_file": map[string]any{
			"type": "string",
			"description": "把盘上这个文件**原样**接到子进程 stdin（替代 `cat 文件 | zerg …`——管道必被拒执）；" +
				"相对路径按工作区解析；凭据类路径（.env / id_rsa / credentials…）拒收",
		},
		"cwd": map[string]any{
			"type":        "string",
			"description": "子进程工作目录（替代 `cd 目录 && zerg …`——`&&` 必被拒执）：相对路径按工作区解析，须是已存在目录",
		},
	}
}

// zergCmdVerdict — 执行面硬闸：返回拒执理由（""＝放行）。
//
// fail-closed 三条：① 非空 ② 无禁用元字符 ③ 首词逐字 zerg。
func zergCmdVerdict(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return zergCmdRefusalHead + "（参数 command 不能为空——给一条虫族命令，如 {\"command\":\"zerg version\"}）"
	}
	argv, err := splitZergArgv(s)
	if err != nil {
		return zergCmdRefusalHead + "（" + err.Error() + "）"
	}
	if len(argv) == 0 || argv[0] != ZergCmdWord {
		got := "<空>"
		if len(argv) > 0 {
			got = argv[0]
		}
		// ★ 2026-12-11（GAP-20261211-08）：只拒不给路 ⇒ 模型接着去猜 `zerg dev build` 这种不存在的命令。
		//   拒执尾必须附**可执行的正门**（编译/静态检查/测试各一条），与派单协议-v1.md 的工具段同源。
		return zergCmdRefusalHead + fmt.Sprintf("（首词必须逐字 %q——实得 %q）\n"+
			"  正门（照抄）：编译 `zerg work run --build --pkg <包>` · 静态检查 `zerg work run --vet --pkg <包>` · 跑测试 `zerg work run --test --pkg <包>` —— 别用 go build/go test 直连（首词不是 zerg）",
			ZergCmdWord, got)
	}
	if bad, hint := zergCmdBannedOnRaw(s); bad != "" {
		// ★ 2026-11-23：实测最常踩的是「用 shell 拼文件正文」——`zerg fs write … --content '含反引号/多行'`
		//   一律被这道闸拒（模型随后判定「写不出产物」→ 任务 paused）。拒执要给**可执行的下一步**：
		//   写文件改用结构化工具（内容原样传参，不过 shell）。
		// ★ 2026-12-14：原文案指向 `fs_write` / `fs_patch` **工具名，工具面里根本没有** ⇒ 模型照不着，
		//   判定「写不出产物」后任务 paused（ls-stuck 现场）。改成当前工具面里**可照抄**的虫族命令。
		return zergCmdRefusalHead + fmt.Sprintf("（命中禁用字符 %q——不许管道/重定向/串联/命令替换/多行%s）⇒ 写文件：`zerg fs write <件> --content \"<全文>\" --yes`（正文走参数直传、不过 shell，**可含换行**；超长用 `--content-file <仓外件>` 或 `--content-stdin`）", bad, hint)
	}
	return ""
}

// ── 载荷豁免（GAP-20261029-13）────────────────────────────────────────────────
//
// 病灶：`zergCmdBannedSeqs` 原先扫**整条命令串**，而执行面是 `exec.CommandContext(ctx, bin, argv…)`
// **不经 shell** ⇒ 参数里的 `;` `|` `&` `<` `>` 只是普通字符、没有注入语义。一刀切的真实代价是
// **挡住代码载荷**：`dev edit --replace-inline` 的 JSON 里 `a; b`、`x > 0`、`a && b` 遍地都是
// ⇒ 卵（对话）只能靠父代先备补丁件，自己备不了。
//
// 豁免面（2026-11-07 扩）：`--replace-inline`（dev edit）+ `--replace` / `--content`（fs write）。
// 后两个同样是**数据**：`fs write --replace '[{"old":"a; b","new":"c"}]'` 里的分号是代码内容，
// 被 zergCmdBannedSeqs 挡掉就会出现「改 Go 代码时永远写不进」的死局
// （实测 chat_20261107_202704_71d72f：patch 含 `;` `|` ⇒ 7 次 fs write 全拒）。
// 执行面是 exec.Command 直调、不经 shell ⇒ 这些字符在 argv 里没有注入语义。
const zergCmdPayloadFlag = "--replace-inline"

// zergCmdPayloadFlags —— 所有「值是数据」的旗标（其值免扫 `; | & < >`）。
var zergCmdPayloadFlags = map[string]bool{
	zergCmdPayloadFlag: true,
	"--replace":        true, // fs write 内联补丁（2026-11-07 新增内联形态）
	"--content":        true, // fs write 整件内容
}

// zergCmdAlwaysBanned —— 载荷里也恒禁（不是「shell 元字符」问题，是「JSON 里根本用不到」）。
var zergCmdAlwaysBanned = []string{"$(", "`"}

// zergCmdPayloadAt —— 定位待豁免载荷：返回 (argv 下标, 载荷串, 旗标名, 是否有)。
func zergCmdPayloadAt(argv []string) (int, string, string, bool) {
	for i, a := range argv {
		if zergCmdPayloadFlags[a] && i+1 < len(argv) {
			return i + 1, argv[i+1], a, true
		}
		for f := range zergCmdPayloadFlags {
			if strings.HasPrefix(a, f+"=") {
				return i, strings.TrimPrefix(a, f+"="), f, true
			}
		}
	}
	return -1, "", "", false
}

// zergCmdPayloadLooksPatch —— 载荷是不是合法补丁 JSON（非空数组 · 每格 old 非空）。
func zergCmdPayloadLooksPatch(p string) bool {
	var ops []struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := json.Unmarshal([]byte(p), &ops); err != nil || len(ops) == 0 {
		return false
	}
	for _, op := range ops {
		if strings.TrimSpace(op.Old) == "" {
			return false
		}
	}
	return true
}

// zergCmdBannedInArgv —— 逐 arg 判禁用字符（✗ 不再扫整条串）。
//
//	① 任何 arg 命中 `zergCmdAlwaysBanned`（`$(` / 反引号）或字面换行 ⇒ 拒（载荷也一样）；
//	② 非载荷 arg 命中 `zergCmdBannedSeqs` ⇒ 拒；
//	③ 载荷 arg：合法补丁 JSON ⇒ 免扫 `; | & < >`；非法 ⇒ **退回全扫**（不许"非法就不管"）。
func zergCmdBannedInArgv(argv []string) (string, string) {
	idx, payload, flag, has := zergCmdPayloadAt(argv)
	// ③ 载荷免扫的判据（2026-11-07 扩）：
	//   `--replace-inline` ⇒ 必须是合法补丁 JSON（原口径，防「非法就不管」）；
	//   `--replace` / `--content` ⇒ 值本身就是数据（可能是一整段 Go 代码），不做形状校验，
	//   因为执行面不经 shell，`; | & < >` 在 argv 里没有注入语义。
	payloadOK := has && (flag != zergCmdPayloadFlag || zergCmdPayloadLooksPatch(payload))
	for i, a := range argv {
		// ★ 2026-11-07 终版：载荷 arg **整体免扫**（含反引号 / $( / 字面换行）。
		//   病灶实测（chat_20261107_212508_1e32ff）：要改的 Go 源码里有结构体 tag 的反引号、
		//   有 `;`、JSON 还排成多行 ⇒ 三样全命中「恒禁」，一次都写不进。而执行面是
		//   exec.Command 直调、**不经 shell**，这些字符在 argv 里没有任何注入语义。
		//   非载荷 arg 仍全扫（那里才是「命令串联/重定向」该防的地方）。
		if has && i == idx && payloadOK {
			continue
		}
		for _, bad := range zergCmdAlwaysBanned {
			if strings.Contains(a, bad) {
				return bad, ""
			}
		}
		if strings.ContainsAny(a, "\n\r") {
			return "\n", ""
		}
		for _, bad := range zergCmdBannedSeqs {
			if strings.Contains(a, bad) {
				hint := zergCmdPayloadHint(has, payloadOK)
				if hint == "" && bad == "|" {
					hint = pipeAltHint
				}
				return bad, hint
			}
		}
	}
	return "", ""
}

// pipeAltHint —— `|` 被拒时的**替代写法**（2026-12-07 · Q3a）。
//
// 病灶：判词只说「不豁免」，读方不知道该改成什么 ⇒ 反复试同一条（MD 路两次、LD 曾因此打转 36 轮）。
// 三条都是实测可用的正路：拆两次 / 转义 / 多值命令逐枚给（`code find --pat`）。
const pipeAltHint = "（`|` 会被当管道 ⇒ 三条替代：① 拆成两次调用 ② 写 `\\|` 转义 ③ 多值命令用 `--pat` 逐枚给）"

// zergCmdPayloadHint —— 拒执时补一句：本发里那枚载荷到底算不算合法（人面看得见为什么没豁免）。
func zergCmdPayloadHint(has, ok bool) string {
	if has && !ok {
		return "（`--replace-inline` 载荷不是合法补丁 JSON ⇒ 不豁免）"
	}
	return ""
}

// splitZergArgv — 极简 argv 切分（支持单/双引号与反斜杠转义——✗ 不做变量展开/通配/命令替换）。
// 切不开（引号未闭合）⇒ 报错（由调用方转成拒执，✗ 猜一个切法硬跑）。
func splitZergArgv(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	var quote byte
	inTok := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			switch {
			case c == quote:
				quote = 0
			case c == '\\' && quote == '"' && i+1 < len(s):
				i++
				b.WriteByte(s[i])
			default:
				b.WriteByte(c)
			}
			continue
		}
		switch c {
		case ' ', '\t':
			if inTok {
				out = append(out, b.String())
				b.Reset()
				inTok = false
			}
		case '\'', '"':
			quote = c
			inTok = true
		case '\\':
			if i+1 < len(s) {
				i++
				b.WriteByte(s[i])
				inTok = true
			}
		default:
			b.WriteByte(c)
			inTok = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合（%q）", string(quote))
	}
	if inTok {
		out = append(out, b.String())
	}
	return out, nil
}

// zergBinaryPath — 定位 zerg 可执行件（ZERG_BIN ＞ <工作区>/bin/zerg ＞ PATH）。
// 三态分开：设了却读不到 ⇒ 出声（✗ 静默回落 PATH——那会把「指错」伪装成「跑起来了」）。
// zergChatSessionEnv —— 会话号环境变量名（E0 写面归属）。
const zergChatSessionEnv = "ZERG_CHAT_SESSION"

func zergBinaryPath() (string, error) {
	if v := strings.TrimSpace(os.Getenv("ZERG_BIN")); v != "" {
		if st, err := os.Stat(v); err == nil && !st.IsDir() {
			return v, nil
		}
		return "", fmt.Errorf("ZERG_BIN 指的件不在盘上或不是普通件：%s", v)
	}
	roots := []string{statepath.WorkspaceRoot(), ChatToolsWorkDir, "."}
	for _, root := range roots {
		if root == "" {
			continue
		}
		p := filepath.Join(root, "bin", "zerg")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	if p, err := exec.LookPath(ZergCmdWord); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("找不到 zerg 可执行件（看了 ZERG_BIN、%s/bin/zerg、PATH）——对话只能用虫族命令，没有 CLI 就跑不动",
		statepath.WorkspaceRoot())
}

// ── GAP-20261101-08：文本与命令分离（argv 数组 / 结构化参数直传）───────────────────────────
//
// 病灶（缺口原文手搓两条 · 均 rc=2）：会话面只认一条 `command` **文本串**，模型得把「文本」拼进
// 串里才递得进来 ⇒ 两种最普通的动作全被拒执：
//
//	`cat /tmp/x.go | zerg fs write …`（含管道）· `cd core && go build …`（含 && · 首词非 zerg）
//
// ⇒ 盘上文件喂不进 stdin、工作目录换不了，改件只剩 `--replace` 一条路。
//
// 口径：**文本是数据，不是命令**。三枚结构化参数**直传**给 exec（不经切词、不经 shell）：
//
//	argv       字面 argv 数组（首格逐字 zerg）；每格原样进 execve ⇒ 空格/引号/分号只是字符
//	stdin_file 盘上文件接到子进程 stdin（替代 `cat x |`），字节直传
//	cwd        子进程工作目录（替代 `cd d &&`）
//
// `command` 串仍收（老调用方与模型习惯都在用），**走原来的切词＋元字符硬闸，一个字不放宽**。

// zergCmdArgvMaxArgs — argv 数组格数上限（防一发把环境撑爆；真实命令远不到）
const zergCmdArgvMaxArgs = 256

// zergCmdRefuse — 统一拒执文案（前缀逐字同 zergCmdRefusalHead，括注说明哪一格不合法）。
func zergCmdRefuse(format string, a ...any) ([]string, string) {
	return nil, zergCmdRefusalHead + "（" + fmt.Sprintf(format, a...) + "）"
}

// zergCmdArgvFromArgs — 工具参数 → 待执行 argv（[0] 恒为 "zerg"）。第二个返回值非空即拒执。
//
// 二选一：给了 argv 就不许再给 command（两样都塞 ⇒ 不知该按哪一份判，fail-closed 不受理）。
func zergCmdArgvFromArgs(args map[string]any) ([]string, string) {
	raw, hasArgv := args["argv"]
	hasArgv = hasArgv && raw != nil
	cmdStr := strings.TrimSpace(strArg(args, "command"))
	if hasArgv && cmdStr != "" {
		return zergCmdRefuse("argv 与 command 只给一种（两样都塞 ⇒ 不知按哪份判）")
	}
	if hasArgv {
		return zergCmdArgvFromList(raw)
	}
	if cmdStr == "" {
		return zergCmdRefuse("command / argv 不能都空——给一条虫族命令，如 {\"command\":\"zerg version\"}" +
			" 或 {\"argv\":[\"zerg\",\"version\"]}")
	}
	if why := zergCmdVerdict(cmdStr); why != "" {
		return nil, why
	}
	argv, err := splitZergArgv(cmdStr)
	if err != nil { // verdict 已挡过——这里只是 fail-closed 兜底
		return zergCmdRefuse("%s", err.Error())
	}
	return argv, ""
}

// zergCmdArgvFromList — 结构化 argv 逐格校验：**只判形态**（字符串 / 首格 / NUL / 格数）。
//
// ★ 特意**不判** `; | & < > ' "`：这些字符进了 execve 就是普通字节，没有解释语义——
// 一刀切恰是 GAP-20261101-08 的病根（文本当命令 ≒ 命令当文本，两头都是把数据当命令看）。
func zergCmdArgvFromList(v any) ([]string, string) {
	var out []string
	switch t := v.(type) {
	case []string:
		out = append(out, t...)
	case []any:
		for i, it := range t {
			s, ok := it.(string)
			if !ok {
				return zergCmdRefuse("argv 第 %d 格不是字符串（实得 %T）——argv 必须是字符串数组", i, it)
			}
			out = append(out, s)
		}
	default:
		// ★ 2026-11-08（GAP：chat_20261108_023859_76a39f 实测）：模型把**数组的 JSON 字符串**
		// （形如 "[\"zerg\",\"code\",\"show\"]"）填进 argv —— 无歧义，按数组解析，✗ 不判失败。
		// 这条不是「猜着改坏形态」：字符串内容本身就是合法 JSON 数组，解析结果唯一。
		if s, ok := v.(string); ok {
			trimmed := strings.TrimSpace(s)
			if strings.HasPrefix(trimmed, "[") {
				var decoded []any
				if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
					return zergCmdArgvFromList(decoded)
				}
			}
			return zergCmdRefuse("argv 必须是**数组**（如 [\"zerg\",\"gap\",\"ls\"]），实得 string。"+
				"你传的是「整个数组的 JSON 字符串」——去掉最外层那对引号、让 argv 的值直接就是数组；"+
				"若内容是非法 JSON 也照此形态重写。实得内容：%.120s", s)
		}
		return zergCmdRefuse("argv 必须是**数组**（如 [\"zerg\",\"gap\",\"ls\"]），实得 %T——"+
			"✗ 别传字符串、✗ 别传对象；argv 的值要直接是一个字符串数组", v)
	}
	if len(out) == 0 {
		return zergCmdRefuse("argv 是空数组——至少 [\"zerg\", <动作>]")
	}
	if len(out) > zergCmdArgvMaxArgs {
		return zergCmdRefuse("argv 有 %d 格，超过上限 %d", len(out), zergCmdArgvMaxArgs)
	}
	for i, s := range out {
		if strings.IndexByte(s, 0) >= 0 {
			return zergCmdRefuse("argv 第 %d 格含 NUL 字节（不是合法 argv）", i)
		}
	}
	if out[0] != ZergCmdWord {
		return zergCmdRefuse("argv 首格必须逐字 %q——实得 %q", ZergCmdWord, out[0])
	}
	return out, ""
}

// zergCmdStdinMaxBytes — stdin_file 上限（8 MiB：够喂补丁/脚本，不许一发把内存吃穿）
const zergCmdStdinMaxBytes = 8 << 20

// zergCmdStdin — 结构化 stdin：盘上文件**按字节原样**接给子进程（替代 `cat x | zerg …`）。
//
// 文件里的 `$(` / 反引号 / `;` 只是数据，永不解释（这正是本缺口要的「文本与命令分离」）。
// 凭据类路径（.env / id_rsa / credentials…）一律拒——与命令面同一把尺子。
func zergCmdStdin(args map[string]any, workDir string) ([]byte, string) {
	p := strings.TrimSpace(strArg(args, "stdin_file"))
	if p == "" {
		return nil, ""
	}
	if label := credentialClassHit(p); label != "" {
		return nil, zergCmdRefusalHead + "（stdin_file 命中凭据类路径「" + label + "」——凭据原件不进命令面）"
	}
	full, err := resolvePath(p, workDir)
	if err != nil {
		return nil, zergCmdRefusalHead + "（stdin_file " + err.Error() + "）"
	}
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return nil, zergCmdRefusalHead + "（stdin_file 不是盘上的普通件：" + full + "）"
	}
	if st.Size() > zergCmdStdinMaxBytes {
		return nil, zergCmdRefusalHead + fmt.Sprintf("（stdin_file %d 字节，超过上限 %d）", st.Size(), zergCmdStdinMaxBytes)
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return nil, zergCmdRefusalHead + "（stdin_file 读不了：" + err.Error() + "）"
	}
	return b, ""
}

// zergCmdCwd — 结构化工作目录（替代 `cd d && zerg …`）：须是已存在目录；相对路径按 workDir 解析。
func zergCmdCwd(args map[string]any, workDir string) (string, string) {
	p := strings.TrimSpace(strArg(args, "cwd"))
	if p == "" {
		// ★ 2026-12-12（三路实测 · lane A/B/D 全卡在这）：模型不给 cwd 时**默认就用工作区**。
		//   留空 ⇒ 子进程继承主控的 cwd（`~/00Zerg`）⇒ 立刻被「cwd 路径不在工作区」
		//   闸拒执：任务树明明建好了（~/zerg-wt/task-…），却一步都跑不动，trace 事件恒 0。
		if strings.TrimSpace(workDir) != "" {
			return workDir, ""
		}
		return "", ""
	}
	full, err := resolvePath(p, workDir)
	if err != nil {
		return "", zergCmdRefusalHead + "（cwd " + err.Error() + "）"
	}
	st, err := os.Stat(full)
	if err != nil || !st.IsDir() {
		return "", zergCmdRefusalHead + "（cwd 不是盘上的目录：" + full + "）"
	}
	return full, ""
}

// ChatZergCommand — zerg 工具执行器（先硬闸，再 argv 直传；✗ 不经 shell / sh -c）。
//
// 返回形如 "rc=0\n--- stdout ---\n…"（rc 逐字给模型看——成功与失败都回 rc）。
func ChatZergCommand(args map[string]any, workDir string) (string, error) {
	argv, why := zergCmdArgvFromArgs(args)
	if why != "" {
		// ★ 2026-10-31（诊断探针 · 不改判定）：拒执时留一行**原文**。
		//   为什么需要它：小模型写坏的命令到底长什么样（尾巴漏引号 / 整体被引号包住 / 掉前缀），
		//   三种形态对应完全不同的修法，只看「引号未闭合」这句结论无法定因。
		//   ✗ 它只记不发：判定一条不改，拒执照旧。
		log.Printf("[zergcmd] 拒执原文=%q argv=%v 原因=%s", strings.TrimSpace(strArg(args, "command")), args["argv"], why)
		return "", errors.New(why)
	}
	stdinData, why := zergCmdStdin(args, workDir)
	if why != "" {
		log.Printf("[zergcmd] 拒执 stdin_file=%q 原因=%s", strArg(args, "stdin_file"), why)
		return "", errors.New(why)
	}
	cwd, why := zergCmdCwd(args, workDir)
	if why != "" {
		log.Printf("[zergcmd] 拒执 cwd=%q 原因=%s", strArg(args, "cwd"), why)
		return "", errors.New(why)
	}
	bin, err := zergBinaryPath()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), zergCmdTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, bin, argv[1:]...)
	// ★ GAP-20261101-08：结构化 stdin —— 文件字节直传，✗ 不经 `cat |`（管道本就拒执）。
	if stdinData != nil {
		c.Stdin = bytes.NewReader(stdinData)
	}
	// ★ E0：会话号灌给子进程（写面据此归属）—— 不进 argv、不进日志。
	if sid, _ := args["_session_id"].(string); sid != "" {
		c.Env = append(os.Environ(), zergChatSessionEnv+"="+sid)
	}
	if cwd != "" { // ★ GAP-20261101-08：结构化工作目录（✗ 不再要求 `cd d && …`）
		c.Dir = cwd
	} else if workDir != "" {
		c.Dir = workDir
	}
	var stdout, stderr strings.Builder
	c.Stdout = &stdout
	c.Stderr = &stderr
	runErr := c.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s（超时 %s——虫族命令跑太久）", zergCmdRefusalHead, zergCmdTimeout)
	}
	rc := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			rc = ee.ExitCode()
		} else {
			return "", fmt.Errorf("zerg 命令跑不起来（%s）：%w", bin, runErr)
		}
	}
	execID := zergNewExecID()
	// ★ L22 / T8：技能使用台账记账（口径与局限逐条写在 chat_skill_usage_wire.go 文件头）。
	//   位置钉在这里的理由：① 这是**唯一**知道「真 argv + 真退出码」的一格（rc 刚由
	//   `ee.ExitCode()` 落定，不是猜的）；② 在回包拼装**之前** ⇒ 记账失败（无返回值，只 log）
	//   在结构上不可能改动 rc / stdout / 凭据行 ⇒ 命令结果一个字节不受影响。
	//   对话面自己不读 SKILL.md（skill_load 已撤），技能只走 `zerg skill ls` / `show <名>` 两条，
	//   所以这里是对话侧唯一的技能使用观测点。
	RecordSkillCommandUsage(argv, rc)

	// ★ GAP-20261030-03（2026-11-04）：**回执签名**。签名覆盖面见 `ExecReceiptCanonical`
	// （tool / argv_sha256 / rc / stdout_sha256 / exec_id / signed_at，固定顺序）。
	// `stdout_sha256` 取**完整** stdout（截断前）—— 截断只影响模型看到的显示面，不影响凭据的口径。
	stdoutSHA := sha256HexOf(stdout.String())
	// ★ D01（2026-11-06）：**显式点名要全文**的命令真不裁（`chat show … --full` / `… --json …`）。
	//   病灶：`--full` 只在 CLI 里放开了人面 1200 字符的截断，回包仍撞本层的 8000 字符窗
	//   ⇒ 实测看到的是「只有前 8000 字符 / 共 10465 字符」，那句「看全：加 --full」等于撒谎。
	//   口径：8000 窗保护的是「顺手捞一眼」；`--full`/`--json` 是**显式**要全文 ⇒ 必须真给全，
	//   否则该旗标就是撒谎。要「不怕大」的路另有一条：`chat show … --out <件>` 落盘（回报路径 + 字节数）。
	clipLimit := zergCmdOutLimitNow()
	if zergCmdVerbatimRead(argv) {
		clipLimit = 0 // 0 = 不裁
	}
	// 正文（`--- stdout ---` 之后的一切）先成串：签名行要插在它**之前**，而 sha 要覆盖到 stderr 段。
	var body strings.Builder
	body.WriteString("--- stdout ---\n")
	body.WriteString(zergClipAtSpill(stdout.String(), clipLimit, execID, "stdout"))
	if s := strings.TrimRight(stderr.String(), "\n"); s != "" {
		body.WriteString("\n--- stderr ---\n")
		body.WriteString(zergClipAtSpill(s, clipLimit, execID, "stderr"))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "rc=%d\n", rc)
	// ★ GAP-20261018-25：凭据行放在 rc 之后 —— 输出**必须以 rc=N 开头**是既有契约
	// （TestChatZergToolRunsVersion 逐字断言），凭据只做增量、不抢首位。
	fmt.Fprintf(&b, "[EXEC %s] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它，没带即视为未取证（下一行 [SIG] 是内核的签名，引用时也一并原样带上 —— 缺了它，验签面只能判 unsigned）\n", execID)
	// ★ GAP-20261030-03：签名行紧随凭据行（**只增一行**，上面的格式一个字节不动）。
	// 签不出来（密钥目录写不了等）⇒ **不出签名行**并由调用面记一行日志：该回执在验签面
	// 就是 `unsigned`（显式可辨），✗ 绝不拿空密钥/假 sig 凑一个「看起来签了」的样子。
	if sigLine, sigErr := ExecReceiptSigLine(ZergCmdToolName, argv, rc, stdoutSHA, execID, time.Now()); sigErr == nil {
		b.WriteString(sigLine)
		b.WriteString("\n")
	} else {
		log.Printf("[zergcmd] 回执签名不可用（本次回执按 unsigned 呈现）：%v", sigErr)
	}
	b.WriteString(body.String())
	return b.String(), nil
}

// zergClip — 按**字符**截断（✗ 按字节切会把中文切坏——回给模型的 JSON 会变 U+FFFD）。
//
// GAP-20261017-11：截断时**必须**在尾部点名「换哪条命令」，✗ 不能只报一句「已截断」——
// 实测（会话 chat_20261017_151842_e25e6e）模型拿到被截断的 `zerg gap ls` 之后就放弃了
// （推理原文「The output was truncated and didn't show the specific gap I'm looking for.
// I need to filter the results.」），因为它不知道还有按 id 精确取的一字不截读面。
// 提示文案见 zergCmdClipNote（含原样字节数——让模型自己判断该换读面还是收窄条件）。
func zergClip(s string) string { return zergClipAt(s, zergCmdOutLimitNow()) }

// zergClipAt —— 按**给定**上限裁（`limit <= 0` ⇒ **不裁**：显式要全文的那一档，见 `zergCmdVerbatimRead`）。
//
// 为什么要把上限收成参数：`--full` 档先前只能改「人面 1200 字符」那一层，回包穿过本层时照样撞
// 8000 窗 ⇒ 模型的 `--full` 是空话（D01）。裁与不裁是**调用方**的决定，函数只管照做。
func zergClipAt(s string, limit int) string {
	s = strings.TrimRight(s, "\n")
	if limit <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	// ★ GAP-20261019-10：提示**前置**。实测（2026-10-19 17:31 · 门登记核对）模型拿到 25168 字节
	// 输出的前 8000 字符后，**没读尾部提示**，直接对残片下「四条都不在」的结论。
	// ⇒ 把最要紧的一句放开头：这份结果不完整、不能拿来做计数或「有没有」的判断。
	// 尾部原文提示**保留**（GAP-20261017-11 / GAP-20261018-09 的读面指引一字不动）。
	return fmt.Sprintf("【⚠ 输出**不完整**：只有前 %d 字符 / 共 %d 字符（%d 字节）——"+
		"**不能**用这份残片做「计数」或「有没有」的结论，要么换能按 id 精确取的子命令，要么收窄条件重跑】\n",
		limit, len(r), len(s)) +
		string(r[:limit]) + "\n…" + zergCmdClipNote(len(s), len(r), limit)
}

// zergClipAtSpill —— 截断时**把全文落盘**并在残片提示里给路径（2026-11-21）。
//
// 病：残片只写「共 17804 字符」，模型想读全只能换命令重跑；实测多路对话因此空转，
// 甚至拿残片下「有没有」的结论。落点选 `~/.zerg/state/chat-out/`（`fs read` 的允许根之一），
// 于是模型能 `zerg fs read <该路径>` 分段取全文，不必重跑。
// 落盘失败**不影响回包**（照旧只给残片，并在提示里写明「落盘失败」），✗ 不许因为写不了盘就让工具报错。
func zergClipAtSpill(s string, limit int, execID, tag string) string {
	s = strings.TrimRight(s, "\n")
	if limit <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	spillPath, spillErr := spillChatOutput(execID, tag, s)
	head := fmt.Sprintf("【⚠ 输出**不完整**：只有前 %d 字符 / 共 %d 字符（%d 字节）——"+
		"**不能**用这份残片做「计数」或「有没有」的结论】\n", limit, len(r), len(s))
	if spillErr == "" {
		// ★ GAP-20261127-05（2026-11-28 重开后的修法）：**给到行的命令，不给概念**。
		//
		// 病灶实测（三次）：模型拿到「用 `zerg fs read <路径>` 分段取」这句话**不会走** ——
		// live-A/B/C 三路都在这卡死（清单 500 行被 8000 窗反复截断，预算烧光、0 写盘）。
		// 它不缺「知道有个办法」，缺「现在该敲哪一行」。
		// ⇒ 这里直接算出**分段数与第一段的具体 argv**；并明说「再撞一次同一个窗」，
		//   否则它会拿 `zerg fs read <全路径>` 一次读全 ⇒ 又撞 8000 窗 ⇒ 又回到原点。
		// ★ 用**行**不用字符：`fs read --offset` 的单位是行，而本层截断单位是字符
		//   ⇒ 直接给 `--offset 8000` 是错的（会把行号当字符用）。
		totalLines := strings.Count(s, "\n") + 1
		const segLines = 200
		segs := (totalLines + segLines - 1) / segLines
		if segs < 1 {
			segs = 1
		}
		head += fmt.Sprintf("【全文已落 %s（%d 字节 · %d 行）】\n", spillPath, len(s), totalLines)
		head += fmt.Sprintf("【✗ 别拿 `zerg fs read %s` 一次读全 —— 会再撞同一个 8000 窗】\n", spillPath)
		head += fmt.Sprintf("【下一条直接跑（第 1/%d 段）：zerg fs read %s --offset 1 --limit %d】\n",
			segs, spillPath, segLines)
		if segs > 1 {
			head += fmt.Sprintf("【读完接第 2 段：--offset %d --limit %d …（共 %d 段）】\n",
				segLines+1, segLines, segs)
		}
	} else {
		head += fmt.Sprintf("【全文落盘失败（%s）⇒ 只能换更窄的命令重跑】\n", spillErr)
	}
	return head + string(r[:limit]) + "\n…" + zergCmdClipNote(len(s), len(r), limit)
}

// spillChatOutput —— 把全文写进 `~/.zerg/state/chat-out/<execID>-<tag>.txt`，回（路径，错误串）。
func spillChatOutput(execID, tag, body string) (string, string) {
	if execID == "" {
		execID = "noexec"
	}
	dir := filepath.Join(statepath.Dir(), "chat-out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err.Error()
	}
	p := filepath.Join(dir, execID+"-"+tag+".txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return "", err.Error()
	}
	return p, ""
}

// zergCmdVerbatimRead —— 这条命令是不是**显式点名要全文**（D01 的唯一判定口）。
//
// 只认两种形状，逐字（✗ 不看子串、✗ 不做前缀宽松匹配）：
//
//	`zerg chat show … --full`   —— 人面「逐字全给」档（CLI 侧 cmdChatShow 的同名旗标）；
//	`zerg chat show … --json …` —— 机器面「恒不裁」档（`chatShowFields` 的口径早就这么写）。
//
// 为什么不给别的命令开口子：8000 窗是为「顺手捞一眼」设的（`zerg help` 一次 82KB）；
// 只有这两枚旗标是**调用方明确说**「我要原文」。其余命令要全文走各自的精确读面
// （`gap show` / `code show` / `fs read --out`），✗ 不靠放大窗。
func zergCmdVerbatimRead(argv []string) bool {
	// argv[0] 恒为 `zerg`（`zergCmdArgvFromArgs` 已钉死首词）。
	if len(argv) < 3 || argv[1] != "chat" || argv[2] != "show" {
		return false
	}
	for _, a := range argv[3:] {
		if a == "--full" || a == "--json" || strings.HasPrefix(a, "--json=") {
			return true
		}
	}
	return false
}

// zergCmdClipNote — 截断提示（原样字节数 / 字符数 ＋ 「改用能按 id 精确取的子命令」）。
//
// 措辞三条：① 说清「截断的是显示、不是命令失败」（✗ 别让模型以为命令坏了）；
// ② 给两条**真存在**的精确读面（gap show / code show）＋一条定位面（help <族>）；
// ③ 明确「别拿 ls 刷屏、别放弃」——这正是那次会话里模型停下的原因。
//
// ★ GAP-20261018-09（2026-10-18）第四条：**改件不必读全文**。病灶是「`fs write` 整件覆盖 ⇒
// 要先拿到全文」＋「读面两层截断」互相锁死：19265 字节的真件只取得到约 8KB，模型判对了、
// `--dry-run` 也说可写，却拼不出「完整原文 + 只改一行」⇒ 停手不写、门禁仍红。
// ⇒ 截断提示里必须点名 `fs write --replace <补丁件>`（定点替换：每格 `old` 恰好命中 1 次），
// 让模型看见「这条路不用读全文」，而不是继续按 `--offset` 一窗窗拼。
func zergCmdClipNote(bytesN, runesN, limit int) string {
	return fmt.Sprintf("（输出已截断，共 %d 字节 / %d 字符；只回了前 %d 字符。"+
		"要找单条目请用能按 id 精确取的子命令：`zerg gap show <GAP id>`（单条全文、一字不截）、"+
		"`zerg code show <件>:<行>`（单行）或 `zerg code show <件>:<起>-<止>`（区间 · **起止之间是连字符**，"+
		"写成 `件:起:止` 会读不到）、`zerg gate find <词>`；不确定某条命令叫什么先 `zerg help --find <词>`（✗ 别整页读 help），已知族再 `zerg help <族>`。"+
		"要读**会话全文**用 `zerg chat show <id> --limit <条数> --full`（本层**真不裁**）、"+
		"再大的会话用 `zerg chat show <id> --out <件>`（落盘并回报路径 + 字节数，✗ 不占上下文）。"+
		"读**整件码/文档**同一条路：`zerg code show <件> --full`（长行不裁）+"+
		"`--out <件>`（逐字节落盘 · 只回路径＋字节数）⇒ 再 `zerg code show <件> --offset N --limit M --full` 分段读。"+
		"★ 要**改**件也**不必读全文**：`zerg fs write <件> --replace <补丁件> --yes`（补丁件 = "+
		"`[{\"old\":…,\"new\":…}]` · 每格 `old` 在件里**恰好命中 1 次** ⇒ 定点改，其余字节一个不动）"+
		"—— ✗ 别为了改一行去按 --offset 一窗窗把全文拼回来。"+
		"✗ 别拿 ls 一遍遍刷屏，✗ 也别放弃）", bytesN, runesN, limit)
}

// ── 载荷豁免 v2（GAP-20261029-13 · 只增不删）────────────────────────────────────
//
// ★ 为什么有 v2：v1 从 **argv** 取载荷，而 `splitZergArgv` 把 `"`/`'` 当**引号字符并吃掉**
// ⇒ JSON 里的 `"old"` 到 argv 里已成 `old`，载荷必然解析失败（判据当场红）。豁免面只能落在**原始串**上。
// ★ 为什么另起名字而不改 v1：`dev edit` 的影响钩子把「符号级删」判**必拦**（R28 分档表第 1 行）
// ⇒ 想改口径就只能**加**新符号，旧的那两个（zergCmdPayloadAt / zergCmdBannedInArgv）留原地不动。

// zergCmdPayloadSpan —— 在原始命令串里定位待豁免载荷的区间 [start,end)。
// 认 `--replace-inline=<载荷>` / `--replace-inline <载荷>`，载荷可有 `'…'` / `"…"` 包裹（取引号内部，可含空格），
// 也可裸串（取到下一个空白）。左侧要求前面是空白或串首（防 `--replace-inline-x` 误命中）。
func zergCmdPayloadSpan(s string) (int, int, bool) {
	flag := zergCmdPayloadFlag
	for i := 0; i+len(flag) <= len(s); i++ {
		if !strings.HasPrefix(s[i:], flag) {
			continue
		}
		if i > 0 {
			if c := s[i-1]; c != ' ' && c != '\t' {
				continue
			}
		}
		j := i + len(flag)
		if j < len(s) && s[j] != '=' && s[j] != ' ' && s[j] != '\t' {
			continue
		}
		if j < len(s) && s[j] == '=' {
			j++
		} else {
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
		}
		if j >= len(s) {
			return 0, 0, false
		}
		start := j
		var quote byte
		if c := s[j]; c == '\'' || c == '"' {
			quote, start = c, j+1
			j++
		}
		for ; j < len(s); j++ {
			c := s[j]
			if quote != 0 {
				if c == quote {
					return start, j, true
				}
				continue
			}
			if c == ' ' || c == '\t' {
				break
			}
		}
		return start, j, true
	}
	return 0, 0, false
}

// zergCmdSegVerdict —— 单段禁用判定（`$(`/反引号/换行/`zergCmdBannedSeqs`）。抽出为包级，
// 供「正文载荷」分支与原有全串分支共用，避免两份口径漂移。
func zergCmdSegVerdict(seg string) string {
	for _, bad := range zergCmdAlwaysBanned {
		if strings.Contains(seg, bad) {
			return bad
		}
	}
	if strings.ContainsAny(seg, "\n\r") {
		return "\\n"
	}
	for _, bad := range zergCmdBannedSeqs {
		if strings.Contains(seg, bad) {
			return bad
		}
	}
	return ""
}

// zergCmdContentSpan —— `fs write --content` 的正文载荷区间（2026-12-14 实测事故）。
//
// 病灶：`ls-stuck` 任务三次续跑、21 次调用 **0 次写盘**，唯一一次写尝试被「含换行/`|` 拒执」
// 打回 —— 而步 3 判据正是 `test -f <测试件>`。多行测试件因此**没有任何合法写入口**。
// 正文是 argv 直传（`exec.CommandContext` 不经 shell）⇒ 换行、`|`、`;` 在正文里没有注入语义，
// 按「补丁载荷」同例豁免；`$(` 与反引号仍**恒禁**（命令替换在别处仍是真风险）。
func zergCmdContentSpan(s string) (int, int, bool) {
	// ★ 2026-12-14（Mr2109 · S1）：`zerg work run --cmd "<shell>"` 的 —— 与 fs write --content 同性质：
	//   值是数据（整条 shell 正文），执行面同样是 exec.Command 直调 argv、不经外层 shell。
	flag := ""
	switch {
	case strings.Contains(s, "fs write") && strings.Contains(s, " --content"):
		flag = " --content"
	case strings.Contains(s, "work run") && strings.Contains(s, " --cmd"):
		flag = " --cmd"
	default:
		return 0, 0, false
	}
	i := strings.Index(s, flag)
	if i < 0 {
		return 0, 0, false
	}
	j := i + len(flag)
	if j < len(s) && s[j] != '=' && s[j] != ' ' && s[j] != '\t' {
		return 0, 0, false
	}
	if j < len(s) && s[j] == '=' {
		j++
	} else {
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
	}
	if j >= len(s) {
		return 0, 0, false
	}
	start := j
	var quote byte
	if c := s[j]; c == '\'' || c == '"' {
		quote, start = c, j+1
		j++
	}
	for ; j < len(s); j++ {
		if quote != 0 {
			// ★ 2026-12-14（S2）：引号内允许反斜杠转义 —— 否则正文里的 `\"` 会被当成正文结束，
			//   余下的换行落到 span 外 ⇒ 整条命令被拒（模型报「多行 fs write 被拒」）。
			if s[j] == '\\' && j+1 < len(s) {
				j++
				continue
			}
			if s[j] == quote {
				return start, j, true
			}
			continue
		}
	}
	return start, len(s), true
}

// zergCmdBannedOnRaw —— 在**原始命令串**上判禁用字符，只豁免「合法补丁载荷」那一段。
//
//	① `$(` / 反引号 / 字面换行 ⇒ **任何位置恒禁**（载荷里也一样）；
//	② 载荷之外任一片段命中 `zergCmdBannedSeqs` ⇒ 拒；
//	③ 载荷是合法补丁 JSON（非空 `[{old,new}]`）⇒ 免扫 `; | & < >`；非法 ⇒ **退回全扫**。
//
// 返回（命中的字符 · 人面补一句为什么没豁免）。
func zergCmdBannedOnRaw(s string) (string, string) {
	// ★ `fs write --content` 正文：先按载荷豁免（换行/`|`/`;` 在正文里没有注入语义）
	if cs, ce, ok := zergCmdContentSpan(s); ok {
		if bad := zergCmdSegVerdict(s[:cs]); bad != "" {
			return bad, ""
		}
		// ★ 2026-12-14（Mr2109 实测 · S2）：`fs write --content` 的正文里 `$(` / 反引号
		//   也**放行** —— 执行面是 exec.Command 直调 argv、不经 shell，这些字符在参数里
		//   没有注入语义；而 Go 代码里反引号（结构体 tag）、`$(`（正文字面量）遍地都是，
		//   原有「正文里恒禁」规则会让模型永远写不进带 tag 的代码（实测报「多行 fs write 被拒」）。
		if bad := zergCmdSegVerdict(s[ce:]); bad != "" {
			return bad, ""
		}
		return "", ""
	}
	segVerdict := zergCmdSegVerdict
	start, end, has := zergCmdPayloadSpan(s)
	if !has {
		return segVerdict(s), ""
	}
	payload := s[start:end]
	payloadOK := zergCmdPayloadLooksPatch(payload)
	hint := ""
	if !payloadOK {
		hint = "（`--replace-inline` 载荷不是合法补丁 JSON ⇒ 不豁免）"
	} else {
		hint = "（载荷已豁免，但反引号 / $( / 换行恒禁）"
	}
	if bad := segVerdict(s[:start]); bad != "" {
		return bad, hint
	}
	for _, bad := range zergCmdAlwaysBanned {
		if strings.Contains(payload, bad) {
			return bad, ""
		}
	}
	if strings.ContainsAny(payload, "\n\r") {
		return "\\n", ""
	}
	if !payloadOK {
		if bad := segVerdict(payload); bad != "" {
			return bad, hint
		}
	}
	if bad := segVerdict(s[end:]); bad != "" {
		return bad, hint
	}
	return "", ""
}
