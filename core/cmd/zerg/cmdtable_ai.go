package main

// 命令表 · ai 族（P2 · 模型通道 · 2026-10-27）
//
// 只登记**一条**：`zerg ai chat`。为什么只有一条 —— v3 §1.3 的最小命令面是
// `ai chat` / `self status` / `event emit`，后两条各自归 `self` / `event` 族（不属于本族）；
// 权限差异用**配额**表达，不用"有没有这个命令"表达（Q-A：缺命令会让应用硬编码报错分支）。
//
// ★ 本族**只在茧内**有意义（茧内 stub 的白名单命令面 = 这一条），但在宿主上同样可用
//
//	（本机调试 / 自检）；区别只在端点与令牌来自哪 —— 见 family_ai.go 件头四条口径。
func cmdtable_ai() []*command {
	return []*command{
		{
			path:    []string{"ai", "chat"},
			kind:    "AIChat",
			summary: "对话一次 / 批量（茧内唯一模型面 · 一次命令一条连接 · `--batch` 一个进程跑 N 条 · 端点与模型现读 env/健康面）",
			// ★ 用法串必须写成**单个**字面量（✗ 不许用 `"…" + "…"` 拼接）：门73 的
			//   `frpUsageLitRE` 与 门78 面⑤ 的 `cnfUsageLitRE` 都只取 `usage` 键后**第一个**
			//   字符串字面量 ⇒ 拼接形态会让 `--model` / `--stats` / `--json` 对两门**不可见**
			//   （门73 报「声明未列 --json」· 门78 面⑤ 漏判 · 门docs 的「help ⟷ tree 用法
			//   逐字」两处真源不一致 ⇒ rc=2）。P2 随动批实测撞出来的三门红。
			//   ★ 另：本块的注释里**不许**出现 `usage` 加冒号那个原串 —— 两个解析器都取块内
			//   **第一处**该串，注释会抢先命中而把用法串读成空。
			// ★ `--timeout`（2026-11-05 · 本单）：**整趟**预算（单发 = 这一条，批量 = 整批）。
			//   批量档到点后剩下的条目不再发请求，但照样逐条出一行「未跑」⇒ 退码非 0。
			//   为什么必须挂在命令上而不是只靠 `cocoon exec --timeout`：外层的超时杀的是
			//   **整个子进程**（rc=124），命令自己收得住才能给出「哪几条没跑」这个读数。
			usage: "zerg ai chat <提示> | --stdin-json <串> | --batch <req.jsonl|-> [--model 名] [--timeout <时长>] [--stats] [--json <字段>]",
			args:  []string{"提示（与 --stdin-json / --batch 三选一）"},
			// ★ `--timeout` 同时是全局墙钟旗标（两枚钟赛跑）：给一段宽限，让命令自己的
			//   预算先到点、逐条打出「未跑」再退 1；否则墙钟先到只剩 rc=11 + items:[]。
			wallclockSlack: aiChatWallclockSlack,
			arity:          "any",
			fields:         aiChatFields,
			endpoint: "本机：$ZERG_AI_SOCKET（unix，断网档首选）或 $ZERG_AI_BASE（回环 TCP）" +
				"→ 宿主 broker → 真上游（模型现读 env / broker /health）",
			run: cmdAIChat,
		},
	}
}
