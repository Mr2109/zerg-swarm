package main

// helpfind_index_cmd.go —— `zerg help --index`：族级索引（一行一族 · 两级命令发现的第一级）。
//
// ★ 本件是**包 A（本版只发）的全部实现**，纪律三条：
//
//	① **零依赖**：族名 / 条数 / 总数全部现算自 `catalog()`；62 条族说明是**编译期常量**
//	   （`hfIndexFamDesc`，与 `~/.zerg/state/family-desc-20261026.tsv` 派生的
//	   `helpfind_famdesc.tsv` 逐字同源）—— **不读任何数据件、不读用户状态目录、不落盘、不缓存**。
//	   理由：这一面是「新机器上第一个要用的命令」，它不能因为部署缺件而退化成「不给结论」。
//	② **空结果闸**：树里一族都算不出来（或命令总数为 0）⇒ 退 2 ＋ 判词，**不印空表头**
//	   （「0 族 · 0 条命令」长得像一份正常答案，会把「取数失败」读成「这套命令面什么都没有」）。
//	③ **本版不认识的旗标一律不登记**：`--find` / `--depth` 不解析、不进 `kv`、不进用法串
//	   ⇒ 真给它们走既有 dispatch 收口，逐字退 2「未知旗标」。**不做半套**（不挂一个永远退 2 的壳）。
//
// 逐行格式（**写死** · `TestHFIndexSurfaceShape` 用正则与计数钉住）：
//
//	头：zerg help --index —— 族级索引（62 族 · 305 条命令）
//	行：`  <族名>  <N> 条  <一行说明>`（族名按最长者左对齐）
//	脚：（逐族 `zerg help <族名>` 列该族全部动作 · 全量 `zerg help --all` 看全部条目的用法）
//	指路：按说法找命令：`zerg help --find <词>`（按关键词搜整条命令树）
//
// 退码：0 正常 · 2 用法错（`--index` 与 `--all` / `--json` / 位置参数 / 未上户口的 `--find`·`--depth`
// 同给，四处一个模板且必点名冲突的两个旗标 · 空结果闸）。

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// hfIndexFamDesc —— 62 族的一行说明（编译期常量 · 与数据真源逐字同源 · 单向：数据 → 本表）。
//
// ★ 为什么是常量而不是嵌入件：本面**零依赖**（见件头 ①）。加族时本表缺一行 ⇒ 渲染落
// `hfIndexDescFallback` 并在 stderr 明告（**不静默**、也不因此退 2 —— 索引本身仍然成立）。
var hfIndexFamDesc = map[string]string{
	// 2026-12-07：failures 族入索引（失败事实的读取面 = `zerg failures ls`）
	"failures": "失败事实：列账（按 kind/subject/时间收窄）、去重折叠、坏行计数 —— 只读，真源 <状态目录>/zerg-failures.jsonl",
	// 2026-11-26：worktree 族（只读面 + 合流面）入索引
	"worktree":   "工作树隔离：ls/diff 只读看树，merge 把会话工作树合回主干（人签）",
	"search":     "全设备搜索：files 按名（mac 走 Spotlight 索引）/ content 按内容（rg 优先）；超预算说「未扫完」不给结论",
	"agent":      "管子端机器：列有哪些机器、几台、某台什么状态什么情况、活没活着、装…",
	"ai":         "跟模型说话：向茧内 AI 通道发一条或多条请求、批量跑、看逐跳耗时",
	"api":        "起 REST 接口服务、列接口清单和路径表、看能力面、看接口用法",
	"apply":      "执行一份意图件：按 schema→引用→干跑→人在环四层校验后照单执行",
	"approve":    "管批准件：生成操作员密钥、人签一份新批准、看清单详情、撤销或换授权范围…",
	"archive":    "归档与校验和：一批件算 sha256、按 BagIt 出三件套…",
	"ask":        "问一次模型推理、不进任务队列",
	"atlas":      "看代码图谱：概览节点边、按符号看定义引用调用方、找死码候选",
	"audit":      "审计：比工作树改动和审计行覆盖没覆盖、逐件 sha256…",
	"build":      "构建制品与发布包、看制品清单和身份签名态、构建身份体检、茧壁构建",
	"calib":      "标定线：看标定脚本清单与详情、跑一支标定脚本",
	"chat":       "开会话聊天：起新对话、发消息、插话打断、读历史、给会话起别名、删会话",
	"ci":         "看公开面 CI 是否全绿（逐名 success、skipped=0…",
	"cocoon":     "起茧当沙箱并在里面执行命令、把茧绑到卵、打看验传卵包、看茧状态与日志…",
	"code":       "在码里找东西：找一段字符串在哪、看某一行、反查函数谁调用…",
	"compat":     "跨版本状态文件兼容：体检能不能升、列状态文件清单与 schema…",
	"config":     "热加载主控配置（先校验失败回滚）",
	"context":    "管上下文档位：看档位名册、按 id 取回被卸载的原文、看卸载统计…",
	"core":       "管主控进程：起停重启、看状态负载进程日志、重载配置、守护清单…",
	"deploy":     "把意图件发布到机群并回读",
	"dev":        "开发改动通道：受控改件、跑候选构建测试类型检查、立提案…",
	"doc":        "管文档：生成 TOOLS/INDEX 索引、同步知识库、构建文档站…",
	"doctor":     "环境体检：本机自检、看本机守护进程、逐项体检目标机（版本端口模型磁盘）",
	"egg":        "管卵（模型包）：列看体检某一枚、复制展开、回收空间、签名、钉住到机器…",
	"eval":       "评测：看评测清单与逐件归属、跑一支评测脚本、批量全量跑",
	"find":       "按名字片段在仓内找文件，给相对路径大小时间",
	"fleet":      "看机群：部署拓扑、名册与投影对拍、生成投影、查机群日志",
	"flow":       "计划链追加：在父件末尾加步、落成新的 revision 件（父件一个字节不动）",
	"fs":         "直接读写文件：读一件、写或追加、列没纳管的文件、跑一条白名单命令",
	"job":        "后台任务通道：提交一条命令到后台跑（立刻回 job id）、查状态、取输出与退码 —— 不受对话轮次超时约束",
	"ledger":     "待签账：把「该做而未做、且须人拍」的事记成一条，带 need/how/blocks/due 四段，可按逾期筛",
	"work":       "对话的工程原语：按窗口读件、跑候选构建与测试、看工作树改动、按会话记录回退改动",
	"patch":      "造补丁件：锚点+新片段 → fs write --replace 可用的补丁（锚点须恰好命中 1 次）",
	"gap":        "记缺口和想法：新建一条欠账、派给卵、改状态归属判据、批量关闭…",
	"gate":       "跑门禁：看跑到哪一步、过没过、耗时多少、卡死的门怎么回收、负例矩阵…",
	"gateway":    "网关：看或重置断路开关（熔断）、看网关侧模型面",
	"help":       "看帮助与用法、导出命令树 markdown",
	"impact":     "看改一处会牵动谁（波纹卡片）",
	"isolate-ro": "建只读隔离副本在别处试，逐件 sha256 验没碰真仓",
	"itask":      "管内部定时任务：看有哪些、多久跑一次、自动开关、手动立刻跑一次、起停引擎",
	"ls-face":    "件名统一出口，给逐字节真文件名",
	"mcp":        "起虫族控制面 MCP server（stdio，8 个工具）",
	"memory":     "管长期记忆：列条目、看原文、追加一条、按 id 删掉（写入 D2 · 缺 --yes 只干跑）",
	"metrics":    "把四类读数归一成可比排序，回答该改哪",
	"model":      "管模型名册与文件：加删模型、改名册字段、起停、推拉模型文件…",
	"net":        "看网络环境：代理在哪、通不通、直连还是走代理",
	"plan":       "算一份计划意图件（F1–F7 加附加件）",
	"plugin":     "列插件清单（zerg-名 约定、影子告警、信任声明）",
	"port":       "看某端口被谁占着（pid、在跑件路径）",
	"propose":    "看提案清单",
	"publish":    "公开面发布：出镜像树、逐提交镜像、预检、两器一致性验收…",
	"registry":   "补登记面（只补能由件本身推出的缺行）",
	"repo":       "仓操作：逐件暂存提交、看脏没脏 HEAD 在哪 谁在写、报增删行数…",
	"resource":   "管资源账本：看有哪些资源、谁占着、钉住解钉、释放",
	"review":     "脑确认复查：确认合回主线并结案，或打回",
	"root":       "印仓根路径",
	"route":      "管模型路由钉：把某模型钉到某台机、看覆盖表钉着什么、撒掉一条或全部",
	"sandbox":    "验沙箱两态：内部能通信、出网被拦；跑探针夹具负例控制",
	"sched":      "管调度器：起调度、暂停恢复派活、设并发几路、看队列多长",
	"script":     "管脚本台账：列有哪些脚本、同步台账、核对清单对不对、下线退场登记",
	"signer":     "管审批签名者：生成 ed25519 密钥入钥匙串、看公钥指纹、转调助手签一枚 DSSE 信封",
	"skill":      "管技能库：新建改技能、看清单和正文、下架（挪进回收不硬删）",
	"swap":       "换件：主控子端 UI 换上新构建并回读",
	"task":       "管任务队列：提交一件活、看清单详情日志差异、暂停继续重跑挪位…",
	"trace":      "看 CA 追踪：events.jsonl 时间线、每轮明细…",
	"ui":         "桌面界面：起 UI、查 i18n 门禁、中文字面量审计漏翻",
	"update":     "源码自更新（本版未开放），check 只读查有没有新版",
	"version":    "看版本身份：组件 版本 代码 sha 构建时间",
	"wall":       "茧壁：生成两态活体回执、做变异验证（真改仓内件要确认）",
	"watch":      "订阅事件流，实时跟事件",
	"web":        "搜网：走本机 SearXNG 查网页、按分类/引擎/时间窗筛、抓正文（联网正门）"}

// hfIndexDescFallback —— 本表没有的族的占位说明（新加族的第一天会看到它）。
const hfIndexDescFallback = "（本族缺一行说明 —— 加一行到 helpfind_index_cmd.go 的 hfIndexFamDesc）"

// hfFamilyDescOf —— 族 → 一行说明（**唯一读口**：人面 `help --index` 与机器面 `help --json …,summary`
// 共用同一句，✗ 两处各抄一份）。本表缺该族 / 值为空串 ⇒ 落 `hfIndexDescFallback` 并回 ok=false
// （调用方据此 stderr 明告 / 判据判红 —— 占位行**不许**冒充有说明）。
func hfFamilyDescOf(fam string) (string, bool) {
	if d, ok := hfIndexFamDesc[fam]; ok && d != "" {
		return d, true
	}
	return hfIndexDescFallback, false
}

// hfIndexCatalog —— 取数的唯一入口（判据件可替换它来验空结果闸；生产路径恒为 `catalog`）。
var hfIndexCatalog = catalog

// hfIndexRow —— 族级索引的一行（判据件读它，不解析人面）。
type hfIndexRow struct {
	Family  string
	Count   int
	Desc    string
	Missing bool // true = 本表缺该族的说明（已落 fallback）
}

// hfIndexRowsOf —— 现算族级索引的行（族序 = `catalog()` 的首次出现序 · 稳定）。
// 三个数一个都不写死：族数 = 首段去重、条数 = 逐族计数、总数 = 命令树条数。
func hfIndexRowsOf(cmds []*command) ([]hfIndexRow, int) {
	var order []string
	cnt := map[string]int{}
	for _, c := range cmds {
		if len(c.path) == 0 {
			continue
		}
		if _, ok := cnt[c.path[0]]; !ok {
			order = append(order, c.path[0])
		}
		cnt[c.path[0]]++
	}
	rows := make([]hfIndexRow, 0, len(order))
	total := 0
	for _, fam := range order {
		desc, ok := hfFamilyDescOf(fam)
		rows = append(rows, hfIndexRow{Family: fam, Count: cnt[fam], Desc: desc, Missing: !ok})
		total += cnt[fam]
	}
	return rows, total
}

// hfRenderIndex —— 第一级渲染（逐行格式**只有这一处**）。
func hfRenderIndex(w io.Writer, rows []hfIndexRow, total int) {
	fmt.Fprintf(w, "%s help --index —— 族级索引（%d 族 · %d 条命令）\n", progName, len(rows), total)
	width := 0
	for _, r := range rows {
		if n := utf8.RuneCountInString(r.Family); n > width {
			width = n
		}
	}
	for _, r := range rows {
		fmt.Fprintf(w, "  %-*s  %d 条  %s\n", width, r.Family, r.Count, r.Desc)
	}
	fmt.Fprintf(w, "（逐族 `%s help <族名>` 列该族全部动作 · 全量 `%s help --all` 看全部条目的用法）\n", progName, progName)
	// ★ 2026-11-06 T46（缺口：`--find` 好用但首屏不提 ⇒ 新人发现不了）：脚后补一行**指路**。
	//   这是索引面（一族一行）的第二级出口 —— 记得住说法、记不住命令名的那条路。
	fmt.Fprintf(w, "按说法找命令：%s help --find <词>（按关键词搜整条命令树）\n", progName)
}

// hfIndexConflictMsg —— `--index` 互斥判词的**唯一模板**（包 A 补丁 · 2026-10-27）。
//
// 两条硬线：
//
//	① **必点名冲突的那两个旗标**（`--index` ＋ 对手）。修前 `--index --all` 干脆 rc=0 静默吞掉
//	   `--all`，而 `--index --json` 的机器面只印「（命令未报出 kind，按退码兜底）」—— 同一类互斥
//	   两种行为、两句文案，调用方没一处能读到「到底撞的是谁」。
//	② 一个模板，四处共用（`--all` / `--json` / 位置参数 / 未上户口的 `--find`·`--depth`）⇒
//	   加一处冲突不必再发明一句判词（包 B 上户口 `--find` 后照用本模板）。
func hfIndexConflictMsg(other, why string) string {
	// 连接词的空格只在对手是**旗标**（反引号起头）时留 —— 中文起头的对手（「位置参数」）
	// 前面多一个半角空格是排版噪音，人读第一眼会觉得是拼出来的字符串。
	sep := " "
	if !strings.HasPrefix(other, "`") {
		sep = ""
	}
	return fmt.Sprintf("`--index` 与%s%s 互斥 —— %s；一次只给一个", sep, other, why)
}

// hfIndexConflictOut —— 互斥判词的**唯一出口**（stderr 两行 ＋ 退 2 · 与 dispatch 的未知旗标同形）。
func hfIndexConflictOut(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	fmt.Fprintf(stderr, "See '%s help --help'。\n", progName)
	return exitUsage
}

// cmdHelpIndex —— `zerg help --index` 的命令面（人面唯一出口）。
func cmdHelpIndex(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 互斥闸（包 A 补丁）：**判在取数之前**，四处冲突一个模板，逐格点名两枚旗标。
	//   顺序写死（一次只报一格，不叠判词）：`--all` > `--json` > 位置参数；
	//   `--find`/`--depth` 那两格在 dispatch 的未知旗标收口里（`main.go` · 同一模板）。
	if inv.all {
		return hfIndexConflictOut(stderr, hfIndexConflictMsg("`--all`",
			"`--index` 是族级索引（一族一行），`--all` 是全量用法（逐条）—— 两张不同的表"))
	}
	if inv.jsonGiven {
		msg := hfIndexConflictMsg("`--json`",
			"`--index` 只有人面（逐族一行），机器面的族表走 `"+progName+" help --json family,actions,summary`")
		inv.errMessage = msg // 机器面（失败包封）也点名两者 · ✗ 不许落回「未报出 kind」兜底文案
		return hfIndexConflictOut(stderr, msg)
	}
	if len(inv.args) > 0 {
		return hfIndexConflictOut(stderr, hfIndexConflictMsg("位置参数 `"+inv.args[0]+"`",
			"`--index` 是族级索引，不收位置参数（看某族走 `"+progName+" help <族名>`）"))
	}
	rows, total := hfIndexRowsOf(hfIndexCatalog())
	if len(rows) == 0 || total == 0 {
		// 空结果闸：**不给结论**。印空表头会把「取数失败」读成「这套命令面什么都没有」。
		fmt.Fprintf(stderr, "%s: `help --index` 一族都没算出来（命令树空装配？）—— 不给结论\n", progName)
		return exitUsage
	}
	missing := 0
	for _, r := range rows {
		if r.Missing {
			missing++
		}
	}
	if missing > 0 {
		fmt.Fprintf(stderr, "%s: ⚠ 族级索引有 %d 族缺一行说明（已印占位行）：说明表在 helpfind_index_cmd.go 的 hfIndexFamDesc\n",
			progName, missing)
	}
	hfRenderIndex(stdout, rows, total)
	return exitOK
}

// hfIndexLineCount —— 这一面的行数（头 + 每族一行 + 脚 + `--find` 指路一行）· 判据件与读数额度共用。
// ★ 2026-11-06 T46：脚后多一行指路（`--find` 首屏可见）⇒ 常数 +2 → +3（现算，✗ 写死 65 一类数字）。
func hfIndexLineCount(rows []hfIndexRow) int { return len(rows) + 3 }

// hfIndexHasTagLine —— 判据用：`--index` 面里不许出现「两空格 + zerg 」的用法行
// （那是 `help` / `help --all` 的形态；混进索引面会让「条数等式」那类判据失去指代力）。
func hfIndexHasTagLine(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "  zerg ") {
			return true
		}
	}
	return false
}
