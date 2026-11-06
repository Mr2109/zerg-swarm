package main

// 命令表 · ci 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_ci() []*command {
	return []*command{
		{
			// 组4 §二.4 `W-51`（`研-禁:134` `R-21` 归绿核心）· 任务单序133 · 与组3 `Q-025` 同条：
			// 归绿判据逐字「指定 commit 的必需检查集合全部 `success`、且没有一个 `skipped`」，
			// 读数带 `head_sha` —— 「**人贴屏不算判据**」⇒ 本命令是那张图的**只读**机器面
			// （读本机盘上两件：check-run 记录件 + 必需集合声明件 · 无网络面、无凭据面）。
			// ★ 「必需集合」的来处是**声明件**（`source` 闭集 `github_settings`/`unverified`）；
			//   `unverified` ⇒ 读数照出，但**口径行**明写「与 GitHub 侧 settings 的对齐未核」
			//   （源件逐字「未核（要 GitHub 侧 settings 才看得到）」）—— 两件事不许并成一个词。
			path: []string{"ci", "green"},
			kind: "CiGreen",
			// ★ 字段表必须写成 `[]string{…}` **字面量** —— 与上面 `net probe` / `publish tree has`
			//   两条**同一条纪律**（契约脚本的 `FIELDS_RE` 只认字面量；抽成变量 = 该条被读成
			//   「没有字段表」）。
			summary: "看 CI 绿没绿、流水线状态（只读：必需检查逐名 `success` 且集合内 `skipped`=0 · 带 `head_sha` · 必需集合未核 ⇒ 在结果行注明 · 有一条判不出 ⇒ 8 不给结论）",
			// ★ 占位符写**具体件名**，✗ 不写泛称「记录件」（池建议 CAND-20261106-11：新手读不出
			//   「记录件」是哪一件 ⇒ 不知道该把哪个文件交给 `--run`）。件名 = check-runs 面，
			//   与 `ciGreenCaliber` 的口径同一处措辞；「从哪来」写在 `args`（`--help` 参数段）里。
			usage:  "zerg ci green --run <check-runs 记录件> [--decl <声明件>] [--json <字段>]",
			fields: []string{"head_sha", "caliber", "decl_source", "required", "skipped", "verdict"},
			args: []string{
				"--run <check-runs 记录件>：GitHub 某一趟 commit 的 check_runs 面（每格 name/status/conclusion + 顶层 head_sha · 形状号 `zerg.ci.check-runs.v1` 可省）",
				"　　从哪来：`gh api repos/<owner>/<repo>/commits/<sha>/check-runs` 取回、用 jq 整形成上面这个形状（照抄见下方示例第 1 条）；本命令**只读**它，不代取",
				"--decl <声明件>（可省）：逐条点名哪些检查算「必需」—— 从哪来：仓内自带件 `publish/ci/required-checks.json`（缺省就读它 · 改 `publish/ci/ci.yml` 的 job 名要同批改它）",
			},
			examples: []string{
				`gh api "repos/<owner>/<repo>/commits/<sha>/check-runs" | jq --arg sha '<sha>' '{id:"zerg.ci.check-runs.v1",head_sha:$sha,check_runs:[.check_runs[]|{name,status,conclusion}]}' > /tmp/ci-check-runs.json`,
				"zerg ci green --run /tmp/ci-check-runs.json",
			},
			endpoint: "",
			run:      cmdCiGreen,
		},
	}
}
