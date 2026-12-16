package main

// 命令表 · code 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_code() []*command {
	return []*command{
		{
			path:    []string{"code", "find"},
			kind:    "CodeFind",
			summary: "搜代码：找字符串，看代码里在哪（只读，替手搓 `grep`/`git grep`）· 扫工作树：含未跟踪件与被忽略目录，比 `git grep` 的索引面多一片（每跑一次自报扫了 N 件，不写死）· 跳过 >2MB 的件",
			usage:   "zerg code find <正则> [--pat <正则>…] [--path <目录或单件·仓外根用绝对路径显式指（只读）>] [--glob <模式>] [--limit <N>] [--offset <N>] [-i|--ignore-case] [--after <N>|-A<N>] [--before <N>|-B<N>|-C<N>] [--kind <代码|注释>] [--timeout <秒>] [--count | --files-only] [--full] [--hidden] [--include-runtime] [--tracked] [--no-tests] [--verbose] [--json <字段>]（`--pat` 可重复 · 与位置正则隐式 OR）",
			arity:   "any",
			args:    []string{"正则（**Go/RE2 语法** —— 不是 POSIX BRE；**交替**用**裸** `|`（例：a|b）；写 `\\|` 会被**拒**：本命令退 2 并给替身，因 RE2 里 `\\|` 是**字面竖线**不是交替）"},
			// ★ `GAP-20260928-118`（2026-09-28 · 本枚）：字段表补上 `truncated` —— 截断位此前
			// 只能从顶层包封读，字段面没有直读口（给 `truncated` 即报未知字段）。三档面（默认 /
			// `--count` / `--files-only`）逐行都产出它（**跑级真值**：本跑真裁了 = true，没裁 = false）
			// ⇒ 表与产出集同源；不给这一格时输出逐字节不变（`marshalObject` 只投影点名的格）。
			// ★ `GAP-20260929-29`（2026-10-04）：字段表再补上 `face`（工作树面 / 索引面）—— 与
			// `meta.face` 同源（`codeFaceWorktree`）⇒ 条目面与包封面各有一个直读口；同样只在
			// `--json` 那一态落键、不给这一格时输出逐字节不变。
			fields: []string{"path", "line", "text", "kind", "match", "truncated", "face"},
			// ★ `GAP-20260928-142`（2026-10-10 · 本枚）：`count` 走**可选字段层**（`optFields`）
			// —— 登在出口白名单里、`--json count` 点得出来（默认面 = 本跑命中条数 · `--count` 面
			// = 按件命中数既有语义），但**不进**上面那份文档/帮助导出面的**冻结表** ⇒ 不造
			// 「表列着、面不产出」的反例，也无需重生成命令页（与 `approveOptionalFields` 同一体例）。
			optFields: []string{"count", "path_kind"},
			endpoint:  "",
			run:       cmdCodeFind,
		},
		{
			path:    []string{"code", "show"},
			kind:    "CodeShow",
			summary: "看某行源码长什么样（带 `件:行` · 只读；读这段代码不用手搓 `sed -n`/`awk`）· 只给件名 = 整件读（`--offset`/`--limit` 取行号窗口 · 硬上限 2000 行 · 真裁明报 `truncated=true total_lines=N`）",
			usage:   "zerg code show <件:行 | 件:起-止 | 件 | 件 --symbol <名>> [--ctx <N>] [--batch <件:行,…>] [--full] [--match <正则>] [--offset <N>] [--limit <M>] [--out <件>] [--outline] [--json <字段>]",
			arity:   "any",
			// ★ D26：三形态**并列示例**（`--help` 里每一行都可原样照抄）——
			//   实测使用者按「`--offset` ＋ `<件:行>`」连撞三遍才摸到合法形态 ⇒ 帮助面必须把三条
			//   正解一次摆齐，而不是让人从 usage 串里的 `<件:行 | 件:起-止 | 件>` 自己反推。
			args: []string{
				"① 单行    zerg code show core/go.mod:12                      # 第 12 行 ±25 行（--ctx <N> 改半径 · 0 = 只看这一行）",
				"② 区间    zerg code show core/go.mod:5-20                     # 5..20 行逐行（两端都含 · 不给 --ctx 就不外扩）",
				"③ 整件    zerg code show core/cmd/zerg/family_code.go --offset 100 --limit 50   # 行窗口 100..149（件名**不带冒号** · 缺省上限 2000 行）",
				"④ 长行    zerg code show README.md --full                   # 整件不裁（缺省一行 ≤ 200 字、行尾换 `…`）—— 被裁时命令面点名行号并给这一条（续读）",
				"⑤ 落盘    zerg code show README.md --full --out /tmp/readme.tsv  # 正文逐字节进件（stdout 只回「已写入 … · N 字节 · sha256 …」）——回包被 4000 字节首尾窗挖中段时，落盘再分段读",
				"★ ①/② 自带行号 ⇒ 再给 --offset/--limit 一律退 2：报错会按你给的那枚目标现算等价的 ②／③ 形态（照抄即可）",
				"★ <件> 一律写**仓根相对完整路径**（带目录，如 core/internal/api/chat_turn_lease.go；只给文件名找不到 ⇒ 退码 1）——不确定路径先 `zerg code find <名>` 定位",
			},
			fields: []string{"path", "line", "text", "target"},
			// ★ 本枚：行窗口四字段走**可选字段层**（`optFields`，与 `code find` 的 `count` 同一体例）
			// —— 登在出口白名单里、`--json offset` 点得出来，但**不进**上面那份文档/帮助导出面的
			// 冻结表 ⇒ 不造「表列着、面不产出」的反例，也无需重生成命令页。
			optFields: []string{"offset", "limit", "total_lines", "truncated"},
			endpoint:  "",
			run:       cmdCodeShow,
		},
		{
			path:     []string{"code", "blame"},
			kind:     "CodeBlame",
			summary:  "这一行是谁改的（commit · 作者 · 时间 · 该行原文 · 只读 · 替手搓 `git blame`）· 未提交行照实标 `is_uncommitted` 不报错",
			usage:    "zerg code blame <件>:<行> [--json <字段>]",
			arity:    "any",
			args:     []string{"件:行（件 = 仓相对路径 · 行 = 正整数）"},
			fields:   codeBlameFields,
			endpoint: "",
			run:      cmdCodeBlame,
		},
		{
			path:     []string{"code", "diff"},
			kind:     "CodeDiff",
			summary:  "看差异：看改了什么（按件与 HEAD 的差 · 只读 · 替手搓 `git diff`；`--stat` 另附整段差异统计）",
			usage:    "zerg code diff <件> [--stat] [--json <字段>]",
			arity:    "any",
			args:     []string{"件（仓相对路径）"},
			fields:   codeDiffFields,
			endpoint: "",
			run:      cmdCodeDiff,
		},
		// ---- 码面 R5 四枚（缺口 `GAP-20260927-235/236/237` · `GAP-20260928-30` · 2026-10-04）----
		// 实现件已落（`family_code.go` / `family_h.go`）⇒ 本处只做**命令树登记**（同一批 code 族）。
		// ★ 新命令 ⇒ 同批随动：cli-matrix must-fail 格 ＋ cli-contract-baseline ＋ 门69 两半（详见收口单）。
		{
			// ★ 2026-11-29（设计稿-定向供料 v1.0 §2.4）：一次给「工作面」——
			//   函数全文 + 调用点（已过滤接口声明/注释噪音）+ 出口。
			//   存在的理由：改一个函数现在要 4 轮去「找」，而找是机械劳动，不该花模型的推理空间。
			path:     []string{"code", "context"},
			kind:     "CodeContext",
			summary:  "给工作面：函数全文 + 调用点（已过滤噪音）+ 取更多出口（只读 · 一次给出改一个函数所需的上下文）",
			usage:    "zerg code context <符号> | --symbol <符号> [--json <字段>]",
			arity:    "any",
			args:     []string{"符号名（与 --symbol 两收 · 后者优先 · 支持全限定如 Manager.CurrentModel）"},
			fields:   []string{},
			endpoint: "",
			run:      cmdCodeContext,
		},
		{
			path:     []string{"code", "callers"},
			kind:     "CodeCallers",
			summary:  "反查一个函数的**全部调用点**（只读 · 手搓全仓搜的替身 · 缺口 GAP-20260927-237）· role=def 标定义行",
			usage:    "zerg code callers <函数名> [--func <函数名>] [--path <目录或单件>] [--glob <模式>] [--limit <N>] [--full] [--json <字段>]",
			arity:    "any",
			args:     []string{"函数名（与 --func 两收 · 后者优先）"},
			fields:   []string{"path", "line", "role", "text"},
			endpoint: "",
			run:      cmdCodeCallers,
		},
		{
			path:     []string{"code", "denom-recount"},
			kind:     "CodeDenomRecount",
			summary:  "比两份清单：找出两份清单差哪件（对称差 · 只读 · 计数差 1 时直接点名那一件）——对不上账、差一件都用它",
			usage:    "zerg code denom-recount <左件> <右件> [--json <字段>]",
			arity:    "any",
			args:     []string{"左清单件（一行一件）", "右清单件"},
			fields:   []string{"path", "side"},
			endpoint: "",
			run:      cmdCodeDenomRecount,
		},
		{
			path:     []string{"code", "git-two-way"},
			kind:     "CodeGitTwoWay",
			summary:  "同一 git 命令**带/不带**某全局选项两版对比（只读诊断 · 缺口 GAP-20260927-235）",
			usage:    "zerg code git-two-way <k=v 或 -开关> -- <git 参数…> [--json <字段>]",
			arity:    "any",
			args:     []string{"全局选项", "git 参数（写在 -- 之后，防被当 zerg 旗标）"},
			fields:   []string{"side", "text"},
			endpoint: "",
			run:      cmdCodeGitTwoWay,
		},
		{
			path:     []string{"code", "audit-readings"},
			kind:     "CodeAuditReadings",
			summary:  "列出注释里的绝对读数与取法（只读；只列候选、不下判断）",
			usage:    "zerg code audit-readings --path <件或目录> [--glob <模式>] [--limit <N>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：件/目录由 --path 给）"},
			fields:   []string{"path", "line", "reading", "hint", "text"},
			endpoint: "",
			run:      cmdCodeAuditReadings,
		},

		// ---- 同值异名常量的只读面（缺口 `GAP-20261001-69` 的前置工具 · 本枚）----
		// ★ 只读（L0）：零写盘；**不改**任何重复常量、**不改**任何调用点 —— 本单只造工具。
		{
			path:     []string{"code", "const-dup"},
			kind:     "CodeConstDup",
			summary:  "扫**同值异名常量**（只读 · 同一个字符串值被多个常量各抄一份 ⇒ 逐条列 值 / 保留名 / 被废弃名·件:行 / 归属类）· 缺口 `GAP-20261001-69` 的前置工具",
			usage:    "zerg code const-dup --path <件或目录> [--glob <模式>] [--root <仓根>] [--json <字段>] [--fail-on-hit]",
			arity:    "none",
			args:     []string{"（不收位置参数：件/目录由 --path 给）"},
			fields:   ccdFields,
			endpoint: "",
			run:      cmdCodeConstDup,
		},

		// ---- Python 存量只读清点（缺口 `GAP-20261026-03` · 本枚）----
		// ★ 只读（L0）：零写盘；默认面 = 整仓目录聚合 · `--full` = 逐件 · `--fail-on-hit` 供 CI 棘轮。
		// ★ 新命令 ⇒ 同批随动：cli-matrix must-fail 格 ＋ newcmd-paths-baseline ＋ 帮助面冻结常量。
		{
			path:     []string{"code", "py"},
			kind:     "CodePy",
			summary:  "数 Python 存量（只读）：还剩多少 `.py`、多少行、各归哪一批（发布链 / 评测面 / 墙测面 / 沙盒探针 / 门禁夹具 / 仓内·其他）· 默认按目录聚合、`--full` 逐件 · 与冻结基线报趋势",
			usage:    "zerg code py [--path <件或目录>] [--root <仓根>] [--full] [--limit <N>] [--json <字段>] [--fail-on-hit]",
			arity:    "none",
			args:     []string{"（不收位置参数：扫描面由 --path 给 · 不给 = 整仓）"},
			fields:   cpyFields,
			endpoint: "",
			run:      cmdCodePy,
		},

		// ---- 结构取数正门（`task-1793291284324009000` · 本枚）----
		// ★ 只读（L0）：零写盘；按路径表达式取一个位置，`--len` 真裁时明说「已截断 + 总量」。
		// ★ 新命令 ⇒ 同批随动：cli-matrix must-fail 格 ＋ cli-contract-baseline ＋ 公开标记.tsv ＋ 门69 两半。
		{
			path:     []string{"code", "json"},
			kind:     "CodeJSON",
			summary:  "按结构取数（只读）：给件与路径表达式，只取那一个位置（counts.literals / items[0].id）—— 大件不必整件读进上下文 · `--list` 列本层键 · `--len` 真裁时明说「已截断 + 总量」，不静默截断",
			usage:    "zerg code json <件> <路径表达式> [--len <N>] [--list] [--json <字段>]",
			arity:    "any",
			args:     []string{"件（仓相对路径）", "路径表达式（键用 `.` 连 · 数组下标 `[N]` · 键名含 `.`/`[` 用 [\"键名\"]）"},
			fields:   codeJSONFields,
			endpoint: "",
			run:      cmdCodeJSON,
		},
	}
}
