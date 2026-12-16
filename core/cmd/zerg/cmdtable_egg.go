package main

// 命令表 · egg 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_egg() []*command {
	return []*command{
		// ★ 2026-11-22（§32/§31.4/§38.3）：蛋仓同步面 —— 导出/导入 history 包（只读 + 合并，冲突拒合）。
		// ★ 2026-11-22：蛋仓回收（T32 缺口）—— 缺省干跑，`--yes` 才真删。
		{
			path:     []string{"egg", "repo-gc"},
			kind:     "EggRepoGC",
			opened:   true,
			danger:   &dangerSpec{dangerD2, "蛋仓", "删除没有任何 ref 引用的 blob（先干跑列清单，`--yes` 才真删）", "T32 · 2026-11-22", false, dangerScopeOutRepo},
			summary:  "回收蛋仓里未被任何 ref 引用的 blob（缺省干跑 · `--yes` 才删）",
			usage:    "zerg egg repo-gc [--yes] [--json <字段>]",
			fields:   []string{"action", "removed", "bytes", "repo"},
			endpoint: "本地蛋仓（$ZERG_EGG_REPO 或 ~/.zerg/egg-repo）",
			run:      cmdEggRepoGC,
		},
		{
			path:     []string{"egg", "repo-export"},
			kind:     "EggRepoExport",
			opened:   true,
			summary:  "把蛋仓的元数据（refs/commits/snapshots）导成一个可搬移的包（只读 · 不含 blob）",
			usage:    "zerg egg repo-export <目标包> [--json <字段>]",
			arity:    "any",
			args:     []string{"目标包路径（例：/data/sync/eggs.bundle）"},
			fields:   []string{"action", "records", "dst", "repo"},
			endpoint: "本地蛋仓（$ZERG_EGG_REPO 或 ~/.zerg/egg-repo）",
			run:      cmdEggRepoExport,
		},
		{
			path:     []string{"egg", "repo-import"},
			kind:     "EggRepoImport",
			opened:   true,
			summary:  "把 history 包并进本仓（幂等 · ref 冲突即拒，不覆盖）",
			usage:    "zerg egg repo-import <包> [--json <字段>]",
			arity:    "any",
			args:     []string{"包路径（例：/data/sync/eggs.bundle）"},
			fields:   []string{"action", "records", "src", "repo"},
			endpoint: "本地蛋仓（$ZERG_EGG_REPO 或 ~/.zerg/egg-repo）",
			run:      cmdEggRepoImport,
		},
		// ★ 2026-11-22（设计稿 §25/§36.3）：蛋内技能书 → 助理可读形态（MCP `skills/list` 同形）。
		{
			path:     []string{"egg", "describe"},
			kind:     "EggDescribe",
			opened:   true,
			summary:  "打印蛋内技能书（读者是 AI 助理 · 形状对齐 MCP skills/list · 只读不挂载不执行）",
			usage:    "zerg egg describe <蛋件路径> [--json <字段>]",
			arity:    "any",
			args:     []string{"蛋件路径（例：/data/models/zerg-eggs/x.egg）"},
			fields:   []string{"action", "egg", "uri", "name", "summary", "sha256", "size", "overlay", "no_skill_book"},
			endpoint: "本地蛋件（只读段表 extra.skill · 不走主控）",
			run:      cmdEggDescribe,
		},
		// ---- 批 D · T-47 虫卵 / 虫茧两族（I / J 族 · §3.4 · §7.1 P6 · N4 硬占位表）----
		{
			path:     []string{"egg", "ls"},
			kind:     "Egg",
			summary:  "列卵列表、设备矩阵（只读：host / model / state 三格）",
			usage:    "zerg egg ls [--json <字段>]",
			fields:   eggFields,
			endpoint: "GET /api/fleet/models + GET /api/fleet/status + GET /api/models/{name}（现成端点包装 · 不新开一条路）",
			run:      cmdEggLs,
			// ★ `GAP-20260925-15`（Face A · 2026-10-10）：看门狗读数两格（`last_output_ago_s` / `watchdog_verdict`）
			//   走**可选字段层**（`optFields`）—— 登在出口白名单里、`--json` 点得出来，但**不进** `eggFields`
			//   那一份**冻结**的帮助 / 文档导出面字段表 ⇒ 无需重生成命令页（与 `code find` 的 `count` 同一体例）。
			optFields: eggOptionalFields,
		},
		{
			path:     []string{"egg", "show"},
			kind:     "Egg",
			summary:  "看这枚卵的单卵详情（只读：host / model / state 三格）",
			usage:    "zerg egg show <卵 id> [--json <字段>]",
			arity:    "any",
			args:     []string{"卵 id（<模型 id>@<主机>，照 `egg ls` 的 egg_id 那一格）"},
			fields:   eggFields,
			endpoint: "GET /api/fleet/models + GET /api/fleet/status + GET /api/models/{name}（现成端点包装 · 不新开一条路）",
			run:      cmdEggShow,
			// ★ `GAP-20260925-15`（Face A · 2026-10-10）：同 `egg ls` —— 看门狗读数两格走**可选字段层**
			//   （`optFields`：登在出口白名单、`--json` 点得出来，但不进冻结帮助 / 文档导出面字段表）。
			optFields: eggOptionalFields,
		},
		// ★ 承接 `Q-192`（2026-11-05）：卵日志面进命令树 —— 此前取一枚卵在某台机上的日志只能
		//   人肉 `ssh <机> 'ls -la ~/agent/*.log'`。本命令 = **只读薄壳**：名册判机器在不在
		//   （不在 ⇒ 退 8）⇒ 该机日志面（`GET /api/fleet/logs/query?machine=`，`agent logs` 同一口）
		//   ⇒ 只取 `model` 格 == 这枚卵的模型 id 的行（归属口径写死在实现件头）。
		{
			path:     []string{"egg", "logs"},
			kind:     "EggLogs",
			summary:  "看某枚卵在某台机上的日志（只读：名册判机 ⇒ 该机日志面，只取 `model` 格点名这枚卵的行 · 空集是空结论退 0 · 机器不在册退 8）",
			usage:    "zerg egg logs <卵 id> [--machine <机>] [--tail <N>] [--json <字段>]",
			arity:    "any",
			args:     []string{"卵 id（<模型 id>@<主机>，照 `egg ls` 的 egg_id 那一格）", "机器（`--machine`，可省：缺省取卵 id 里 `@` 后面那台）", "只看最后 N 行（`--tail`，可省：缺省全给）"},
			fields:   eggLogsFields,
			endpoint: "GET /api/fleet/models（名册判机在不在）＋ GET /api/fleet/logs/query?machine=<机>（现成端点包装 · 不新开一条路 · 只读）",
			run:      cmdEggLogs,
		},
		// ★ GAP-20261030-04（2026-10-30 · Mr2109 拍「按甲」）：入册正门 —— 此前 CLI 零调用点
		//   直达 `LandFile`/`Register`，蛋打得出来却永远进不了名册 ⇒ 孵化面是死的。
		{
			path:     []string{"egg", "land"},
			danger:   &dangerSpec{dangerD2, "卵名", "把一枚蛋落地进卵库名册（临时名 → 逐块校验 → 原子 rename → 登记 verified）", "GAP-20261030-04 · 2026-10-30", false, dangerScopeOutRepo},
			opened:   true,
			kind:     "EggLand",
			summary:  "把打好的蛋落地并登记进卵库名册（校验全过才入册 · 半成品不入册 · 入册即可孵）",
			usage:    "zerg egg land <源.egg> [--root <卵库根>] [--dry-run | --yes]",
			arity:    "any",
			args:     []string{"源卵件路径（.egg）", "卵库根（`--root`，可省：缺省 ~/.zerg/eggs）"},
			endpoint: "本地（不联网）· eggstore.LandFile ＋ Store.Register（语义照搬 · ✗ 不另造）",
			run:      cmdEggLand,
		},
		// ★ 装配①（2026-10-30）：从一枚 `.egg` 孵化的**正门** —— 此前 `hatchFromEgg` 只有测试在调
		//   （「卵单文件封装」设计里的孵化入口一直是空的）。孵化闸六道前置与退码分档都在 hatchFromEgg
		//   内部，本命令只做**薄壳**：解析位置参数 ⇒ 组 hfeOptions ⇒ 调它 ⇒ 按 hfeExitCode 退码。
		{
			path:     []string{"egg", "hatch"},
			danger:   &dangerSpec{dangerD2, "卵件路径", "把该蛋展开到落点（写盘 · 展开物一律去掉写位）—— 可逆：删落点即回原态", "蛋化设计 §装配① · 2026-10-30", false, dangerScopeOutRepo},
			opened:   true,
			kind:     "EggHatch",
			summary:  "从一枚 `.egg` 孵化（校验 → 门 → 展开 → 交接 · 展开物只读）",
			usage:    "zerg egg hatch <卵件路径> [--dst <落点文件>] [--root <卵库根>] [--dry-run | --yes]",
			arity:    "any",
			args:     []string{"卵件路径（.egg 单件）", "落点（`--dst`，真跑必填 · 干跑可省；是**目标文件路径**（整枚蛋件克隆到该文件），✗ 不是目录）"},
			endpoint: "本地（不联网）· hatchFromEgg（core/cmd/zerg/hatch_from_egg.go）",
			run:      cmdEggHatch,
		},
		// ★ 缺口 `GAP-20261018-13`（第二层：体检正门）：卵的**三面对账**一条命令看全 ——
		//   声明态（主控 `/api/models/{name}`）⟷ 进程态/端口态（子端 `/eggs`，含驻留账本的
		//   `residency[]`）⟷ GTT 占用 ＋ 上次装载时刻，并**逐项点名**不一致。
		// 退码 = 0 全一致 / 1 有不一致 / 8 判不了（件头 `family_egg_doctor.go` 的「退码约定」）；
		// 只用既有端点、只 GET ⇒ 非危险档（`danger == nil`）、无干跑档（本命令零写面）。
		{
			path:    []string{"egg", "doctor"},
			kind:    "EggDoctor",
			summary: "给卵做体检：看模型是否真的装好了（只读，逐项核对声明状态 / 进程状态 / 端口状态 / 显存占用 GTT / 上次装载时刻，不一致项逐条点名 · 每项给一条可照抄修正命令 · --emit-fix-plan 落计划件但**不执行** · 退码 0 = 一致 / 1 = 不一致 / 8 = 查不了）",
			usage:   "zerg egg doctor [--machine <机>] [--json <字段>] [--emit-fix-plan <件>]",
			arity:   "any",
			args:    []string{"机器（`--machine`，可省：缺省体检全机群）"},
			fields:  eggDoctorFields,
			endpoint: "GET /api/fleet/models + GET /api/fleet/status + GET /api/models/{name} ＋ 子端 GET /eggs" +
				"（现成端点包装 · 不新开一条路 · 只读）",
			run: cmdEggDoctor,
		},
		{
			path:     []string{"egg", "run"},
			danger:   &dangerSpec{dangerD2, "卵 id", "把该卵的模型**装到**那台机上（控制面 `POST /api/control/load` · 占内存/显存槽 · 单槽机串行）—— 可逆：`egg stop` 即回原态", "GAP-20261005-38 · 同族先例 model start / agent load（D2）", false, dangerScopeRemote},
			opened:   true,
			kind:     "EggRun",
			summary:  "装卵：把卵的模型装到那台机上（D2 写面：`--dry-run` 先行出计划件 · 真跑要 `--yes` · 内部 = 控制面 `POST /api/control/load`）",
			usage:    "zerg egg run <卵 id> [--machine <机>] [--timeout <时长>] [--wait | --no-wait] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"卵 id（`<模型 id>@<主机>`，照 `egg ls` 的 egg_id 那一格）", "机器（`--machine`，可省：缺省用卵档案里那台机）"},
			fields:   eggActFields,
			endpoint: "POST /api/control/load（控制层既有路由 · 命令面不新开一条路）",
			run:      cmdEggRun,
		},
		{
			path:     []string{"egg", "stop"},
			danger:   &dangerSpec{dangerD2, "卵 id", "把那台机上的该模型**卸掉**（控制面 `POST /api/control/unload` · **在跑任务受影响**）", "GAP-20261005-38 · 同族先例 model stop / agent unload", false, dangerScopeRemote},
			opened:   true,
			kind:     "EggStop",
			summary:  "卸载一枚卵 —— 把那台机上的该模型**卸掉**（D2 写面：`--dry-run` 先行出计划件 · 真跑要 `--yes` · 内部 = 控制面 `POST /api/control/unload`）",
			usage:    "zerg egg stop <卵 id> [--machine <机>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"卵 id（`<模型 id>@<主机>`，照 `egg ls` 的 egg_id 那一格）", "机器（`--machine`，可省：缺省用卵档案里那台机）"},
			fields:   eggActFields,
			endpoint: "POST /api/control/unload（控制层既有路由 · 命令面不新开一条路）",
			run:      cmdEggStop,
		},
		// ---- 卵开工 · 卵7①（2026-10-15）：卵族**具名入口** —— `zerg egg <info|verify|gc|expand|release>` ----
		// 落件 = `core/cmd/zerg/family_egg.go`（薄壳 · 逐字转发已落能力 —— ✗ 命令层不重写逻辑）：
		//   · `verify` → `zerg_egg_verify.go` 的 `zegvVerifyEntry`（逐段并行 sha256 ＋ 内容寻址校验缓存 ·
		//     卵3① 已落 —— 此前只有 passthrough 的 `cocoon verify` 打得到）；
		//   · `info` / `gc` / `expand` / `release` → `core/internal/store/eggstore`（名册 / 引用图 / GC /
		//     CoW 展开 / 解引用 · 卵2 已落 —— 该包件头自注逐字「本包纯库件、零 CLI 接线」⇒ 命令面此前打不着）。
		// ★ 卵库根 = `--root <目录>`（**已在旗标名字表上** ⇒ ✗ 不新开旗标；缺省 `~/.zerg/eggs`）。
		// ★ 危险档照同族先例 `core db`（`family_core_db.go`）：`gc` = D3（真删不可逆 ⇒ `--confirm=<卵库根>`
		//   与 `--yes` **同时到**）· `expand` / `release` = D2（`--yes`）· 三条各有 `--dry-run` 计划件（零副作用）。
		// ★ 族名口径（延续 main.go 里既有那条自注）：`egg` **既有**的 `ls`/`show`/`run`/`stop`/`pin`/`unpin`
		//   是【虫卵（沙箱 / 容器）投影面】（远端只读投影 ＋ 控制面写面），与本次这五条**不同对象** ——
		//   本批只**增**五条（✗ 不动既有任何一条的用法串与退码）。`ls` 那一格**已被占用**
		//   ⇒ 卵库名册清单落 `zerg egg info` 的无参档（名册态），✗ 不新造同路径第二条。
		{
			path:    []string{"egg", "info"},
			kind:    "EggInfo",
			summary: "看卵信息、卵库档案（只读：给卵名 ⇒ 名册行 + 引用格；不给 ⇒ 全册清单 —— 转发 `eggstore` 的名册与引用图）",
			usage:   "zerg egg info [<卵名>] [--root <卵库根>] [--check] [--json <字段>]",
			arity:   "any",
			args:    []string{"卵名（可省 ⇒ 报卵库名册态）"},
			fields:  []string{"action", "root", "root_source", "egg", "sha256", "state", "path", "bytes", "refs", "complete", "blocks", "added_at", "updated_at", "count", "verdict"},
			// ★ 2026-11-04（P0）：盘上现读核对 ＋「被模型配置引用」两面 —— 走**可选字段层** `optFields`
			//   （登在出口白名单、`--json` 点得出来，但不进 `fields` 那一份**冻结**的帮助 / 文档导出面
			//   字段表 ⇒ 无需重生成命令页；与 `egg ls` 的看门狗两格同一体例）。
			optFields: []string{"state_roster", "identity_ok", "identity_note", "exists", "bytes_disk", "sha256_disk", "sha_source", "references", "references_count", "references_ok", "references_basis", "registered", "model_refs"},
			run:       cmdEggInfo,
		},
		// ★ 2026-11-05（`GAP-20261104-03` 后半）：名册 ⟷ 盘上的**修复路径** —— `egg info` 已能判红
		//   （名册过期 ⇒ state=stale / identity_ok=false），但没有改写名册的正门 ⇒ 那枚蛋永远红。
		//   本动作：先现读对拍 ⇒ 缺省干跑逐项列差 ⇒ `--yes` 才**原子**改写（先存 prev 可回溯）⇒ 写完回读核对。
		//   ★ 只改名册，✗ 不动卵件一个字节；sha256 只认同代 `.complete`（没有 ⇒ 该枚不改，重算走 `egg verify`）。
		{
			path:     []string{"egg", "refresh-roster"},
			danger:   &dangerSpec{dangerD2, "卵库根", "把名册的 bytes/sha256 改写成盘上现读真值（只改名册 · ✗ 不动卵件 · 先存 prev 可回溯）—— 缺省干跑，真跑要 --yes", "GAP-20261104-03 · 2026-11-05", false, dangerScopeOutRepo},
			opened:   true,
			kind:     "EggRefreshRoster",
			summary:  "把名册对齐到盘上真值（现读 bytes/sha256 逐项对拍 ⇒ 列差异（缺省干跑）⇒ `--yes` 才原子改写名册并保留 prev · ✗ 不动卵件）",
			usage:    "zerg egg refresh-roster [<卵名>] [--root <卵库根>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"卵名（可省 ⇒ 全册逐枚对拍）"},
			fields:   eggRefreshFields,
			endpoint: "本地（不联网）· eggstore.Roster（Get/List/Upsert · 原子落盘）＋ 盘上现读（stat ＋ 同代 `.complete`）",
			run:      cmdEggRefreshRoster,
		},
		{
			path:    []string{"egg", "verify"},
			kind:    "EggVerify",
			summary: "校验一枚卵包（模型包）：分段并行算 sha256 并复用按内容寻址的缓存（判定逻辑在 `zerg_egg_verify.go`，命令层不另写一套）",
			usage:   "zerg egg verify <卵包.egg> [--baseline] [--json <字段>]",
			arity:   "any",
			args:    []string{"卵包 .egg 件"},
			fields:  []string{"action", "path", "size_bytes", "segments", "data_bytes", "align", "cache_hit", "problem_count", "problems", "verdict"},
			run:     cmdEggVerify,
		},
		{
			// ★ v3 直挂面（设计稿 §11 第 2 步 · T2）：v3 蛋 = 单个 EROFS 镜像，内核直接挂成目录，
			// 零展开零拷贝。挂载选项恒为 `ro,directio,fsoffset=<包头>`（directio 不可省，§17.1）。
			path:     []string{"egg", "mount"},
			kind:     "Egg",
			summary:  "把 v3 蛋挂成目录（内核 EROFS · ro,directio,fsoffset · 挂后三段校验）",
			usage:    "zerg egg mount <蛋件> <挂载点>",
			arity:    "any",
			args:     []string{"v3 蛋件", "挂载点（必须为空目录）"},
			endpoint: "",
			run:      cmdEggMountInv,
		},
		{
			path:     []string{"egg", "unmount"},
			kind:     "Egg",
			summary:  "卸载 v3 蛋的挂载点并从挂载账本销账",
			usage:    "zerg egg unmount <挂载点>",
			arity:    "any",
			args:     []string{"挂载点"},
			endpoint: "",
			run:      cmdEggUnmountInv,
		},
		{
			path:     []string{"egg", "mounts"},
			kind:     "Egg",
			summary:  "列已登记的蛋挂载并现时复核存活（只读）",
			usage:    "zerg egg mounts",
			arity:    "any",
			endpoint: "",
			run:      cmdEggMountsInv,
		},
		{
			// ★ 2026-10-29（Mr2109 拍「卵不改名，改归属」）：卵的单文件封装工具从 `cocoon` 族**归位**到 `egg` 族
			// —— 卵 = egg、虫茧 = cocoon，一对一。底层唯一实现仍是 `core/cmd/zerg/zerg_egg.go`
			// （命令面只转发不翻译，连退码也不改写）；`cocoon pack` / `cocoon xfer` 留作别名（两个版本后下线）。
			path:        []string{"egg", "pack"},
			summary:     "把一棵源目录打成单文件卵包（`*.egg` · 底层 = `zerg_egg.go` 真搬体 · 命令面只转发不翻译）",
			usage:       "zerg egg pack <源目录> <输出.egg> [--align <n>] [--chunk-size <n>] [--engine-dir <目录>] [--libs-dir <目录>] [--self-test] [--from-egg <旧蛋>]",
			arity:       "any",
			args:        []string{"源目录", "输出 .egg 件（旗标逐字来自真搬体 · 原样透传）"},
			endpoint:    "",
			passthrough: true,
			run:         cmdCocoonEgg,
		},
		{
			path:        []string{"egg", "xfer"},
			summary:     "按块可续传地把一枚卵包拷到目标（中断可续 · 坏块自愈 · 底层 = `zerg_egg.go` 真搬体）",
			usage:       "zerg egg xfer <源.egg> <目标.egg> [--chunk-size <n>]",
			arity:       "any",
			args:        []string{"源 .egg 件", "目标 .egg 件（旗标逐字来自真搬体 · 原样透传）"},
			endpoint:    "",
			passthrough: true,
			run:         cmdCocoonEgg,
		},
		{
			path:    []string{"egg", "gc"},
			danger:  &dangerSpec{dangerD3, "卵库根", "真删卵件（**只在引用计数归零且态可回收时**）—— 删前 `--dry-run` 出计划件；件被删即不可逆（须重取）", "设计 §16.2 · §13.1 · §14.4 M1 · 任务单 卵2② / 卵7① · 同族先例 `core db`（D3 ＋ `--confirm`）", true, dangerScopeOutRepo},
			opened:  true,
			kind:    "EggGc",
			summary: "卵库回收（引用计数归零才真删 · 报「已释放」只认 df；D3：`--dry-run` 零副作用 · 真跑要 `--confirm=<卵库根>` ＋ `--yes`）",
			usage:   "zerg egg gc [--root <卵库根>] [--dry-run | --confirm=<卵库根> --yes] [--json <字段>]",
			arity:   "any",
			fields:  []string{"action", "root", "root_source", "dry_run", "deleted", "deleted_count", "pinned", "pinned_count", "df_before", "df_after", "freed_bytes_df", "freed_source", "nominal_bytes_not_freed", "nominal_note", "note", "verdict"},
			// ★ `GAP-20261104-03` 前半：删前对模型配置声明面的否决面（可选字段层 —— 不进冻结字段表）。
			optFields: []string{"model_refused", "model_refused_count", "references_ok"},
			run:       cmdEggGC,
		},
		{
			path:    []string{"egg", "expand"},
			danger:  &dangerSpec{dangerD2, "卵名", "展开一枚卵到落点（CoW 整文件 clone ＋ 登记同一条引用 ⇒ 卵的引用计数 ＋1）—— 可逆：`egg release` 删件并解引用即回原态", "设计 §13.1 · §16.2 · 任务单 卵2② · 同族先例 `core db backup`（D2 ＋ `--yes`）", false, dangerScopeOutRepo},
			opened:  true,
			kind:    "EggExpand",
			summary: "展开卵、复制卵（先登记引用 → 再 CoW 整文件落件 · 展开物纳入同一引用计数；D2 写面：`--dry-run` 出计划件 · 真跑要 `--yes`）",
			usage:   "zerg egg expand <卵名> <引用者 id> <落点> [--kind expansion|clone] [--root <卵库根>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"卵名", "引用者 id", "落点（展开物 / 副本的落盘路径）"},
			fields:  []string{"action", "root", "root_source", "egg", "ref", "kind", "dst", "tier", "cow", "bytes", "refs_after", "refs_now", "dur_ms", "fell_back", "dry_run", "dst_exists", "egg_known", "egg_state", "egg_complete", "egg_src", "note", "verdict"},
			run:     cmdEggExpand,
		},
		{
			path:    []string{"egg", "release"},
			danger:  &dangerSpec{dangerD2, "卵名", "删掉展开物 / 副本件并解掉那一条引用（`eggstore.ReleaseExpansion` · 先删件 → 再解引用）—— 可逆：`egg expand` 重新展开即回原态", "设计 §16.2 · §14.4 M1 · 任务单 卵2② · 同族先例 `core db prune`（D2 ＋ `--yes`）", false, dangerScopeOutRepo},
			opened:  true,
			kind:    "EggRelease",
			summary: "删前解引用（删副本件 ＋ 解引用 · **只有归零后才允许 `egg gc` 真删**；D2 写面：`--dry-run` 出计划件 · 真跑要 `--yes`）",
			usage:   "zerg egg release <卵名> <引用者 id> [<副本路径>] [--root <卵库根>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"卵名", "引用者 id", "副本路径（可省 ⇒ 只解引用、不删件）"},
			fields:  []string{"action", "root", "root_source", "egg", "ref", "path", "released", "refs_left", "refs_now", "zero", "df_before", "df_after", "freed_bytes_df", "freed_source", "nominal_note", "path_exists", "dry_run", "note", "verdict"},
			// ★ `GAP-20261104-03` 前半：这枚蛋名册里有没有 / 谁在模型配置里声明它（删前否决的两格）。
			optFields: []string{"registered", "model_refs"},
			run:       cmdEggRelease,
		},
		// ---- F52（2026-10-15）：`egg sign` **具名入口** —— 把卵5 已落的签名能力接进命令树 ----
		// 账面出处：`GAP-20261015-27` 的 `want_family=egg` / `want_action=sign`（族名与动作名照账面**逐字**）。
		// 真修件 = `core/cmd/zerg/egg_sign.go`（卵5 · 提案 `DEV-2958` 已落提交面）；命令面壳 = 该件 `cmdEggSign`。
		// ★ 判据一字不落：argv 组装 / 前置探针 / 自检面全在 `egg_sign.go`（本笔**只接线** —— ✗ 不改那件任何判据语义）。
		// ★ 退码闭集（照卵5 口径 · ✗ 不新增裸数字）：0 真跑签成 / 1 真跑了但未成（判决只看退码）/
		//   2 不给结论（工具缺失 / 版本不符 / 子进程起不来 / 用法错 —— 本库无 cosign ⇒ 恒走这一档）。
		// ★ ✗ 不新增旗标（usage 只列既有的 `--self-test`（全局布尔 · 谁用谁读）与 `--json` ⇒ 门73 旗标名表零改动 ·
		//   `usageDeclaresFlag` 无新增落点）。位置参数 1–3 枚（照同族 `egg expand` / `egg release` 的多位置参数先例）。
		{
			path:    []string{"egg", "sign"},
			kind:    "EggSign",
			summary: "给卵包签名（cosign keyed 方式 · 走真实调用链：先探测工具 → 拼参数 → 转交 cosign）· 工具缺失或版本不符 ⇒ 退 2 = 不给结论（本机未装 cosign 时恒落在这一档）· 退码 0 = 签成 / 1 = 未签成 / 2 = 不给结论 · `--self-test` 跑四态自检＋反例（9 项）",
			usage:   "zerg egg sign <卵包.egg> [<子钥件> [<bundle 件>]] [--self-test] [--json <字段>]",
			arity:   "any",
			args:    []string{"卵包 .egg 件（必给）", "子钥件（cosign 的 key 取值）", "bundle 落件（cosign 的 bundle 取值）"},
			fields:  []string{"egg", "key", "bundle", "argv", "rc", "verdict"},
			run:     cmdEggSign,
		},
		// ---- E4（2026-11-11）：`egg upgrade` —— 把「升引擎」接进命令树 ----
		// 位置参数两枚（✗ 不新增旗标 ⇒ 门73 旗标名表零改动）；语义全在 zegV2UpgradeEngine。
		{
			path:    []string{"egg", "engine-swap"},
			summary: "换引擎段：只把变了的引擎段追加到尾部，数据区一字不动；有尾块则先抹掉（⇒ 已修改·未签名，补签用 egg sign）",
			usage:   "zerg egg engine-swap <卵包.egg> <新引擎源目录>",
			arity:   "any",
			args:    []string{"卵包 .egg 件（必给）", "新引擎源目录（必给）"},
			run:     cmdEggUpgrade,
		},
		{
			path:    []string{"egg", "pin"},
			summary: "钉住卵（别删这个 · 危险 D2 · 本版未开放）",
			usage:   "zerg egg pin <卵 id> --yes [--dry-run]",
			arity:   "any",
			args:    []string{"卵 id"},
			danger:  &dangerSpec{dangerD2, "卵 id", "把该卵标成在孵（**同一时刻至多一枚**，会挤掉别的）", "§3.4 I 族 · 开工单 T-47", true, dangerScopeRemote},
			run:     cmdGuarded,
		},
		{
			path:    []string{"egg", "unpin"},
			summary: "解钉卵、取消钉住（危险 D2 · 本版未开放）",
			usage:   "zerg egg unpin <卵 id> --yes [--dry-run]",
			arity:   "any",
			args:    []string{"卵 id"},
			danger:  &dangerSpec{dangerD2, "卵 id", "取消在孵标记（原本占有单槽的卵会被换下）", "§3.4 I 族 · 开工单 T-47", true, dangerScopeRemote},
			run:     cmdGuarded,
		},
	}
}
