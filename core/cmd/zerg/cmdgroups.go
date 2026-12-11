package main

// cmdgroups.go —— 命令组表：**族 → 功能组**的两层映射（单一真源）。
//
// 病（本件要收的）：命令树只有一层「族」（`catalog()` 的 `path[0]`），一圈里 68 个族、358 条动作。
// 帮助面按族平铺 ⇒ 大族（`gap` 35 条 · `chat` 24 条 · `agent` 22 条）在 `help <族>` 里是一长串，
// 人找不到路；`help --find` 只给到命令、给不出「这条属于哪块功能」；权限档只能逐条给，
// 同一块功能里档位本应一致却要抄 N 遍。
//
// 治：本件是「命令 → 组」的**唯一真源**。三层口径：
//
//	① 族（family）  = `path[0]`，由命令树现算，本件不另写一份族清单（✗ 第二份会漂）；
//	② 组（group）    = 本表一条 `cmdGroup`：`group_id · 标题 · 包含的命令串 · danger 档位`；
//	③ 命令（command）= 命令树里的一条 `path`，**恰好**属于一组（零组 / 多组都是判红，
//	   见 `cmdgroups_test.go` 的 `TestCmdGroupsPartition`）。
//
// 分组规则（可复算 · 不是拍脑袋）：
//
//	· 三级命令（`gap idea add`）⇒ 按**子对象**成组（`gap.idea`），子对象是这一族里真的一整块功能；
//	· 二级命令（`gap ls`）⇒ 按**动作词簇**成组：obs（看/列）· run（跑/起）· mut（增删改/钉/回收）·
//	  ver（校验/体检/对拍）· log（日志/事件/统计）；
//	· 一级命令（`apply` / `version`）⇒ 自成 `root` 组。
//
//	唯二的人工归并（词簇算法会把它们并成一坨，语义上不是一坨）：
//	· `chat` 的 `other` 桶拆两队：`chat.modelarch`（模型与归档）／`chat.compactfind`（检索与压缩）；
//	  `gap` 的 `other` 桶保留为「录入 · 改档 · 导出 · 回填」一组（同属一条流水线）。
//
// 档位（Tier）：
//
//	ro = 组内无危险档命令；D2 / D3 = 组内**最高**档（D3 > D2 > ro）。本表逐格**写死**，
//	`TestCmdGroupsTierParity` 拿命令树的 `danger.Level` 现算对拍 —— 谁改了某条的档位而没改组表，
//	该测试立刻点名（这就是「组表跟着命令树走」的那把锁）。
//
// 用法（三处消费者，都只读本表，不另抄）：
//
//	· 帮助展示：`zerg help groups`（主题表 `topics.go` 挂 `groups` 一行 → `helpCmdGroups`）；
//	· 检索：`hfBuildIndex` 给每条 `hfDoc` 填 `group` / `groupTitle`（`help --find` 的命中行带组名）；
//	· 权限档：按 `Tier` 给组级授权（同组同档 ⇒ 一次授权覆盖一组）。
//
// 纪律：本件**只读**命令树、不写盘、不改任何命令行为；表里不写 `run` / 旗标 / 用法串
// （那些仍是各条命令自己的事）。

import (
	"fmt"
	"io"
	"strings"
)

// 档位闭集（与 `guard.go` 的 dangerD2 / dangerD3 同字面）。
const (
	cmdGroupTierRO = "ro"
	cmdGroupTierD2 = "D2"
	cmdGroupTierD3 = "D3"
)

// 冻结计数 —— 改表必须同时改这三格（`cmdgroups_test.go` 逐格钉死；少一格 = 表与命令树脱钩）。
const (
	cmdGroupsFrozenFamilies = 74  // 2026-12-07 failures 族入树（失败事实读取面）
	cmdGroupsFrozenGroups   = 188 // 2026-12-10 IDEA-4：+1（gap.ideaDedup 组）
	cmdGroupsFrozenCommands = 429 // 2026-12-10 IDEA-4：+2（chat recall · gap idea dedup）；2026-12-07：+1（failures ls = 失败账本读取面） 2026-12-07：+4（route lock/unlock/locks · task set-model = 设备模型锁定面）；2026-11-29 code context 入组表（code.obs）// 2026-11-26 search files/content 入树 // ★ 2026-11-24 chat turns 入树（对话轮次只读快照）· 2026-11-23 chat default 入树（对话默认模型运行时可改）· 2026-11-22 egg describe 入树（技能书=一等概念） // 2026-11-22：+3（egg mount/unmount/mounts · v3 EROFS 直挂面）· 2026-11-21：+3（task review · task tree gc · task tree ls）· 2026-11-19：+5（task run · task step check · sched once · gap submit · gap open-tasks）；L24=T14：+4（memory ls / show / add / rm）；2026-11-09：+1（fs inspect · GAP-20261109-08）；+1（flow append · flow T5）；+1（flow run · flow T6d）
)

// cmdGroup —— 一条功能组。
type cmdGroup struct {
	ID     string   // 组 id（`<族>.<块>` · 全表唯一）
	Family string   // 所属族（= 成员命令的 `path[0]`）
	Title  string   // 人面标题（一行中文）
	Tier   string   // danger 档位：ro / D2 / D3
	Member []string // 成员命令（空格分隔的全路径 · 每条命令在**全表**里只许出现一次）
}

// cmdGroupTable —— 唯一真源：70 族 → 180 组 → 377 条命令（2026-11-10 起由 `zerg gate check gen-cmd-groups --check` 逐字节对拍）。
var cmdGroupTable = []cmdGroup{
	{ID: "agent.obs", Family: "agent", Title: "查看 · 列举 · 日志", Tier: "ro", Member: []string{"agent ls", "agent show", "agent models", "agent logs", "agent engines", "agent slots"}},
	{ID: "agent.probe", Family: "agent", Title: "连通性探测", Tier: "ro", Member: []string{"agent ping", "agent probe"}},
	{ID: "agent.mut", Family: "agent", Title: "变更与维护", Tier: "D3", Member: []string{"agent forget", "agent reload", "agent restart", "agent unload", "agent load"}},
	{ID: "agent.run", Family: "agent", Title: "执行与启动", Tier: "D3", Member: []string{"agent deploy", "agent run", "agent bench", "agent bootstrap"}},
	{ID: "agent.other", Family: "agent", Title: "名册与回收", Tier: "D3", Member: []string{"agent registry", "agent reap"}},
	{ID: "agent.workers", Family: "agent", Title: "子端并发", Tier: "D2", Member: []string{"agent workers set", "agent workers show"}},
	{ID: "agent.scheduler", Family: "agent", Title: "子端调度", Tier: "D2", Member: []string{"agent scheduler set"}},
	{ID: "ai.other", Family: "ai", Title: "问茧内 AI 通道", Tier: "ro", Member: []string{"ai chat"}},
	{ID: "api.obs", Family: "api", Title: "查看与列举", Tier: "ro", Member: []string{"api ls"}},
	{ID: "api.other", Family: "api", Title: "接口描述面", Tier: "ro", Member: []string{"api openapi"}},
	{ID: "api.log", Family: "api", Title: "日志与观测", Tier: "ro", Member: []string{"api help"}},
	{ID: "api.run", Family: "api", Title: "执行与启动", Tier: "ro", Member: []string{"api serve"}},
	{ID: "apply.root", Family: "apply", Title: "执行意图件", Tier: "D3", Member: []string{"apply"}},
	{ID: "approve.obs", Family: "approve", Title: "查看与列举", Tier: "ro", Member: []string{"approve ls", "approve show"}},
	{ID: "approve.mut", Family: "approve", Title: "变更与维护", Tier: "D3", Member: []string{"approve new", "approve rotate", "approve signoff", "approve waiver"}},
	{ID: "approve.other", Family: "approve", Title: "操作员密钥", Tier: "D3", Member: []string{"approve keygen"}},
	{ID: "approve.plan", Family: "approve", Title: "意图件签 · 验", Tier: "D2", Member: []string{"approve plan", "approve verify-plan"}},
	{ID: "signer.other", Family: "signer", Title: "审批签名者密钥", Tier: "D3", Member: []string{"signer keygen", "signer show-signer", "signer sign"}},
	{ID: "archive.other", Family: "archive", Title: "归档件与挂载", Tier: "D2", Member: []string{"archive hash", "archive manifest", "archive mount"}},
	{ID: "archive.ver", Family: "archive", Title: "校验与体检", Tier: "ro", Member: []string{"archive verify"}},
	{ID: "ask.root", Family: "ask", Title: "单次推理", Tier: "ro", Member: []string{"ask"}},
	{ID: "atlas.other", Family: "atlas", Title: "图谱与死码", Tier: "ro", Member: []string{"atlas map", "atlas dead"}},
	{ID: "atlas.obs", Family: "atlas", Title: "查看与列举", Tier: "ro", Member: []string{"atlas show"}},
	{ID: "audit.other", Family: "audit", Title: "覆盖与硬编码地址", Tier: "ro", Member: []string{"audit cover", "audit hardcoded-addr"}},
	{ID: "build.obs", Family: "build", Title: "查看与列举", Tier: "ro", Member: []string{"build ls", "build show"}},
	{ID: "build.ver", Family: "build", Title: "校验与体检", Tier: "ro", Member: []string{"build doctor"}},
	{ID: "build.other", Family: "build", Title: "全量构建与茧壁", Tier: "D3", Member: []string{"build all", "build wall"}},
	{ID: "build.mut", Family: "build", Title: "变更与维护", Tier: "D3", Member: []string{"build release"}},
	{ID: "calib.obs", Family: "calib", Title: "查看与列举", Tier: "ro", Member: []string{"calib ls", "calib show"}},
	{ID: "calib.run", Family: "calib", Title: "执行与启动", Tier: "D2", Member: []string{"calib run"}},
	{ID: "chat.root", Family: "chat", Title: "开会话（根动作）", Tier: "ro", Member: []string{"chat"}},
	{ID: "chat.mut", Family: "chat", Title: "会话生命周期与编辑", Tier: "D2", Member: []string{"chat new", "chat abort", "chat steer", "chat rm", "chat regenerate", "chat rename", "chat pin", "chat compact", "chat edit"}},
	{ID: "chat.obs", Family: "chat", Title: "查看与列举", Tier: "ro", Member: []string{"chat ls", "chat show", "chat export", "chat turns", "chat events", "chat handoffs", "chat resumes", "chat recall"}},
	{ID: "chat.run", Family: "chat", Title: "执行与启动", Tier: "ro", Member: []string{"chat send", "chat ask"}},
	{ID: "chat.ver", Family: "chat", Title: "校验与体检", Tier: "ro", Member: []string{"chat verify"}},
	{ID: "chat.alias", Family: "chat", Title: "会话别名", Tier: "ro", Member: []string{"chat alias set", "chat alias ls", "chat alias rm"}},
	{ID: "chat.modelarch", Family: "chat", Title: "会话模型与归档", Tier: "D2", Member: []string{"chat model", "chat default", "chat archive"}},
	{ID: "chat.compactfind", Family: "chat", Title: "检索与上下文压缩", Tier: "ro", Member: []string{"chat search", "chat compact-log", "chat compact-reset"}},
	{ID: "ci.other", Family: "ci", Title: "CI 全绿读数", Tier: "ro", Member: []string{"ci green"}},
	{ID: "cocoon.obs", Family: "cocoon", Title: "查看与列举", Tier: "ro", Member: []string{"cocoon ls", "cocoon status", "cocoon info"}},
	{ID: "cocoon.other", Family: "cocoon", Title: "开关 · 绑定 · 详查", Tier: "D3", Member: []string{"cocoon open", "cocoon close", "cocoon inspect", "cocoon bind", "cocoon broker"}},
	{ID: "cocoon.run", Family: "cocoon", Title: "执行与启动", Tier: "D3", Member: []string{"cocoon exec", "cocoon pack", "cocoon xfer"}},
	{ID: "cocoon.log", Family: "cocoon", Title: "日志与观测", Tier: "ro", Member: []string{"cocoon logs"}},
	{ID: "cocoon.ver", Family: "cocoon", Title: "校验与体检", Tier: "ro", Member: []string{"cocoon verify"}},
	{ID: "code.other", Family: "code", Title: "找码与读数复核", Tier: "ro", Member: []string{"code find", "code callers", "code denom-recount", "code git-two-way", "code audit-readings", "code const-dup", "code py", "code json"}},
	{ID: "code.obs", Family: "code", Title: "查看与列举", Tier: "ro", Member: []string{"code show", "code blame", "code context"}},
	{ID: "code.ver", Family: "code", Title: "校验与体检", Tier: "ro", Member: []string{"code diff"}},
	{ID: "compat.obs", Family: "compat", Title: "查看与列举", Tier: "ro", Member: []string{"compat list"}},
	{ID: "compat.ver", Family: "compat", Title: "校验与体检", Tier: "ro", Member: []string{"compat check"}},
	{ID: "compat.other", Family: "compat", Title: "迁移与清单", Tier: "ro", Member: []string{"compat migrate", "compat manifest"}},
	{ID: "config.mut", Family: "config", Title: "变更与维护", Tier: "D2", Member: []string{"config reload"}},
	{ID: "context.obs", Family: "context", Title: "查看与列举", Tier: "ro", Member: []string{"context ls", "context show"}},
	{ID: "context.log", Family: "context", Title: "日志与观测", Tier: "ro", Member: []string{"context stats"}},
	{ID: "context.other", Family: "context", Title: "端口设置", Tier: "D2", Member: []string{"context set-port"}},
	{ID: "core.obs", Family: "core", Title: "查看与列举", Tier: "ro", Member: []string{"core status", "core ps"}},
	{ID: "core.log", Family: "core", Title: "日志与观测", Tier: "ro", Member: []string{"core logs"}},
	{ID: "core.other", Family: "core", Title: "守护 · 数据库 · 自更新", Tier: "D3", Member: []string{"core daemon", "core db", "core update"}},
	{ID: "core.mut", Family: "core", Title: "变更与维护", Tier: "D3", Member: []string{"core load", "core restart", "core stop", "core reload"}},
	{ID: "core.run", Family: "core", Title: "执行与启动", Tier: "D3", Member: []string{"core start"}},
	{ID: "deploy.other", Family: "deploy", Title: "发布到机群", Tier: "D3", Member: []string{"deploy launch"}},
	{ID: "dev.mut", Family: "dev", Title: "变更与维护", Tier: "D3", Member: []string{"dev release", "dev rollback", "dev edit", "dev reclaim"}},
	{ID: "dev.other", Family: "dev", Title: "提案与候选构建", Tier: "D2", Member: []string{"dev proposal", "dev build"}},
	{ID: "dev.ver", Family: "dev", Title: "校验与体检", Tier: "D2", Member: []string{"dev check", "dev test", "dev verify", "dev receipt"}},
	{ID: "doc.other", Family: "doc", Title: "索引与文档件", Tier: "D2", Member: []string{"doc meta", "doc consumers", "doc kb-sync", "doc gen-tools-md", "doc index-gen"}},
	{ID: "doc.site", Family: "doc", Title: "文档站构建", Tier: "ro", Member: []string{"doc site build"}},
	{ID: "doctor.root", Family: "doctor", Title: "本机体检", Tier: "ro", Member: []string{"doctor"}},
	{ID: "doctor.other", Family: "doctor", Title: "节点与守护体检", Tier: "ro", Member: []string{"doctor node", "doctor daemons"}},
	{ID: "egg.obs", Family: "egg", Title: "查看 · 列举 · 日志", Tier: "ro", Member: []string{"egg ls", "egg show", "egg logs", "egg mount", "egg mounts", "egg unmount", "egg info", "egg describe", "egg repo-export", "egg repo-import"}},
	{ID: "egg.run", Family: "egg", Title: "执行与启动", Tier: "D2", Member: []string{"egg land", "egg hatch", "egg run", "egg pack", "egg xfer", "egg expand", "egg repo-gc"}},
	{ID: "egg.ver", Family: "egg", Title: "校验与体检", Tier: "ro", Member: []string{"egg doctor", "egg verify"}},
	{ID: "egg.mut", Family: "egg", Title: "变更与维护", Tier: "D3", Member: []string{"egg stop", "egg gc", "egg release", "egg engine-swap", "egg sign", "egg pin", "egg unpin"}},
	{ID: "egg.other", Family: "egg", Title: "名册刷新", Tier: "D2", Member: []string{"egg refresh-roster"}},
	{ID: "eval.obs", Family: "eval", Title: "查看与列举", Tier: "ro", Member: []string{"eval ls", "eval show"}},
	{ID: "eval.run", Family: "eval", Title: "执行与启动", Tier: "D2", Member: []string{"eval run"}},
	{ID: "eval.other", Family: "eval", Title: "全量评测", Tier: "ro", Member: []string{"eval run-all"}},
	{ID: "find.root", Family: "find", Title: "按名字找文件", Tier: "ro", Member: []string{"find"}},
	{ID: "fleet.log", Family: "fleet", Title: "日志与观测", Tier: "ro", Member: []string{"fleet logs"}},
	{ID: "fleet.other", Family: "fleet", Title: "拓扑与投影", Tier: "D2", Member: []string{"fleet render", "fleet topology"}},
	{ID: "fs.other", Family: "fs", Title: "读写与未纳管件", Tier: "D2", Member: []string{"fs unprotected", "fs read", "fs write"}},
	{ID: "fs.ver", Family: "fs", Title: "校验与体检", Tier: "ro", Member: []string{"fs receipt", "fs inspect"}},
	// —— search（2026-11-26 新族 · 全设备搜索）——
	{ID: "search.all", Family: "search", Title: "全设备搜索（按名 / 按内容）", Tier: "ro", Member: []string{"search files", "search content"}},
	{ID: "fs.run", Family: "fs", Title: "执行与启动", Tier: "D3", Member: []string{"fs run"}},
	{ID: "fs.xfer", Family: "fs", Title: "跨机回传（分块 · 续传 · 白名单）", Tier: "D2", Member: []string{"fs push", "fs pull", "fs xfer gc"}},
	{ID: "failures.obs", Family: "failures", Title: "查看", Tier: "ro", Member: []string{"failures ls"}},
	{ID: "gap.obs", Family: "gap", Title: "查看与列举", Tier: "ro", Member: []string{"gap ls", "gap status", "gap show", "gap hints", "gap view", "gap open-tasks"}},
	{ID: "gap.other", Family: "gap", Title: "录入 · 改档 · 导出 · 回填", Tier: "D2", Member: []string{"gap plan", "gap export-open", "gap set-state", "gap set-unit", "gap set-want", "gap note", "gap backfill-unit", "gap backfill-qid"}},
	{ID: "gap.receipt", Family: "gap", Title: "回执三件", Tier: "D2", Member: []string{"gap receipt check", "gap receipt new", "gap receipt apply"}},
	{ID: "gap.mut", Family: "gap", Title: "变更与维护", Tier: "D2", Member: []string{"gap add", "gap export", "gap assign", "gap project", "gap unproject", "gap submit"}},
	{ID: "gap.ver", Family: "gap", Title: "校验与体检", Tier: "D2", Member: []string{"gap verify", "gap verify-one", "gap regress", "gap reread", "gap diff"}},
	{ID: "gap.judge", Family: "gap", Title: "判据指定", Tier: "D2", Member: []string{"gap judge set"}},
	{ID: "gap.bulk", Family: "gap", Title: "批量改状态", Tier: "D2", Member: []string{"gap bulk set-state"}},
	{ID: "gap.assign", Family: "gap", Title: "派单与归属", Tier: "ro", Member: []string{"gap assign ls"}},
	{ID: "gap.idea", Family: "gap", Title: "想法池", Tier: "D2", Member: []string{"gap idea ls", "gap idea add", "gap idea show", "gap idea promote", "gap idea discard", "gap idea stats", "gap idea sweep", "gap idea dispatch", "gap idea sync", "gap idea apply", "gap idea triage"}},
	{ID: "gap.ideaDedup", Family: "gap", Title: "想法池去重", Tier: "D3", Member: []string{"gap idea dedup"}},
	{ID: "gate.obs", Family: "gate", Title: "查看与列举", Tier: "D2", Member: []string{"gate ls", "gate show", "gate results", "gate red", "gate stats", "gate ps", "gate matrix", "gate caps"}},
	{ID: "gate.run", Family: "gate", Title: "执行与启动", Tier: "ro", Member: []string{"gate run", "gate bench"}},
	{ID: "gate.other", Family: "gate", Title: "查找 · 摘要 · 回收", Tier: "D3", Member: []string{"gate find", "gate self-test-summary", "gate reap"}},
	{ID: "gate.baseline", Family: "gate", Title: "基线", Tier: "ro", Member: []string{"gate baseline show"}},
	{ID: "gate.ver", Family: "gate", Title: "校验与体检", Tier: "D3", Member: []string{"gate self-test", "gate check", "gate four-states", "gate progress", "gate wait", "gate explain"}},
	{ID: "gate.selfreport", Family: "gate", Title: "自报差异", Tier: "ro", Member: []string{"gate selfreport diff"}},
	{ID: "gate.mut", Family: "gate", Title: "变更与维护", Tier: "D2", Member: []string{"gate refresh"}},
	{ID: "gate.seal", Family: "gate", Title: "签封校验", Tier: "ro", Member: []string{"gate seal verify"}},
	{ID: "gateway.obs", Family: "gateway", Title: "查看与列举", Tier: "ro", Member: []string{"gateway models"}},
	{ID: "gateway.other", Family: "gateway", Title: "断路开关", Tier: "D2", Member: []string{"gateway breakers"}},
	{ID: "help.root", Family: "help", Title: "看帮助", Tier: "ro", Member: []string{"help"}},
	{ID: "help.mut", Family: "help", Title: "变更与维护", Tier: "D2", Member: []string{"help export"}},
	{ID: "impact.root", Family: "impact", Title: "波纹卡片", Tier: "D2", Member: []string{"impact"}},
	{ID: "isolate-ro.root", Family: "isolate-ro", Title: "只读隔离副本", Tier: "ro", Member: []string{"isolate-ro"}},
	{ID: "itask.obs", Family: "itask", Title: "查看与列举", Tier: "ro", Member: []string{"itask ls"}},
	{ID: "itask.other", Family: "itask", Title: "状态 · 模式 · 间隔", Tier: "ro", Member: []string{"itask state", "itask mode", "itask interval"}},
	{ID: "itask.interval", Family: "itask", Title: "定时间隔", Tier: "D2", Member: []string{"itask interval set"}},
	{ID: "itask.mode", Family: "itask", Title: "定时模式", Tier: "D2", Member: []string{"itask mode set"}},
	{ID: "itask.run", Family: "itask", Title: "执行与启动", Tier: "D2", Member: []string{"itask start", "itask run"}},
	{ID: "itask.mut", Family: "itask", Title: "变更与维护", Tier: "D2", Member: []string{"itask stop"}},
	{ID: "job.run", Family: "job", Title: "执行与启动", Tier: "ro", Member: []string{"job start"}},
	{ID: "job.obs", Family: "job", Title: "查看与列举", Tier: "ro", Member: []string{"job status"}},
	{ID: "job.other", Family: "job", Title: "取结果", Tier: "ro", Member: []string{"job result"}},
	{ID: "ls-face.root", Family: "ls-face", Title: "件名真文件名", Tier: "ro", Member: []string{"ls-face"}},
	{ID: "mcp.run", Family: "mcp", Title: "执行与启动", Tier: "ro", Member: []string{"mcp serve"}},
	{ID: "metrics.root", Family: "metrics", Title: "读数归一排序", Tier: "ro", Member: []string{"metrics"}},
	{ID: "memory.obs", Family: "memory", Title: "查看与列举", Tier: "ro", Member: []string{"memory ls", "memory show"}},
	{ID: "memory.mut", Family: "memory", Title: "变更与维护", Tier: "D2", Member: []string{"memory add", "memory rm"}},
	{ID: "model.obs", Family: "model", Title: "查看与列举", Tier: "D2", Member: []string{"model ls", "model show", "model opts"}},
	{ID: "model.ver", Family: "model", Title: "校验与体检", Tier: "ro", Member: []string{"model verify"}},
	{ID: "model.record", Family: "model", Title: "模型记录", Tier: "ro", Member: []string{"model record verify", "model record probe", "model record ls"}},
	{ID: "model.other", Family: "model", Title: "推拉模型文件", Tier: "D2", Member: []string{"model put", "model pull"}},
	{ID: "model.mut", Family: "model", Title: "变更与维护", Tier: "D3", Member: []string{"model stop", "model add", "model rm", "model set"}},
	{ID: "model.run", Family: "model", Title: "执行与启动", Tier: "D2", Member: []string{"model start"}},
	{ID: "net.probe", Family: "net", Title: "连通性探测", Tier: "ro", Member: []string{"net probe"}},
	{ID: "patch.other", Family: "patch", Title: "造补丁件", Tier: "D2", Member: []string{"patch build"}},
	{ID: "plan.root", Family: "plan", Title: "算计划意图件", Tier: "D2", Member: []string{"plan"}},
	{ID: "plan.ver", Family: "plan", Title: "意图件校验", Tier: "ro", Member: []string{"plan check"}},
	{ID: "plan.run", Family: "plan", Title: "执行已批计划", Tier: "D2", Member: []string{"plan run"}},
	{ID: "flow.mut", Family: "flow", Title: "计划链追加 · 现审 · 整链执行", Tier: "D2", Member: []string{"flow append", "flow review", "flow review-input", "flow run"}},

	{ID: "plugin.obs", Family: "plugin", Title: "查看与列举", Tier: "ro", Member: []string{"plugin ls"}},
	{ID: "port.obs", Family: "port", Title: "查看与列举", Tier: "ro", Member: []string{"port ls"}},
	{ID: "propose.obs", Family: "propose", Title: "查看与列举", Tier: "ro", Member: []string{"propose ls"}},
	{ID: "publish.tree", Family: "publish", Title: "镜像树查询", Tier: "ro", Member: []string{"publish tree has"}},
	{ID: "publish.mut", Family: "publish", Title: "变更与维护", Tier: "D2", Member: []string{"publish set", "publish accept"}},
	{ID: "publish.other", Family: "publish", Title: "待办 · 预检 · 镜像 · 自检", Tier: "D3", Member: []string{"publish pending", "publish preflight", "publish mirror", "publish snapshot-self-test"}},
	{ID: "publish.run", Family: "publish", Title: "执行与启动", Tier: "D3", Member: []string{"publish run"}},
	{ID: "publish.ver", Family: "publish", Title: "校验与体检", Tier: "ro", Member: []string{"publish verify"}},
	{ID: "registry.mut", Family: "registry", Title: "变更与维护", Tier: "ro", Member: []string{"registry sync"}},
	{ID: "worktree.ro", Family: "worktree", Title: "工作树", Tier: "D3", Member: []string{"worktree ls", "worktree diff", "worktree merge"}},
	{ID: "repo.obs", Family: "repo", Title: "查看与列举", Tier: "ro", Member: []string{"repo status", "repo diff", "repo wip ls", "repo log"}},
	{ID: "repo.other", Family: "repo", Title: "脏树 · 差异 · 提交", Tier: "D2", Member: []string{"repo uncommitted", "repo diffstat", "repo commit"}},
	{ID: "repo.apply", Family: "repo", Title: "候选落码（codeopt）", Tier: "D3", Member: []string{"repo apply-candidate"}},
	{ID: "repo.ver", Family: "repo", Title: "校验与体检", Tier: "ro", Member: []string{"repo doctor", "repo objects"}},
	{ID: "resource.obs", Family: "resource", Title: "查看与列举", Tier: "ro", Member: []string{"resource ls"}},
	{ID: "resource.other", Family: "resource", Title: "资源账本", Tier: "ro", Member: []string{"resource ledger"}},
	{ID: "resource.mut", Family: "resource", Title: "变更与维护", Tier: "D2", Member: []string{"resource pin", "resource unpin"}},
	{ID: "review.root", Family: "review", Title: "脑确认复查", Tier: "ro", Member: []string{"review"}},
	{ID: "root.root", Family: "root", Title: "印仓根", Tier: "ro", Member: []string{"root"}},
	{ID: "route.mut", Family: "route", Title: "变更与维护", Tier: "D2", Member: []string{"route lock", "route pin", "route unpin", "route unlock"}},
	{ID: "route.obs", Family: "route", Title: "查看与列举", Tier: "ro", Member: []string{"route locks", "route ls"}},
	{ID: "sandbox.probe", Family: "sandbox", Title: "连通性探测", Tier: "ro", Member: []string{"sandbox probe"}},
	{ID: "sandbox.ver", Family: "sandbox", Title: "校验与体检", Tier: "ro", Member: []string{"sandbox verify", "sandbox test"}},
	{ID: "sandbox.other", Family: "sandbox", Title: "负例控制", Tier: "ro", Member: []string{"sandbox negctl"}},
	{ID: "sched.obs", Family: "sched", Title: "查看与列举", Tier: "ro", Member: []string{"sched show"}},
	{ID: "sched.mut", Family: "sched", Title: "变更与维护", Tier: "D2", Member: []string{"sched pause", "sched resume", "sched set", "sched once"}},
	{ID: "sched.run", Family: "sched", Title: "执行与启动", Tier: "ro", Member: []string{"sched run"}},
	{ID: "script.obs", Family: "script", Title: "查看与列举", Tier: "ro", Member: []string{"script ls"}},
	{ID: "script.inventory", Family: "script", Title: "脚本清单核对", Tier: "D2", Member: []string{"script inventory sync", "script inventory verify"}},
	{ID: "script.mut", Family: "script", Title: "变更与维护", Tier: "D2", Member: []string{"script retire"}},
	{ID: "skill.obs", Family: "skill", Title: "查看与列举", Tier: "ro", Member: []string{"skill ls", "skill show"}},
	{ID: "skill.mut", Family: "skill", Title: "变更与维护", Tier: "D2", Member: []string{"skill new", "skill edit", "skill rm", "skill save", "skill pin", "skill archive", "skill restore"}},
	{ID: "swap.other", Family: "swap", Title: "换件（主控/子端/界面）", Tier: "D3", Member: []string{"swap core", "swap agent", "swap ui"}},
	{ID: "task.obs", Family: "task", Title: "查看与列举", Tier: "D2", Member: []string{"task ls", "task steps", "task next", "task show", "task tree ls"}},
	{ID: "task.run", Family: "task", Title: "执行与启动", Tier: "D2", Member: []string{"task submit"}},
	{ID: "task.mut", Family: "task", Title: "变更与维护", Tier: "D3", Member: []string{"task cancel", "task done", "task move", "task terminate", "task rm", "task pause", "task resume", "task retry", "task step add", "task step done", "task step check", "task step edit", "task run", "task reset", "task review", "task tree gc", "task priority", "task set-model"}},
	{ID: "task.ver", Family: "task", Title: "校验与体检", Tier: "ro", Member: []string{"task diff"}},
	{ID: "task.other", Family: "task", Title: "git 面", Tier: "ro", Member: []string{"task git"}},
	{ID: "task.log", Family: "task", Title: "日志与观测", Tier: "ro", Member: []string{"task logs"}},
	{ID: "trace.root", Family: "trace", Title: "看 CA 追踪", Tier: "ro", Member: []string{"trace"}},
	{ID: "ui.other", Family: "ui", Title: "i18n 与中文字面量", Tier: "ro", Member: []string{"ui i18n", "ui i18n-audit"}},
	{ID: "ui.run", Family: "ui", Title: "执行与启动", Tier: "ro", Member: []string{"ui start"}},
	{ID: "update.root", Family: "update", Title: "源码自更新", Tier: "D3", Member: []string{"update"}},
	{ID: "version.root", Family: "version", Title: "版本身份", Tier: "ro", Member: []string{"version"}},
	{ID: "wall.other", Family: "wall", Title: "两态回执与变异", Tier: "D2", Member: []string{"wall evidence", "wall mutate"}},
	{ID: "watch.root", Family: "watch", Title: "订阅事件流", Tier: "ro", Member: []string{"watch"}},
	{ID: "web.other", Family: "web", Title: "搜网与抓正文", Tier: "ro", Member: []string{"web search", "web fetch"}},
	{ID: "web.obs", Family: "web", Title: "查看与列举", Tier: "ro", Member: []string{"web engines"}},
	{ID: "work.other", Family: "work", Title: "读件与回退", Tier: "ro", Member: []string{"work read", "work revert"}},
	{ID: "work.run", Family: "work", Title: "执行与启动", Tier: "ro", Member: []string{"work run"}},
	{ID: "work.ver", Family: "work", Title: "校验与体检", Tier: "ro", Member: []string{"work diff"}},
	{ID: "work.tmp", Family: "work", Title: "临时件", Tier: "D3", Member: []string{"work tmp list", "work tmp clean"}},
	{ID: "ledger.core", Family: "ledger", Title: "待签账（人签面）", Tier: "ro", Member: []string{"ledger add", "ledger list"}},
	{ID: "task.lifecycle", Family: "task", Title: "任务改判与工作区", Tier: "D2", Member: []string{"task reopen", "task workspace"}},
}

// cmdGroupByPath —— 命令全路径 → 组下标；第二返回值 = **冲突清单**（同一路径落在多组 · 升序去重）。
// 零组不在这里判（那是「表没覆盖命令树」，要拿 `catalog()` 比，见 `TestCmdGroupsPartition`）。
func cmdGroupByPath() (map[string]int, []string) {
	idx := make(map[string]int, cmdGroupsFrozenCommands)
	var dup []string
	seen := map[string]bool{}
	for i, g := range cmdGroupTable {
		for _, m := range g.Member {
			if _, ok := idx[m]; ok {
				if !seen[m] {
					seen[m] = true
					dup = append(dup, m)
				}
				continue
			}
			idx[m] = i
		}
	}
	return idx, dup
}

// cmdGroupOf —— 某条命令属于哪一组（不在表里 ⇒ false · 调用方**不许**猜一个默认组）。
func cmdGroupOf(path string) (cmdGroup, bool) {
	idx, _ := cmdGroupByPath()
	i, ok := idx[path]
	if !ok {
		return cmdGroup{}, false
	}
	return cmdGroupTable[i], true
}

// cmdGroupTierRank —— 档位比较用（ro < D2 < D3；认不出的档按 ro 算，判据件另有闭集断言）。
func cmdGroupTierRank(t string) int {
	switch t {
	case cmdGroupTierD3:
		return 3
	case cmdGroupTierD2:
		return 2
	}
	return 1
}

// cmdGroupsOfFamily —— 某族的全部组（表序 = 本表的书写序 ⇒ 稳定）。
func cmdGroupsOfFamily(fam string) []cmdGroup {
	var out []cmdGroup
	for _, g := range cmdGroupTable {
		if g.Family == fam {
			out = append(out, g)
		}
	}
	return out
}

// cmdGroupFamilyOrder —— 族的出现序（= 命令树 `catalog()` 的顺序；表里没出现的族不补）。
func cmdGroupFamilyOrder(cmds []*command) []string {
	var order []string
	seen := map[string]bool{}
	for _, c := range cmds {
		if len(c.path) == 0 || seen[c.path[0]] {
			continue
		}
		seen[c.path[0]] = true
		order = append(order, c.path[0])
	}
	return order
}

// renderCmdGroups —— 组表的人面（`zerg help groups` 的正文）。按族分段，逐组一行：
//
//	<组 id>  <档位>  <标题>  <n> 条: cmd1 · cmd2
//
// 计数一律现算（族 / 组 / 命令三格），✗ 不写死数字冒充读数。
func renderCmdGroups(w io.Writer) {
	cmds := catalog()
	total, nfam := 0, 0
	for _, g := range cmdGroupTable {
		total += len(g.Member)
	}
	for _, fam := range cmdGroupFamilyOrder(cmds) {
		gs := cmdGroupsOfFamily(fam)
		if len(gs) == 0 {
			continue
		}
		nfam++
		ncmd := 0
		for _, g := range gs {
			ncmd += len(g.Member)
		}
		fmt.Fprintf(w, "%s（%d 组 · %d 条）\n", fam, len(gs), ncmd)
		for _, g := range gs {
			fmt.Fprintf(w, "  %-20s %-3s %-22s %s\n", g.ID, g.Tier, g.Title, strings.Join(g.Member, " · "))
		}
	}
	fmt.Fprintf(w, "\n合计：%d 族 · %d 组 · %d 条命令（每条命令恰好一组 · 档位 = 组内最高 danger 档）\n",
		nfam, len(cmdGroupTable), total)
}

// helpCmdGroups —— 主题 `groups` 的正文（`zerg help groups`）。
func helpCmdGroups() string {
	var b strings.Builder
	b.WriteString("命令组：族 → 组的唯一真源（表在 cmdgroups.go · 只读命令树、不改任何命令行为）\n")
	b.WriteString("口径：三级命令按子对象成组 · 二级命令按动作词簇（看/跑/改/验/日志）成组 · 一级命令自成 root 组。\n")
	b.WriteString("档位：ro 无危险档 · D2 可逆（--yes）· D3 不可逆（--confirm=<> --yes 同时到）。\n\n")
	renderCmdGroups(&b)
	return b.String()
}
