package main

// 命令表 · approve 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_approve() []*command {
	return []*command{
		// ---- D3b 第四步（2026-09-21）：**人批通道**（`zerg approve` 一族 · §九 M18 `C4`②）----
		// 人签批准件 = `require_approval` 的逃生门；模型写得出件的字节，**写不出那枚签名**（口令只在人手里）。
		{
			path:    []string{"approve", "ls"},
			kind:    "Approval",
			summary: "列人签批准件：看谁批过（逐件带验签判决：验过 / 无签名 / 签名坏 —— 后两者不算批准）",
			usage:   "zerg approve ls [--grep <词>] [--limit <N>] [--json <字段>]",
			args: []string{
				"`--limit <n>`: 只回最后 n 条（缺省 20 · `0`=不分页 · 砍掉的条数会自报）",
				"`--grep <词>`: 只保留逐行文本含该词的条（可与 --limit 叠 · 零命中 = 空结论退 0）",
			},
			examples: []string{
				"zerg approve ls --grep dev_edit   # 只留**逐行文本**含 dev_edit 的条（行内任一段命中即留）· 与 --limit 可叠",
				"zerg approve ls --limit 5   # 只列最后 5 条（缺省 20 · 保尾砍头 · 0 = 不分页 · 被砍条数自报）",
			},
			fields:    approveFields,
			optFields: approveOptionalFields,
			endpoint:  "",
			run:       cmdApprove,
		},
		{
			path:      []string{"approve", "show"},
			kind:      "ApprovalShow",
			summary:   "看一枚批准件的全貌 + 验签判决（消费者只认「验过」那一档）",
			usage:     "zerg approve show <工具名> [--json <字段>]",
			arity:     "any",
			args:      []string{"工具名"},
			fields:    approveFields,
			optFields: approveOptionalFields,
			endpoint:  "",
			run:       cmdApprove,
		},
		{
			path:    []string{"approve", "new"},
			kind:    "ApprovalSign",
			summary: "签字批准一件 · 真实批准 · 才是放行凭据：人签一枚批准件（要人在终端上敲口令；非交互会话一律拒）· 写不进即拒 · 同名不覆盖",
			usage:   "zerg approve new --tool <工具名> --by <人名> --note <理由> [--scope <范围>] [--self-test] [--json <字段>] [--dry-run | --confirm=<工具名> --yes]",
			arity:   "any",
			args:    []string{"工具名（--tool）", "人名（--by）"},
			fields:  approveNewFields,
			danger:  &dangerSpec{dangerD3, "工具名", "签一枚批准件（逃生门）—— 只作 require_approval 的放行凭据；人不在场时等于没签", "§九 M18 C4② · §17.6 SD7 · D3b 第四步", true, dangerScopeOutRepo},
			// `opened`: 真跑已开放（**人在终端上** + 操作员口令 ⇒ 签出批准件；非交互一律拒）。
			opened:   true,
			endpoint: "",
			run:      cmdApproveNew,
		},
		{
			path:     []string{"approve", "keygen"},
			danger:   &dangerSpec{dangerD3, "旧 key_id", "生成操作员密钥对：私钥（口令加密）＋ 公钥落盘；**换钥路**归档并 os.Remove 旧钥（旧件全废 · 不可逆）", "GAP-20261005-36 · 同族先例 approve new（D3）· §九 M18 C4②", false, dangerScopeOutRepo},
			opened:   true,
			kind:     "ApprovalKeygen",
			summary:  "生成**操作员密钥**（人在终端上设口令；私钥口令加密落盘，公钥给消费者验签）",
			usage:    "zerg approve keygen --by <人名> --yes [--dry-run] [--confirm=<旧 key_id>]",
			arity:    "any",
			args:     []string{"人名（--by）"},
			endpoint: "",
			run:      cmdApproveKeygen,
		},
		// ---- GAP-20261001-76：**撤销/覆盖正门**（`zerg approve rotate` · 同族先例 approve new（D3））----
		// 病征：批准件没有撤销/覆盖/轮换正门，`new` 同名不覆盖 ⇒ 换 scope 只能手改家目录件。
		// 治法：一条正门 —— 给 `--scope` = 覆盖/轮换（旧件退位 mv + 人签新件）；不给 = 撤销（只退位）。
		{
			path:    []string{"approve", "rotate"},
			kind:    "ApprovalRotate",
			summary: "撤销批准、重签：撤销或覆盖一枚批准件（给 `--scope` = 换范围（旧件退位（mv 不删）+ 人签新件）；不给 = 撤销（只退位））· 要人在终端上敲 · D3",
			usage:   "zerg approve rotate <工具名> --by <人名> [--scope <新范围>] [--note <理由>] [--dry-run | --confirm=<工具名> --yes]",
			arity:   "any",
			args:    []string{"工具名（位置参数）", "人名（--by）"},
			danger:  &dangerSpec{dangerD3, "工具名", "撤销/覆盖一枚批准件（逃生门）—— 旧件**退位**（mv 进 retired/ · ✗ 不删）+ 覆盖档人签新件；不可逆，人不在场等于没动", "GAP-20261001-76 · 同族先例 approve new（D3）· §九 M18 C4②", true, dangerScopeOutRepo},
			// `opened`: 真跑已开放（**人在终端上** + 操作员口令 ⇒ 覆盖签新件；非交互一律拒）。
			opened:   true,
			endpoint: "",
			run:      cmdApproveRotate,
		},
		// ---- approve signoff / waiver：人签核账 与 判据豁免账（D2 写面 · add-only 两格）----
		// 只读优先：不带目标 = 只读列账；带目标才走写面（`--dry-run` 出计划件 · 缺 `--yes` 一个字节不落）。
		{
			path:     []string{"approve", "signoff"},
			kind:     "ApprovalSignoff",
			summary:  "人签核 · 仅留名 · 不作放行凭据：对一条任务/交付件签字留名（落状态目录的只增账；同任务+同签核人+同范围幂等复用；不带目标 = 只读列账）· D2",
			usage:    "zerg approve signoff [<任务ID>] [--by <人名>] [--note <理由>] [--scope <范围>] [--json <字段>] [--dry-run | --yes]",
			arity:    "any",
			args:     []string{"任务ID"},
			fields:   approveSignoffFields,
			danger:   &dangerSpec{dangerD2, "任务ID", "向状态目录追加一行签核账（只增不改 · 不碰仓内件）", "approve signoff · D2 人签核账", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdApproveSignoff,
		},
		{
			path:     []string{"approve", "waiver"},
			kind:     "ApprovalWaiver",
			summary:  "判据豁免：给一枚判据签豁免（须留人/理由/到期；同名未到期不覆盖 ⇒ 14；不带目标 = 只读列账含到期判定）· D2",
			usage:    "zerg approve waiver [<判据名>] [--by <人名>] [--reason <理由>] [--ttl <时长>] [--scope <范围>] [--json <字段>] [--dry-run | --yes]",
			arity:    "any",
			args:     []string{"判据名"},
			fields:   approveWaiverFields,
			danger:   &dangerSpec{dangerD2, "判据名", "向状态目录追加一条带到期的豁免账（只增不改 · 不碰仓内件）", "approve waiver · D2 判据豁免账", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdApproveWaiver,
		},
		// ---- L1-T4：意图件签/验 两条（`approve plan` / `approve verify-plan`）----
		// 逐条写成字面量（✗ 用 append/辅助函数）：门73 的静态读面只认 `return []*command{…}` 里的字面量块。
		{
			path:     []string{"approve", "plan"},
			kind:     "ApprovalPlanSign",
			summary:  "签一枚意图件：复算陈述摘要 ⇒ 交签名进程签 DSSE 信封（主 CLI 不取 seed）⇒ 落 <状态目录>/approvals/<plan_id>.sig ＋ 批块回写件 · 蛋不能自签",
			usage:    "zerg approve plan <意图件> [--by <人名>] [--json <字段>] [--dry-run | --yes]",
			arity:    "any",
			args:     []string{"意图件"},
			fields:   []string{"plan_id", "plan_path", "plan_digest", "sig_path", "by", "status"},
			danger:   &dangerSpec{dangerD2, "意图件", "签一枚意图件并回写批块（批件落状态目录 · 不可静默）—— **蛋不能自签**（$ZERG_SUBAGENT_SESSION 非空 ⇒ 2）", "L1-T4 · 同族先例 approve signoff（D2）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdApprovePlan,
		},
		{
			path:     []string{"approve", "verify-plan"},
			kind:     "ApprovalPlanVerify",
			summary:  "复验一枚已签意图件：件与批件两件对拍（陈述摘要 / 白名单 / 时效 / 次数）—— 只读，验过 rc=0",
			usage:    "zerg approve verify-plan <意图件> [--sig <批件>] [--json <字段>]",
			arity:    "any",
			args:     []string{"意图件"},
			fields:   []string{"plan_id", "plan_path", "sig_path", "status", "by", "fpr", "statement_sha256", "expires_at", "max_runs", "runs"},
			opened:   true,
			endpoint: "",
			run:      cmdApproveVerifyPlan,
		},
		// —— signer 族（L1-T2：审批密钥 · seed 锁在钥匙串 · 主 CLI 只持公钥）——
		// 逐条写成字面量（✗ 用 append/辅助函数）：门73 的静态读面只认 `return []*command{…}` 里的字面量块。
		{
			path:    []string{"signer", "keygen"},
			danger:  &dangerSpec{dangerD3, "（旧 key_id）", "生成/换审批签名者：seed 入钥匙串、公钥落 ~/.zerg/approval.pub；`--force` 换钥 = 归档并 `os.Remove` 旧钥（**旧签名全废 · 不可逆**）", "同族先例 `approve keygen`（D3）· approval_key.go:227（writeGuardYes）· T68 普查", false, dangerScopeOutRepo},
			kind:    "SignerKeygen",
			summary: "生成审批签名者：ed25519 seed 入钥匙串（受信于 /usr/bin/security 与签名进程），公钥落 ~/.zerg/approval.pub（✗ 不打印 seed）· `--force` 才换钥",
			usage:   "zerg signer keygen [--by <人名>] [--force] [--json <字段>] [--dry-run | --yes]",
			fields:  []string{"fpr", "store", "pub_path", "helper"},
			arity:   "none",
			opened:  true,
			run:     cmdSigner,
		},
		{
			path:    []string{"signer", "show-signer"},
			kind:    "SignerShow",
			summary: "看签名者：读公钥件出 FPR（公钥件缺 / 与重算不符 ⇒ rc=2）· 顺带说清私钥在哪、签名进程在不在",
			usage:   "zerg signer show-signer [--json <字段>]",
			fields:  []string{"fpr", "store", "pub_path", "helper", "helper_present"},
			arity:   "none",
			run:     cmdSigner,
		},
		{
			path:    []string{"signer", "sign"},
			kind:    "SignerSign",
			summary: "签一枚 DSSE 信封（转调签名进程 zerg-approve：主 CLI 不取 seed、不签名；签名进程不在 ⇒ rc=8 BLOCKED）",
			usage:   "zerg signer sign <件>",
			arity:   "any",
			args:    []string{"待签件（仓内/仓外路径都收）"},
			opened:  true,
			run:     cmdSigner,
		},
	}
}
