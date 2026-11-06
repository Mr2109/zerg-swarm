package main

// 命令表 · skill 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_skill() []*command {
	return []*command{
		// ---- 技能库族（设计稿 `zerg-技能库设计稿-20261017.md` §3 · M1 只读面）----
		// 根只认一处：`statepath.SkillsDir()`（`ZERG_SKILLS_DIR` → `<仓根>/core/internal/agent/skills`）。
		// ✗ 不开 `--root`、✗ 不新增第二个默认根；`--json` 字段表写字面量（`clicFieldsRE` 直读这一行）。
		{
			path:    []string{"skill", "ls"},
			kind:    "SkillLs",
			summary: "技能库清单（**只读**：名字 · 触发描述 · 状态 · 子件数 · 字节数 · 落点；`--usage` 追加「用/看/改」三计数与闲置天数 · `--state` 按有效状态滤；状态把「agent 静默跳过」的件显式标出来）",
			usage:   "zerg skill ls [--usage] [--state <active|stale|archived>] [--grep <词>] [--limit <N>] [--json <字段>]",
			examples: []string{
				"zerg skill ls --grep zerg   # 只留**逐行文本**含 zerg 的条 · 与 --limit 可叠",
				"zerg skill ls --limit 0   # 全量（缺省只列最后 20 条 · 保尾砍头）",
				"zerg skill ls --usage   # 多两列：use/view/patch（三计数）与「闲置天数」（取不到打 `-`）",
				"zerg skill ls --state stale   # 只列闲置已过 14 天的（判据 = agent 台账的 EffectiveState · 不在这里算天数）",
			},
			arity:  "none",
			args:   []string{"（无位置参数 —— 技能根取唯一解析 `statepath.SkillsDir()` · ✗ 不开 `--root`）"},
			fields: []string{"name", "description", "state", "files", "bytes", "path"},
			// `--usage` 的三计数 / 闲置天数 / 有效状态走**可选字段层**（optFields）：`--json` 点得出来，
			// 但不进 `fields` 冻结表 ⇒ 不带旗标时的机器面（全字段投影）一个键都不多。
			optFields: []string{"use_count", "view_count", "patch_count", "idle_days", "effective_state"},
			run:       cmdSkillLs,
		},
		{
			path:    []string{"skill", "show"},
			kind:    "SkillShow",
			summary: "看一条技能的正文（**只读**：正文取自 `agent.SkillManager.Load` —— 与 CA 侧 `skill_load` 同一函数，构造上同字节）",
			usage:   "zerg skill show <名> [--json <字段>]",
			arity:   "any",
			args:    []string{"技能名（与 `zerg skill ls` 的 `name` 逐字相同）"},
			fields:  []string{"name", "description", "state", "path", "bytes", "lines", "body"},
			run:     cmdSkillShow,
		},
		// ---- 技能库族 · M2 三条 D2 写面（设计稿 `zerg-技能库设计稿-20261017.md` §3.3–3.5）----
		// 三态照 `doc meta fill` / `script inventory sync`：`--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 ·
		// 写面进 `<状态目录>/skill_audit.jsonl`（审计先落盘）· 写完回读对拍 sha256。
		// ✗ 零新增旗标名（`--desc` / `--from` 早就在 `valueFlagName` 表里）⇒ 门73 两处登记面零改动。
		{
			path:    []string{"skill", "new"},
			kind:    "SkillNew",
			summary: "新建一条技能（**D2 写面**：默认干跑 · `--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 · 同名已存在 ⇒ 14 不覆盖 · 写面进审计）",
			usage:   "zerg skill new <名> (--desc <一句话触发器> | --from <件|->) [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"技能名（`^[a-z0-9][a-z0-9-]{0,63}$` · 同时是目录名）", "（`--desc` 或 `--from` 二选一：前者的那一行会进系统提示，是触发器；后者是仓外整件 · `-` = stdin）"},
			fields:  []string{"result", "name", "path", "before_sha256", "after_sha256", "bytes", "audit_path"},
			danger: &dangerSpec{dangerD2, "技能名",
				"在技能根建一个 `<名>/SKILL.md`（可逆：同名已存在即拒 14 · 写前算 sha256 · 写后回读对拍 · 审计先落盘）",
				"zerg-技能库设计稿-20261017.md §3.3 · 同族先例 doc meta fill（D2）· 写权限只给人的既有教条（ai_boundary.go:209）",
				false, dangerScopeRepo},
			opened: true,
			run:    cmdSkillNew,
		},
		{
			path:    []string{"skill", "edit"},
			kind:    "SkillEdit",
			summary: "改一条技能（**D2 写面**：`--desc` 只改描述行 / `--from <件|->` 整篇替换 · 互斥 · 默认干跑 · 缺 `--yes` ⇒ 2 · 写前备份 ＋ 审计）",
			usage:   "zerg skill edit <名> (--desc <新触发器> | --from <件|->) [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"技能名（与 `zerg skill ls` 的 `name` 逐字相同）", "改法：`--desc`（只改描述行 · 正文一字不动）或 `--from`（整篇 · `-` = stdin）"},
			fields:  []string{"result", "name", "path", "mode", "before_sha256", "after_sha256", "bytes", "backup_path", "audit_path"},
			danger: &dangerSpec{dangerD2, "技能名",
				"改 `<名>/SKILL.md`（可逆：写前备份到 `<状态目录>/skill-backup/<ts>/<名>/` + 写后回读对拍 + 审计先落盘）",
				"zerg-技能库设计稿-20261017.md §3.4 · 同族先例 doc meta fill（D2）",
				false, dangerScopeUnknown}, // 落点由 ZERG_SKILLS_DIR 决定 ⇒ 可能仓内、可能仓外（guard.go:108）
			opened: true,
			run:    cmdSkillEdit,
		},
		{
			path:    []string{"skill", "rm"},
			kind:    "SkillRm",
			summary: "下架一条技能（**D2 写面**：**不硬删** —— 整目录挪进 `<状态目录>/skill-trash/<ts>/` 可逆；默认干跑 · 缺 `--yes` ⇒ 2 · 写面进审计）",
			usage:   "zerg skill rm <名> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"技能名（= 目录名）"},
			fields:  []string{"result", "name", "path", "trash_path", "audit_path"},
			danger: &dangerSpec{dangerD2, "技能名",
				"把 `<名>/` 整目录挪进回收站（可逆：`os.Rename` 同卷即时生效；跨卷 ⇒ 照实报 1，不降级成删除）",
				"zerg-技能库设计稿-20261017.md §3.5 · 同族先例 doc meta fill（D2）",
				false, dangerScopeUnknown},
			opened: true,
			run:    cmdSkillRm,
		},
		// ---- 技能库族 · M3 写入正门 `skill save`（L8 = T9：**先过内容闸，再写**）----
		// 判据全在 `core/internal/agent/skill_lint.go`（本层零判据，只点名与不写盘）：
		// 缺「何时用」段 / 禁用件（README·CHANGELOG·install.sh·.env·.gitignore）/ 名不合规 ⇒ 阻断；
		// 体量超 24000 字符、事件引用密度 > 0.5 条每千字符 ⇒ 警告（照写）。
		{
			path:    []string{"skill", "save"},
			kind:    "SkillSave",
			summary: "把一件写好的正文入库（**D2 写面**：**先过内容 lint** —— 缺「何时用」段/禁用件/名不合规 ⇒ 阻断且一个字节都不写；同名已存在 ⇒ 缺 `--replace` 即 14；写完回读字节数）",
			usage:   "zerg skill save <名> --file <件|-> [--replace <理由>] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			examples: []string{
				"zerg skill save code-optimization --file /tmp/skill.md --dry-run   # 先看 lint 读数与落点（零写）",
				"zerg skill save code-optimization --file /tmp/skill.md --replace 收紧口径 --yes   # 覆盖同名现件",
				"cat x.md | zerg skill save x-skill --file - --yes   # `-` = stdin，免过 shell 引号",
			},
			arity: "any",
			args: []string{
				"技能名（`^[a-z0-9][a-z0-9-]{1,63}$` · 同时是目录名与 skill_load 的钥匙）",
				"`--file <件|->`：要入库的整篇正文（`-` = stdin）；`--replace <理由>`：覆盖同名现件的显式放行（值只进人面，不参与判据）",
			},
			fields: []string{"result", "name", "path", "bytes", "before_sha256", "after_sha256", "warnings", "audit_path"},
			danger: &dangerSpec{dangerD2, "技能名",
				"在技能根写 `<名>/SKILL.md`（可逆：同名默认拒 14、须 `--replace` 才覆盖 · 审计先落盘 · 写后回读对拍 sha256）",
				"zerg-技能库设计稿-20261017.md §3.3 · 同族先例 doc meta fill（D2）· 内容闸 internal/agent/skill_lint.go（L8=T9）",
				false, dangerScopeUnknown}, // 落点由 ZERG_SKILLS_DIR 决定 ⇒ 可能仓内、可能仓外
			opened: true,
			run:    cmdSkillSave,
		},
		// ---- 技能库族 · L19 = T10 生命周期面（pin / archive / restore）----
		// 判据全在 `internal/agent`（skill_usage 的老化/钉住 · skill_archive 的到期与搬运）：本层零判据。
		// 确认档逐条定：`pin`/`restore` 不动「到期判定」且可逆 ⇒ 无 `--yes`；`archive` 真搬目录 ⇒ D2。
		{
			path:    []string{"skill", "pin"},
			kind:    "SkillPin",
			summary: "钉住 / 解钉一条技能（**只改台账一格**：钉住 ⇒ 不进老化与归档候选；`--off` 解钉 ⇒ 照常按闲置老化。可逆 · 不动任何目录 ⇒ 不要 `--yes`）",
			usage:   "zerg skill pin <名> [--off] [--json <字段>]",
			examples: []string{
				"zerg skill pin code-optimization   # 钉住：闲置再久也不老化、不进 `skill archive` 的计划",
				"zerg skill pin code-optimization --off   # 解钉（回到按闲置老化）",
			},
			arity:  "any",
			args:   []string{"技能名（与 `zerg skill ls` 的 `name` 逐字相同）", "`--off` = 解钉（不给即钉住）"},
			fields: []string{"result", "name", "pinned", "state", "ledger"},
			run:    cmdSkillPin,
		},
		{
			path:    []string{"skill", "archive"},
			kind:    "SkillArchive",
			summary: "归档到期的技能（**D2 写面**：只把 `<根>/<名>/` 整目录挪进 `<根>/.archive/<名>/`；`--dry-run` 只打清单零副作用 · 缺 `--yes` ⇒ 2 · 移完回读盘面逐件核）",
			usage:   "zerg skill archive [--dry-run | --yes] [--json <字段>]",
			examples: []string{
				"zerg skill archive --dry-run   # 只打计划（逐条 名 + 原因 · 一个字节都不动）",
				"zerg skill archive --yes   # 真移：有效状态 archived 且未钉住的进 .archive（台账跟着置 archived）",
			},
			arity:  "none",
			args:   []string{"（无位置参数 —— 候选来自 `agent.PlanArchive()`：有效状态 archived · 未钉住 · 盘上确有目录）"},
			fields: []string{"result", "name", "reason", "from", "to"},
			danger: &dangerSpec{dangerD2, "归档批",
				"把到期技能目录整目录挪进 `<根>/.archive/`（可逆：`zerg skill restore <名>` 挪回 · 移完回读盘面 · 一件失败即整趟回滚）",
				"zerg-技能库设计稿-20261017.md · 同族先例 skill rm（D2）· 判据 internal/agent/skill_archive.go（L19=T10）",
				false, dangerScopeUnknown}, // 落点由 ZERG_SKILLS_DIR 决定 ⇒ 可能仓内、可能仓外
			opened: true,
			run:    cmdSkillArchive,
		},
		{
			path:    []string{"skill", "restore"},
			kind:    "SkillRestore",
			summary: "从归档复原一条技能（`.archive/<名>/` → `<根>/<名>/`，台账置回 active；技能根已有同名件 ⇒ 14 **绝不覆盖** · 可逆）",
			usage:   "zerg skill restore <名> [--json <字段>]",
			examples: []string{
				"zerg skill archive --dry-run   # 先看归档根里有什么（restore 的名就取自这里）",
				"zerg skill restore code-optimization   # 挪回技能根并把台账置回 active",
			},
			arity:  "any",
			args:   []string{"已归档技能名（= `<根>/.archive/` 下的目录名 · 逐字相同）"},
			fields: []string{"result", "name", "path", "state"},
			run:    cmdSkillRestore,
		},
	}
}
