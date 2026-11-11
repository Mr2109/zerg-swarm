package main

// 命令表 · task 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_task() []*command {
	return []*command{
		{
			path:     []string{"task", "ls"},
			kind:     "Task",
			summary:  "列任务队列（来源 /api/tasks）· `--out <件>` 把正文字节落盘（回执 = 路径 + 字节数 + sha256 前 16 · 长清单不受单次回包窗口限制）",
			usage:    "zerg task ls [--json <字段>] [--where <k=v>]… [--limit N] [--offset N] [--out <件>]",
			args:     []string{"`--out <件>`：正文（表头 + 逐行 / `--json` 包封）**逐字节**落盘，stdout 只回一行回执 `已写入 <件> · N 字节 · sha256 <前16>`；落点须在允许根内（仓根 / 状态目录 / `ZERG_FS_WRITE_EXTRA_ROOTS`），否则 rc=2 点名；不给 ⇒ 与原来逐字节相同"},
			fields:   []string{"id", "status", "issue_status", "artifact_present", "status_conflict", "conflict_reason", "model", "machine", "priority", "created_at", "description", "slice_id", "submitter", "submitter_ref", "has_acceptance"},
			endpoint: "GET /api/tasks",
			run:      cmdTaskLsPaged,
		},
		{
			path:     []string{"task", "next"},
			kind:     "TaskNext",
			summary:  "看队列里接下来该领的那一件（只按账本排序：优先级高者先、同优先级早提交者先）· 带 `--claim` 时把「谁在何时认领」记进任务账（写面 · 要 `--yes` · **✗ 不改 status**）",
			usage:    "zerg task next [--claim [--yes]] [--json <字段>]",
			arity:    "none",
			fields:   []string{"id", "status", "model", "machine", "priority", "created_at", "slice_id", "description", "has_acceptance"},
			endpoint: "GET /api/tasks · POST /api/tasks/{id}/claim",
			danger:   &dangerSpec{dangerD2, "（无 —— 认领的是队列里排序最前那件）", "把「谁在何时认领」记进任务账（reserved_by/reserved_at）· ✗ 不改 status · 内部 = 控制面 `POST /api/tasks/{id}/claim`", "task-1794204169310287000 · MasterScheduler.MarkTaskReserved", false, dangerScopeRemote},
			opened:   true,
			run:      cmdTaskNext,
		},
		{
			path:     []string{"task", "show"},
			kind:     "TaskShow",
			summary:  "看单个任务（`--follow` 转发到 `zerg watch`；`--json slice_id,acceptance,done_evidence` 直出账上原值，无该键 ⇒ null）",
			usage:    "zerg task show <任务 id> [--follow] [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "status", "model", "machine", "priority", "created_at", "description", "submitter", "submitter_ref", "slice_id", "acceptance", "done_evidence"},
			endpoint: "GET /api/tasks",
			run:      cmdTaskShow,
		},
		// ---- 批 D · T-44 `task` 族全动作面（§三 D 族 · 12 个动作名一个不差）----
		{
			path:     []string{"task", "submit"},
			danger:   &dangerSpec{dangerD2, "（提交主题）", "把任务入队（`POST /api/tasks` · 改控制面队列态 · 占机器与模型槽）", "GAP-20261005-40 · 同族先例 task cancel（D2）· §三 D 族", false, dangerScopeRemote},
			opened:   true,
			kind:     "TaskSubmit",
			summary:  "提交任务、派活给队列（D2 写面 · 全旗标 ⇒ API 请求体逐条对上）",
			usage:    "zerg task submit --desc <描述> [--model <模型>] [--priority <n>] [--slice-id <片>] [--depends-on <片>]… [--acceptance <判据>]… [--kind <实现|核查|负控|文档|废弃>] [--timeout <时长>] [--dry-run | --yes]",
			arity:    "none",
			args:     []string{"（旗标：--desc/--model/--priority/--slice-id/--depends-on/--acceptance）"},
			endpoint: "POST /api/tasks",
			run:      cmdTaskSubmit,
		},
		// ---- 批 D · T-11…T-14/T-17：`task cancel`（D2 写面 · 任务退场正门 · **本版已开放**）----
		// 与同族四条（`move/pause/resume/retry`）同形：D2 + `--confirm=<任务 id>` + `--yes`；
		// 本版真跑：确认档齐就 POST `/api/tasks/{id}/cancel`（幂等三成因走 stdout 字段 · 单 id 绝不给 8）。
		{
			path:     []string{"task", "cancel"},
			kind:     "TaskCancel",
			summary:  "撤下排队/暂停任务（D2 写面 · `--reason` 闭集 5 值必填 · `--confirm=<任务 id>` 与 `--yes` **同时到**才执行 · **本版已开放**）",
			usage:    "zerg task cancel <任务 id> --reason <superseded|obsolete|duplicate|abandoned|other> [--note <一句>] --confirm=<任务 id> [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "outcome", "cancelled", "already_cancelled", "already_terminal"},
			danger:   &dangerSpec{dangerD2, "任务 id", "把该任务从 queue 摘出 → 置 status=cancelled → 落 history（可逆面：队列位次；**在飞的件本版不给撤** —— 先 terminate 另立账）；幂等三成因（cancelled / already_cancelled / already_terminal）走 stdout 字段、不走退码", "设计-任务退场正门-v0.2 §4.1/§11.2/§11.5 · 开工单 T-12/T-13/T-14/T-17", true, dangerScopeRemote},
			opened:   true,
			endpoint: "POST /api/tasks/{id}/cancel?reason=<闭集 5 值 必填>&note=<一句 可选>",
			run:      cmdTaskCancel,
		},
		// ---- 批 D · 缺口 GAP-20261027-01：`task done`（D3 写面 · 「做完」的正门 · **本版已开放**）----
		// 与 `task cancel` 同形（D2）但升一档：D3 + `--confirm=<短主机名>` + `--yes` 同时到才落账。
		// ★ 只落 `done_evidence` 七格，**不写 closed_***（closed_reason 闭集是「撤下」语义 —— 混用正是病根）。
		// ★ 账的唯一写者是主控（§2.6）⇒ 主控在跑时拒执（退 8 · core_running），不走后台写。
		{
			path:    []string{"task", "done"},
			kind:    "TaskDone",
			summary: "把真做完的活结成 done（D3 写面 · 三格证据 `--evidence` 必填 —— 格式逐字 `cmd=… · rc=… · reading=…`（分隔 = ` · ` · 三段缺一即拒 · `--help` 一类自述不算真跑）· `--confirm=<短主机名>` 与 `--yes` **同时到**才落账 · **本版已开放**）",
			usage:   "zerg task done <任务 id> --evidence '<cmd=… · rc=… · reading=…>' [--expect <期望退码=0>] --confirm=<短主机名> [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"任务 id"},
			fields:  []string{"id", "outcome", "done", "already_done", "anchor", "status"},
			examples: []string{
				// 三条合格样例（与 core/internal/api 的 DoneEvidenceSamples 逐字同一份；
				// 三格 = `cmd=… · rc=… · reading=…`，reading 里放任务号 + 从真输出摘的字串）。
				"zerg task done task-demo --evidence 'cmd=zerg task ls --json id,status · rc=0 · reading=task-demo，zerg task ls 读到该任务 status=queued' --confirm=$(hostname -s) --dry-run",
				"zerg task done task-demo --evidence 'cmd=zerg task ls --where status=queued --json id · rc=0 · reading=task-demo，zerg task ls --where 命中该任务' --confirm=$(hostname -s) --dry-run",
				"zerg task done task-demo --evidence 'cmd=zerg task ls --json id · rc=0 · reading=task-demo，zerg task ls --json id 输出该 id' --confirm=$(hostname -s) --dry-run",
			},
			danger:   &dangerSpec{dangerD3, "短主机名", "把该任务从 queue/waiting 摘出 → 置 status=done → 落 history，并写 done_evidence（不可逆面：队列位次；**在飞的件不给 done** —— 先 terminate 另立账）；幂等两成因（done / already_done）走 stdout 字段、不走退码", "设计-task-done写入面-20261104 §2.2–§2.8 · 缺口 GAP-20261027-01", true, dangerScopeOutRepo},
			opened:   true,
			endpoint: "本机账 <状态目录>/zerg-tasks.json（不经主控 HTTP · 唯一写者是主控 ⇒ 主控在跑时拒执）",
			run:      cmdTaskDone,
		},
		{
			path:     []string{"task", "diff"},
			kind:     "TaskDiff",
			summary:  "该任务工作树的**只读** `git diff --stat`",
			usage:    "zerg task diff <任务 id> [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "workdir", "diff_stat"},
			endpoint: "GET /api/tasks/{id}（取 workdir）+ 本机只读 git",
			run:      cmdTaskDiff,
		},
		{
			path:     []string{"task", "git"},
			kind:     "TaskGit",
			summary:  "该任务工作树的 git 面（分支 / HEAD / 未提交 / 与 main 的距离）",
			usage:    "zerg task git <任务 id> [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "workdir", "branch", "head", "dirty", "ahead_of_main"},
			endpoint: "GET /api/tasks/{id}（取 workdir）+ 本机只读 git",
			run:      cmdTaskGit,
		},
		{
			path:     []string{"task", "logs"},
			kind:     "TaskLogs",
			summary:  "该任务的日志（`/api/logs/task/{id}` **路由没接** ⇒ 不给结论，退码 8）",
			usage:    "zerg task logs <任务 id> [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "available", "detail"},
			endpoint: "GET /api/logs/task/{id}（处理器在 handlers.go:966 · 路由没接 ⇒ 现跑 404）",
			run:      cmdTaskLogs,
		},
		{
			path:     []string{"task", "move"},
			kind:     "TaskMove",
			summary:  "挪任务、调顺序：挪动任务在队列里的位置（D2 写面 · `--dry-run` 零副作用 · 缺 `--yes` ⇒ 2）",
			usage:    "zerg task move <任务 id> --to <top|bottom|up|down> [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"task_id", "action", "ok"},
			danger:   &dangerSpec{dangerD2, "任务 id", "改这条任务在队列里的次序（可能插到别人前面）", "§三 D 族 · 开工单 T-44 · 同族写面先例 `sched set`（D2）", true, dangerScopeRemote},
			opened:   true,
			endpoint: "POST /api/tasks/{id}/move?action=top|bottom|up|down",
			run:      cmdTaskMoveGuarded,
		},
		// ---- 危险动作：**未开放的那批只登记形状，不开放执行**（§6.2 批 1 零写操作）；
		// ★ 例外（本刀）：`task terminate` 本版**已开放**（D3 写面 —— 确认档齐就真执行，见下条）。----
		// 未开放的那批每条都过 cmdGuarded：`--dry-run` 出计划件（退码 0）；真跑一律拒执（退码 2 = 不给结论）。
		{
			path:    []string{"task", "terminate"},
			kind:    "TaskTerminate",
			summary: "强杀在跑的任务（D3 写面 · `--reason` 闭集 5 值必填 · `--confirm=<任务 id>` 与 `--yes` **同时到**才执行 · **本版已开放**）",
			usage:   "zerg task terminate <任务 id> --reason <superseded|obsolete|duplicate|abandoned|other> [--note <一句>] --confirm=<任务 id> [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"任务 id"},
			fields:  []string{"id", "outcome", "terminated", "not_running", "already_terminal"},
			danger: &dangerSpec{dangerD3, "任务 id",
				"终止该任务的执行（CA 侧停 + 任务状态置 terminated）· 已产出的工作树不自动回收",
				"§三 D 族 · §4.1 K7 · §九 M3 C1/C4 · 开工单 T-44", true, dangerScopeRemote},
			opened:   true,
			endpoint: "POST /api/tasks/{id}/terminate?reason=<闭集 5 值 必填>&note=<一句 可选>",
			run:      cmdTaskTerminate,
		},
		{
			path:    []string{"task", "rm"},
			summary: "删除任务（危险 D3 · 本版未开放）",
			usage:   "zerg task rm <任务 id> --confirm=<任务 id> --yes [--dry-run]",
			arity:   "any",
			args:    []string{"任务 id"},
			danger: &dangerSpec{dangerD3, "任务 id",
				"删除该任务的记录与它指派的工作树/分支（**不可逆**）",
				"§三 D 族 · §4.1 K7 · 开工单 T-44", true, dangerScopeRemote},
			run: cmdGuarded,
		},
		{
			path:     []string{"task", "pause"},
			danger:   &dangerSpec{dangerD2, "任务 id", "把排队中的任务置为暂停态（可 resume 回来）· 内部 = 控制面 `POST /api/tasks/{id}/pause?pause=true`", "§三 D 族 · §6.3 S5 · 同族写面先例 `task move`（D2）", true, dangerScopeRemote},
			opened:   true,
			summary:  "暂停任务（D2 写面：`--dry-run` 先行出计划件 · 真跑要 `--yes` · 内部 = 控制面 `POST /api/tasks/{id}/pause?pause=true`）",
			usage:    "zerg task pause <任务 id> --yes [--dry-run]",
			arity:    "any",
			args:     []string{"任务 id"},
			endpoint: "POST /api/tasks/{id}/pause?pause=true（控制层既有路由 · 命令面不新开一条路）",
			run:      cmdTaskPauseGuarded,
		},
		{
			path:     []string{"task", "resume"},
			danger:   &dangerSpec{dangerD2, "任务 id", "把暂停的任务放回排队（可能立刻占机器）· 内部 = 控制面 `POST /api/tasks/{id}/pause?pause=false`", "§三 D 族 · §6.3 S5 · 同族写面先例 `task move`（D2）", true, dangerScopeRemote},
			opened:   true,
			summary:  "继续任务（D2 写面：`--dry-run` 先行出计划件 · 真跑要 `--yes` · 内部 = 控制面 `POST /api/tasks/{id}/pause?pause=false`）",
			usage:    "zerg task resume <任务 id> --yes [--dry-run]",
			arity:    "any",
			args:     []string{"任务 id"},
			endpoint: "POST /api/tasks/{id}/pause?pause=false（控制层既有路由 · 命令面不新开一条路）",
			run:      cmdTaskResumeGuarded,
		},
		{
			path:     []string{"task", "retry"},
			danger:   &dangerSpec{dangerD2, "任务 id", "把 failed 任务置回 queued（会再占一次机器与模型槽）· 内部 = 控制面 `POST /api/tasks/{id}/retry`", "§三 D 族 · §6.3 S5 · 同族写面先例 `task pause`（D2）", true, dangerScopeRemote},
			opened:   true,
			summary:  "重跑任务、再来一次（D2 写面：`--dry-run` 先行出计划件 · 真跑要 `--yes` · 内部 = 控制面 `POST /api/tasks/{id}/retry`）",
			usage:    "zerg task retry <任务 id> --yes [--dry-run]",
			arity:    "any",
			args:     []string{"任务 id"},
			endpoint: "POST /api/tasks/{id}/retry（控制层既有路由 · 命令面不新开一条路）",
			run:      cmdTaskRetryGuarded,
		},
		{
			path:     []string{"task", "steps"},
			kind:     "TaskSteps",
			summary:  "列任务的步清单与进度（只读）· 读任务件 steps 段 · 老任务（steps 为空）给提示补录 · `--json` 走机器面",
			usage:    "zerg task steps <任务id> [--json]",
			arity:    "any",
			args:     []string{"任务 id"},
			fields:   []string{"id", "steps", "done_count", "total"},
			endpoint: "GET /api/tasks/{id}（取 steps 段）",
			run:      cmdTaskSteps,
		},
	}
}
