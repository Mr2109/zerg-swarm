package main

// 命令表 · repo 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_repo() []*command {
	return []*command{
		{
			path:     []string{"repo", "status"},
			kind:     "RepoStatus",
			summary:  "看仓脏没脏、git 状态、HEAD 在哪（手敲 `git status` 的替身）· `--root` 给 ≥2 次 ⇒ 多仓汇总（一条只读命令出两仓 HEAD + 脏件数；写旗标一律拒 2）· 行面七栏 `head/branch/path/status/untracked/mtime/sha256`，`untracked` 只答未被忽略的真未跟踪（件数随仓变，不写死）· 被忽略（`.gitignore` 命中）态现读无栏",
			usage:    "zerg repo status [--root <仓根>] [--json <字段>]",
			fields:   []string{"head", "branch", "path", "status", "untracked", "mtime", "sha256", "head_files"},
			endpoint: "",
			run:      cmdRepoStatus,
			// ★ 缺口 `GAP-20260927-14`（2026-10-14 · 真修 ①）：`total` 走**可选字段层**（`optFields`，
			//  与 `code find` 的 `count` 同一体例：登在出口白名单、`--json total` 点得出来，但**不进**
			//  上面那份 `fields:` 冻结表 ⇒ 帮助面 / 命令页一行不动、`合法字段:` 那条错误面也一字不变）。
			//  逐行落一格 `total` = 本跑**真合计处数**（与包封 `meta.total` 同源同值）。
			optFields: []string{"total"},
		},

		// ---- GAP-20260926-78（2026-10-23）：`repo uncommitted` —— **未提交件分类面**（只读 · 零写盘）
		// `git diff --stat` 对 `??` 件恒空、空输出还退 0 ⇒ 数不出「工作树有几件未提交」；
		// 本面真源 = `git status --porcelain=v1 -z -uall`，逐件给 kind/artifact/mtime/bucket/source。
		{
			path:     []string{"repo", "uncommitted"},
			kind:     "RepoUncommitted",
			summary:  "**未提交件分类面**（只读 · 缺口 `GAP-20260926-78`）：把工作树里所有未提交件逐件摊成表（kind/artifact/mtime/bucket/source），来源按现内容 sha256 对审计账 `after_sha256` 反查 ⇒ 本笔/他路/存量/来源不明四档",
			usage:    "zerg repo uncommitted [--root <仓根>] [--since <时长|RFC3339>] [--me <提案号|人>] [--audit <审计账>]… [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：仓根由 `--root` 或 env `ZERG_REPO` / cwd 上溯定）"},
			fields:   repoUncommittedFields,
			endpoint: "",
			run:      cmdRepoUncommitted,
		},
		// ---- T20 正门一条（本枚 · **只增**）----
		// 「报行数三格」的机检面：判一份 diffstat 报没报齐 `原始 diff / 增 / 减`。
		// ★ 不退 `cmdRepo` 分派：本族 `repo status` 已是**直挂处理器**（`run: cmdRepoStatus`）⇒
		//   照它同规把 `run` 指向本枚新增的 `cmdRepoDiffstat`（零改既有分派 · 零改 `repo.go`）。
		// ★ 写旗标一律拒（`repoWriteWords`）—— 与 `repo status` 同一道只读牙（同族同守）。
		{
			path:     []string{"repo", "diffstat"},
			kind:     "RepoDiffstat",
			summary:  "报数：增删行数三格（`原始 diff` / `增` / `减`）：三格齐 ⇒ 退 0；只给净数（或缺任一格）⇒ 未报、判不了（退 2）· 件读不到 ⇒ 判不了（退 8）· 只读",
			usage:    "zerg repo diffstat --report <报告件> [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：报告件由 `--report <件>` 指）"},
			fields:   repoDiffstatFields,
			endpoint: "",
			run:      cmdRepoDiffstat,
		},
		// ---- D3b 第三步（2026-09-21）：**提交面**（缺口-命令面 §九 I4）----
		// 按文件名暂存（禁 `git add -A`）· 过快速档才放行 · 禁 `--no-verify` · 提交信息模板。
		{
			path:    []string{"repo", "commit"},
			kind:    "RepoCommit",
			summary: "提交（commit）：按文件名逐件暂存（禁 `git add -A`）· 或点名单路径（`--only <路径…>`：索引面允许非空、别人的暂存只许多不许少）· 过快速档才放行 · 禁 `--no-verify`（例外走 `--waive <步名> --reason <…>` 并进审计）",
			usage:   "zerg repo commit --message <题> (--file <件>… | --only <路径>[ --only <路径>]… | --removed <路径>…) [--proposal <提案 id>] [--by <谁>] [--trace <id>] [--criterion <判据>] [--waive <步名> --reason <理由>] [--allow-stale-gates <一句话理由>] [--no-fast] [--json <字段>] [--dry-run] [--yes]",
			arity:   "any",
			args:    []string{"提交主题（--message）", "逐件点名（--file · 可重复）或点名单路径（--only · 可重复 · 可 `--only=<路径>`）"},
			fields:  repoCommitFields,
			// ★ 2026-10-28（两档制）：两格口径走**可选字段层**（`--json gate_stage` 点得出来，
			//   不进冻结 `fields:` ⇒ 帮助面/命令页/CLI 参考生成区一行不动）。
			optFields: repoCommitOptFields,
			danger:    &dangerSpec{dangerD2, "提交主题", "把点名的件提交（可逆：`git reset --soft HEAD~1`）；**先跑快速档**，rc≠0 不提交（要带账放行得 `--waive <步名> --reason <…>`）", "缺口-命令面 §九 I4 · §九 M3 C5 · D3b 第三步 · 缺口 Q-104", false, dangerScopeRepo},
			// `opened`: 真跑已开放（`--yes` 就执行 —— 默认模式逐件暂存 / `--only` 模式点名单路径；D2 可逆）。
			opened:   true,
			endpoint: "",
			run:      cmdRepoCommit,
		},
		// ---- GAP-20261102-06（P2 · 2026-11-04）：`repo doctor` —— **只读仓体检面**（五格 + 一眼结论）
		// 为什么加：模型答「仓现在啥状态」时只能拼 `git status` + `work diff` + 自己数，口径每次不同、
		// 不可复现。本命令把五格口径**写死在一处**（分支+HEAD+脏件 M/??/D · 未跟踪件字节+top3 ·
		// 远端领先/落后（现读 rev-list · 不 fetch）· 遗留物四类计数 · 一眼结论），同仓同态逐字可复现。
		// 只读牙：每条 git 走 `--no-optional-locks`（连索引刷新都不做）+ `repoWriteWords` 写旗标一律拒 2。
		// 三态退码：正常/脏树 ⇒ 0；不是 git 仓（或定不到仓根）⇒ 2 并说明。
		{
			path:     []string{"repo", "doctor"},
			kind:     "RepoDoctor",
			summary:  "**只读仓体检面**（缺口 `GAP-20261102-06`）：一次给齐五格 —— ① 分支 + HEAD 短 sha + 脏件（M/??/D 分列）② 未跟踪件总字节 + 最大 3 件 ③ 与远端的领先/落后笔数（`git rev-list --left-right --count` 现读 · **不 fetch / 不联网**）④ 遗留物（`*.orig`/`*.rej`/`.tmp-*`/`*.bak` · 只数不删）⑤ 一眼结论（`干净` / `脏 N 件` / `有遗留物 M 件`）· `--no-optional-locks` 连索引刷新都不做 · 写旗标一律拒 2",
			usage:    "zerg repo doctor [--root <仓根>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：仓根由 `--root` 或 env `ZERG_REPO` / cwd 上溯定）"},
			fields:   repoDoctorFields,
			endpoint: "",
			run:      cmdRepoDoctor,
		},
		// ---- GAP-20261102-06（2026-11-05 · 对象库一格）：`repo objects` —— **对象库只读体检面**
		// 为什么加：`repo doctor` 给的是工作树/分支/远端五格，**对象库本身**（松散对象、包、
		// 不可达/悬空对象及其字节）一格没有 ⇒ 「这仓里有没有可回收的悬空件、有多少字节」只能人肉
		// `git fsck --unreachable` + 逐件 `git cat-file -s` 自己数。本命令把口径写死在一处。
		// 只读牙：每条 git 走 `--no-optional-locks`；fsck 只带 `--unreachable --connectivity-only`
		// （**不带 `--lost-found`** ⇒ 不写 `.git/lost-found/`）；不 gc / 不 prune / 不 repack / 不 fetch；
		// 写旗标（`repoWriteWords`）一律拒 2。有不可达对象是**状态不是错** ⇒ 仍退 0。
		{
			path:     []string{"repo", "objects"},
			kind:     "RepoObjects",
			summary:  "**对象库只读体检面**（缺口 `GAP-20261102-06`）：① 松散/包内对象数与包数（`git count-objects -v` 现读）② 不可达对象**计数 + 内容字节合计**（`git fsck --unreachable --connectivity-only` 现读 · 带 `--lost-found` 的那种会写盘，本命令不带）③ 按类型（blob/tree/commit/tag）④ 最大 10 件；加位置词 `unreachable` ⇒ 逐件清单（oid · 类型 · 字节，按字节降序）· 只读：不 gc / 不 prune / 不 repack / 不 fetch / 不写 `.git/lost-found/` · 写旗标一律拒 2 · 非 git 仓退 2",
			usage:    "zerg repo objects [unreachable] [--root <仓根>] [--json <字段>]",
			arity:    "any",
			args:     []string{"unreachable（可选：加这一词 ⇒ 逐件清单；不给 ⇒ 汇总 + 最大 10 件）"},
			fields:   repoObjectsFields,
			endpoint: "",
			run:      cmdRepoObjects,
		},
		// ---- D1（2026-11-05 · 任务 `task-1793721994696909000`）：`repo diff` —— **只读差异原文面**
		// 病：`repo diffstat` 只给增删行数、`repo uncommitted` 只给件名与分类 ⇒ 对话改完看不见
		// 「哪一行改成哪一行」，只能手搓 `git diff`（口径各自不同、还可能顺手带上写旗标）。
		// 口径写死：默认「工作树 ⟷ 索引」；`--staged` 改看「索引 ⟷ HEAD」；三面（件数 / 摘要 / 原文）
		// 同一组 git 前缀 + `--no-renames`（改名算删+增）⇒ 两跑逐字同、彼此件数对得上。
		{
			path:     []string{"repo", "diff"},
			kind:     "RepoDiff",
			summary:  "**只读差异原文面**（任务 `task-1793721994696909000`）：默认出「工作树 ⟷ 索引」的 unified diff 原文（改前/改后那一行都在）；`--staged` 改看「索引 ⟷ HEAD」；`--stat` 只出逐件摘要（+N/-M）；`--file` 可重复只出点名件（必须仓内，绝对路径 / `..` 出仓 ⇒ 2）；`--max-lines` 截原文（默认 400 行 · 截断照实说、退码仍 0）· `--no-renames` ⇒ 改名算删+增（件数 / 摘要 / 原文同口径）· 不含量未跟踪件（走 `repo uncommitted`）· 只读：`--no-optional-locks` · 写旗标一律拒 2",
			usage:    "zerg repo diff [--file <件>]… [--staged] [--stat] [--max-lines <N>] [--root <仓根>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：要看的件由 `--file` 点名；不点名 = 全仓）"},
			fields:   repoDiffFields,
			endpoint: "",
			run:      cmdRepoDiff,
		},
		// ★ 2026-11-26：此处原有一条 `repo log` 重复登记（与下方 GAP-20261125-08 那条同 path），
		//   两处 usage 不一致 ⇒ gen-cli-reference 报「help 与命令树 usage 不同」并拒绝生成。
		//   已删旧条目，只保留下方那条（并补 `--root`）。
		// ---- S1-a（2026-11-05 · 任务 `task-1793210400610113000`）：`repo wip ls` —— **只读 WIP 清单面**
		// 为什么在 repo 族：`dev` 被钉成「只增改环 · 读环一条都不新增」（dev_proposal_test.go 的
		// TestDevFamilyIsACHangedOnlyRingNoNewReadCommands ＋ stage_gate.go 的 devFamilyClosureForGate）
		// ⇒ 只读 WIP 视图挂 `repo`（与 `repo status` / `repo uncommitted` 同族），两侧判据一条不放宽。
		// 四栏逐字：件 / XY / HEAD oid / 工作树 oid（`git hash-object` 不带 `-w` ⇒ 只算不写对象库）。
		// 本版**无 owner 列** —— owner 留到 S2 的派单登记。
		{
			path:     []string{"repo", "wip", "ls"},
			kind:     "RepoWipLs",
			summary:  "**只读 WIP 清单面**（任务 `task-1793210400610113000` · 清单体系 S1-a）：读 `git status --porcelain=v2` 逐件给四栏 —— 件 / XY 状态 / HEAD 里的 blob oid / 工作树现读 blob oid（`git hash-object` 不带 `-w`）· 本版**无 owner 列**（owner 留到 S2 派单登记）· `--no-renames` ⇒ 改名算删+增（与 `repo diff` 同口径）· 只读：`--no-optional-locks` · 不写仓内件 / 不建索引 / 不碰对象库 · 写旗标一律拒 2 · 干净也退 0",
			usage:    "zerg repo wip ls [--root <仓根>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数：一次体一仓，仓根由 `--root` 或 env `ZERG_REPO` / cwd 上溯定）"},
			fields:   repoWipFields,
			endpoint: "",
			run:      cmdRepoWipLs,
		},
		// ---- GAP-20261125-08（2026-11-25）：`repo log` —— **只读历史面**
		// 为什么在 repo 族：只读历史视图与 `repo diff` / `repo wip ls` 同族，两侧判据一条不放宽。
		// 只读牙：`gitRunNoLock`（`--no-optional-locks`）+ `repoWriteWords` 写旗标一律拒 2；绝不代跑任何 git 写子命令。
		{
			path:    []string{"repo", "log"},
			kind:    "RepoLog",
			summary: "**只读历史面**（缺口 `GAP-20261125-08`）：`git log` 的只读替身 —— 缺省人面 `<short sha> <subject>`（逐条一行 · 与 `git log --oneline` 同观感）；`--oneline=false` 出四段含完整 sha；`--json` 逐条一格（`sha`/`author`/`date`/`subject`）· `--max-lines` 截行数（缺省 20 · 截断照实说 · 退码仍 0）· `--since`/`--until`/`--author`/`--grep`/`-- <路径…>` 透传到 git · 只读：`--no-optional-locks` · 写旗标一律拒 2 · 绝不 commit/push/checkout/reset · 读得着退 0（0 条也是真读数）· 不是 git 仓或读不动退 2/8",
			usage:   "zerg repo log [--root <仓根>] [--oneline=false] [--max-lines <N>] [--since <时长|RFC3339>] [--until <时长|RFC3339>] [--author <词>] [--grep <词>] [--all] [--merges] [--first-parent] [-- <路径…>] [--json <字段>]",
			arity:   "any",
			args:    []string{"（透传：`-- <路径…>` 限定路径；不给 ⇒ 全仓）"},
			// ✗ 不用 passthrough：那会连带关掉「未知旗标拒执」（`repo log --nosuchflag` 变 rc=0）。
			//   改为在解析面逐枚登记（main.go parseInvocation 的 repo log 臂），拒执链一字不动。
			fields:   repoLogFields,
			endpoint: "",
			run:      cmdRepoLog,
		},
		// ---- 20261211（设计稿 v0.6 §6.2 · 落码闭环）：`repo apply-candidate` —— 候选落码（D3）
		// 为什么在 repo 族：落码本质是 git 操作 + 门禁，不是"给模型下指令"；
		// 任务链的步只有 do/check/done（都是提示词），拿它应用现成 patch 会被模型改写。
		{
			path:    []string{"repo", "apply-candidate"},
			kind:    "RepoApplyCandidate",
			summary: "**候选落码闭环**（设计稿 v0.6 §6.2 · D3）：对一枚 codeopt 候选走五步 —— ① 校验回滚点 sha256（不符 ⇒ patch_stale）② **C11 覆盖率闸**（函数级覆盖 ≤0 ⇒ 只报告不执行）③ 开临时 worktree **原样** `git apply`（不调模型）④ 跑 `go test`（红 ⇒ test_red）⑤ 全绿出提交（**不推远端**）/ 任一红回滚并记 rejected。`--dry-run` 只出计划零副作用；真跑要 `--yes`。错误码：patch_stale / coverage_zero / apply_failed / test_red / gate_red / commit_failed",
			usage:   "zerg repo apply-candidate <候选 id> [--dry-run | --yes] [--root <仓根>] [--json <字段>]",
			arity:   "none",
			args:    []string{"<候选 id>（形如 CO-20261211-a3f2c1，取自 <状态目录>/codeopt/candidates/<id>.json）"},
			fields:  []string{"id", "file", "sha_ok", "coverage", "apply_rc", "test_rc", "commit_hash"},
			danger:  &dangerSpec{dangerD3, "候选 id", "会开临时 worktree、跑测试、在临时分支上提交（不推远端）；回滚点 sha 不符则一步不做", "设计稿 v0.6 §6.2（落码闭环 · C11 覆盖闸）", true, dangerScopeRepo},
			run:     cmdRepoApplyCandidate,
			opened:  true, // 真跑已能执行（cmdRepoApplyCandidate 实装）⇒ 必须与实现对齐
		},
	}
}
